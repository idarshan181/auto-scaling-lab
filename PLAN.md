# Plan: Auto-scaling lab

Brief: `docs/BRIEF.md` (copied from `documentation/briefs/03-auto-scaling.md` by `new-project.sh`).

Language: **Go**, as the brief says. Inspired by `github.com/DarshanGupta17/auto-scaling-demo` (Python/Flask). Claude writes all code; Darshan does the walkthrough at the end, then we write the learning doc together.

## Core rule in my own words

(Darshan writes this after the walkthrough: why the autoscaler averages utilization, why it waits a cooldown, why scale-in has two triggers, and why nginx is reloaded before a container stops.)

## Environment (overrides the brief)

| Thing | Brief says | This repo |
|---|---|---|
| Go | 1.23 | 1.26 (`golang:1.26-alpine` build stage, `FROM scratch` runtime) |
| Docker | Docker Desktop | native Docker Engine 29 in WSL, `/var/run/docker.sock` |
| Docker SDK | `github.com/docker/docker/client` | same, v28.5.2, with `client.FromEnv` and `client.WithAPIVersionNegotiation()` (server is API 1.52) |
| Host port | `HOST_PORT=8080` | `HOST_PORT=8003` (API port from the port scheme). nginx serves the page, `/api/` and `/proxy/` on this one port. 5103 is used only by the Lane B mock server. |
| Postgres / Redis | none | none. The template's `postgres` service is removed. |
| Shell | PowerShell | WSL, `make up / down / test / test-int / dev / logs / scan` |
| Log times | container clock | `/etc/localtime` is mounted read-only into the autoscaler, so `[HH:MM:SS]` is host local time |

**Health checks.** The autoscaler image has a `HEALTHCHECK` (`/autoscaler healthcheck`) and nginx has a compose `healthcheck`, so `docker compose up --wait` (`make up`) can report all four services healthy.

**One command runs everything.** `make up` (`docker compose up -d --build --wait`) starts `app-1`, `app-2`, `autoscaler` and `nginx`, all healthy. Open `http://localhost:8003`.

**Cleanup.** `make down` stops the autoscaler first (so it cannot create more), removes every container labelled `autoscale.role=app`, then runs `docker compose down -v`. The order matters: compose cannot remove `autoscale-net` while autoscaler-created containers are still attached.

## Design

Three deep modules and three seams.

### Modules

1. **`internal/window`**: the app's rolling 60 s window. `New(capacity)`, `Allow(now) bool` (records the request when there is room), `Snapshot(now) (count, utilization)` (utilization rounded to 2 decimals; both from one lock hold, so they always agree). Time is a parameter, so tests need no clock.
2. **`internal/scaling`**: the scaling rule as a pure function. No I/O, no clock, no goroutines.

   ```go
   type Config struct { Min, Max, Capacity int; OutPct, InPct float64; Cooldown time.Duration }
   type Metrics struct { Count int; Avg float64; Total int }   // Count, Avg and Total cover reachable instances only
   type State struct { LastScaleAt, LowSince time.Time; LastAction Action }
   type Decision struct { Action Action; Status string; Reason string }  // Reason: high_load, at_max, excess_capacity, low_load
   func Decide(cfg Config, st State, m Metrics, now time.Time) (Decision, State)
   func Aggregate(stats []InstanceStats) Metrics
   func NextName(names []string) string     // app-<highest suffix + 1>
   func PickScaleIn(names, unreachable []string) string  // an unreachable instance first (highest suffix), else the highest suffix
   ```
3. **`internal/scaler`**: one tick of the monitor loop. Polls every instance, publishes `instances` and `status`, calls `Decide`, runs the action under one mutex, writes the event log. Depends only on the seams below.

### Seams

| Seam | Real adapter | Fake (tests) |
|---|---|---|
| `Runtime`: `List`, `Create(name)`, `WaitHealthy(id, timeout)`, `Remove(id)` (stop timeout 10 s, then remove) | `internal/dockerpool` on the Docker SDK, filtered by label `autoscale.role=app` | in-memory map; scripted health and errors |
| `Balancer`: `Apply(names)` writes `upstream.conf` (temp file + rename), runs `nginx -t`, then `nginx -s reload` by Docker exec in `autoscale-nginx` | `internal/dockerpool` + `internal/upstream` (render and atomic write) | records every call and its order; scripted errors |
| `StatsFetcher`: `Fetch(name)` = `GET http://<name>:5000/stats`, 3 s timeout | `net/http` | map of name to stats or error |
| Clock: `func() time.Time` | `time.Now` | settable fake |

### Scaling rule (`scaling.Decide`)

Each tick, after `Aggregate`:

1. `avg > OUT`: reset `LowSince`.
   - `Count >= Max`: status `at_max`, no action (the scaler logs "Maximum instance limit reached; cannot scale out." once per entry into `at_max`).
   - cooldown passed (`now - LastScaleAt >= Cooldown`): action **out**, reason `high_load`.
   - inside cooldown: no action, status `scaling_out` (a scale-out is pending).
2. Else, if `Count > Min` and (`avg < IN` or `Total <= (Count-1) * Capacity * OUT/100`):
   - `LowSince` zero: set it to `now`.
   - `now - LowSince >= Cooldown` and `now - LastScaleAt >= Cooldown`: action **in**, reason `low_load` when `avg < IN`, else `excess_capacity`; reset `LowSince`.
   - otherwise status `low_load`.
3. Else reset `LowSince`, status `steady`.

Status hold: for 5 s after an action completes, a `steady` or `low_load` status is shown as `scaling_out` / `scaling_in` instead, so the pill is visible. While an action is in flight the scaler reports `scaling_out` / `scaling_in`.

### Tick (`scaler.Tick`)

1. `TryLock` the action mutex, before reading anything, so a decision never uses numbers from before the last action. Locked by an action in flight: do steps 2 and 4 only (metrics still update, no decision), then stop.
2. `Runtime.List`, then `Fetch` every instance in parallel. A failed fetch gives status `unreachable` and is left out of `count`, `avg` and `total`.
3. `Decide`.
4. Store `instances` and `status` for `GET /api/status` and `GET /api/instances` (those routes serve the last tick, they do not poll) and publish both over SSE.
5. Log and run the action synchronously while holding the mutex, poll again, publish again, unlock.

The monitor loop runs `go Tick()` every `POLL_INTERVAL`; `POST /api/config` triggers one extra `go Tick()`. A tick that overlaps an action only refreshes metrics.

**Scale out** (`app-N` = `NextName`): log `Creating new instance app-N...` → `Create` (network `autoscale-net`, label, env `INSTANCE_NAME`, `CAPACITY_PER_MINUTE`) → `WaitHealthy` (60 s, poll 1 s) → log `Instance app-N healthy.` → `Apply(old + app-N)` → log `Nginx reloaded.` and `Scaled out. Active instances: N.`
- Health failure: `Remove`, log `Instance app-N failed health check; removed.`
- `Apply` failure: `Remove`, `Apply(old)`, log `Nginx reload failed; removed app-N.`

**Scale in** (`app-N` = `PickScaleIn`): log `Terminating app-N.` → `Apply(old - app-N)` → log `Nginx reloaded.` → `Remove` (stop timeout 10 s) → log `Scaled in. Active instances: N.` On `Apply` failure log `Nginx reload failed; kept app-N.` and stop. On `Remove` failure log `Could not remove app-N: <err>.` and stop.

**Other log lines:** `Could not create app-N: <err>.` when `Create` fails; `Could not list instances: <err>` on the first failed `List` of a streak, and `Docker reachable again.` when it recovers.

`LastScaleAt` is set after every action attempt, success or failure, so a broken image cannot cause a create loop every 2 s.

**Startup:** list instances, `Apply` them (the reload error is ignored when nginx is not up yet; nginx reads the file when it starts), log `Autoscaler started.`, then start the loop and the HTTP server on `:9000`.

### Event log

Ring of the last 500 lines, format `[HH:MM:SS] message`, the brief's exact text. Subscribers get a buffered channel; a full channel drops the event for that subscriber (a slow tab never blocks the scaler).

### App service (`cmd/app`, `internal/appserver`)

- Every path except `/health` and `/stats` goes through `window.Allow`. Full: 429 `{"error":"overloaded","capacity":20,"instance_name":"app-1"}` (decision 24).
- `GET /` and `GET /stats`: `{instance_name, instance_id, requests_last_60s, capacity, utilization_percent}`. `instance_id` is the container hostname (short container id).
- `GET /health`: `{"status":"healthy","instance_name":"app-1"}`.
- `app healthcheck` subcommand: `GET http://127.0.0.1:5000/health`, exit 0 or 1. The image is `FROM scratch` with no curl. Docker `HEALTHCHECK` interval 5 s, timeout 3 s, start-period 5 s, retries 3.

## API contract (autoscaler, reached through nginx at `http://localhost:8003`)

| Method | Path | Response |
|---|---|---|
| GET | `/api/status` | `{"active_instances":2,"min_instances":2,"max_instances":5,"capacity_per_instance":20,"total_capacity":40,"incoming_rpm":7,"scaling_status":"steady","average_utilization":17.5,"scale_out_threshold":80,"scale_in_threshold":20,"scaling_cooldown":10}` |
| GET | `/api/instances` | `{"instances":[{"instance_name":"app-1","container_id":"3f2a9c1b7d4e","requests_last_60s":4,"capacity":20,"utilization_percent":20,"status":"running"}]}`; `status` is `running` or `unreachable`; sorted by suffix |
| POST | `/api/config` | body `{"min_instances"?: int, "max_instances"?: int}`. 200 `{"min_instances":2,"max_instances":5}`. 400 `{"error":"min_instances must be an integer from 1 to 20","field":"min_instances"}`; for `min > max` the field is `max_instances` and the error is `min_instances must not be greater than max_instances`; an empty body is 400 `{"error":"nothing to update","field":""}`; a body that is not a JSON object is 400 `{"error":"body must be a JSON object","field":""}`. Success logs `Configuration updated. Min: X, Max: Y.` and triggers one tick. |
| GET | `/api/events` | SSE. On connect: the last 200 log lines, then one `status` and one `instances` event. Then live. |

SSE frames:

```
data: {"message":"[14:02:07] Autoscaler started."}

event: status
data: {...same JSON as GET /api/status...}

event: instances
data: {"instances":[...]}

: keepalive
```

`: keepalive` every 25 s. Headers `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`.

nginx (`nginx/nginx.conf`): `/` static from `viz/`; `/proxy/` to `upstream backend` (path stripped); `/api/` to `autoscaler:9000`; `/api/events` with `proxy_buffering off`, `proxy_read_timeout 1h`. The upstream file is included from the bind-mounted **directory** `./shared` (`/etc/nginx/upstream/upstream.conf`), not a single-file mount: a single-file bind mount pins the old inode, so nginx would never see the renamed file.

## Visualiser (`viz/`, vanilla HTML/JS/CSS served by nginx)

The brief's six sections. The page was rewritten from scratch in December 2026, with its own markup, element ids and labels, and was inspired by `DarshanGupta17/auto-scaling-demo`. It has: light background and one accent (workspace visualiser rules); live data from SSE only (no polling); cards keyed by `instance_name` and diffed, so new cards fade in and removed cards fade out (300 ms; none under `prefers-reduced-motion`); config inputs filled once from the first `status` event; inline field errors; "Rejected (429): N" next to the traffic readout; event log 300 lines max, newest highlighted, auto-scroll. One column under 600 px. SSE drop: reconnect after 3 s.

**Redesign after the build (Darshan asked, with `/impeccable`).** The visual layer above is replaced with Midnight enamel ticket rails.
- **Palette:** a dark background. Darshan picked it, so it departs on purpose from the workspace rule "light background, dark text".
- **Rails:** each instance is a rail of 20 slots in its own line colour.
- **Dots:** every real response sends a dot along the instance's line. A 200 lands in a slot, and a 429 stops red at the rail's mouth (decision 24).
- **Event log:** newest line first, and the newest line is highlighted. New lines are in view without auto-scroll.
- **Unchanged:** SSE handling, the config form and the traffic generator.

[DESIGN.md](DESIGN.md) records the design system.

Traffic generator as the brief: `fetch('/proxy/', {cache:'no-store'})` every `max(20, floor(1000/rate))` ms, 2 per tick when rate ≥ 10, at most 200 in flight.

Pill text: `steady` Steady, `scaling_out` Scaling out, `at_max` At max, `low_load` Low load, `scaling_in` Scaling in.

## Test cases (numbers from the brief)

Window (`internal/window`):
1. Capacity 20: requests 1–20 inside 60 s are allowed, the 21st is refused.
2. A request older than 60 s drops out: 20 requests at t0, at t0+61 s the count is 0 and `Allow` is true.
3. Utilization: 7 of 20 is 35; 1 of 30 is 3.33.

App handler (`internal/appserver`, `httptest`):
4. 20 × `GET /` are 200, the 21st is 429 `{"error":"overloaded","capacity":20,"instance_name":"app-1"}`.
5. `/health` and `/stats` are not counted; `/stats` returns all five fields.

Rule (`internal/scaling`, the brief's acceptance checks):
6. Scale out above 80 % with cooldown passed: count 2, avg 85, last scale 11 s ago: action out, reason `high_load`.
7. No action inside cooldown: same metrics, last scale 5 s ago: no action, status `scaling_out`.
8. `at_max` at 5: count 5, max 5, avg 90: no action, status `at_max`.
9. Headroom scale-in with 3 instances: total 32 (avg 53.33), low held 10 s, last scale 20 s ago: action in, reason `excess_capacity`. Total 33: no action, status `steady`.
10. No scale-in below MIN: count 2, min 2, avg 0: no action, status `steady`, `LowSince` stays zero.
11. Low state must hold a full cooldown: count 3, avg 5: tick 1 sets `LowSince`, status `low_load`; +9 s still `low_load`; +10 s action in, reason `low_load`. With low held 10 s but last scale 4 s ago: no action.
12. Status hold: 3 s after a scale-in the status is `scaling_in`; 6 s after it is `low_load` or `steady`.
13. `NextName([app-1 app-2 app-4])` is `app-5`; `PickScaleIn` returns the highest suffix; `app-10` sorts after `app-9`.
14. `Aggregate`: an unreachable instance is left out of `Count`, `Avg` and `Total`; no reachable instances gives `Count` 0 and avg 0 (no scale-in, status `steady`). `PickScaleIn([app-1 app-2 app-3], [app-2])` is `app-2`: scale-in removes an unreachable instance first.

Scaler (`internal/scaler`, fakes):
15. High-load tick: `Create(app-3)`, `WaitHealthy`, `Apply([app-1 app-2 app-3])`; log lines in order: `HIGH LOAD DETECTED. Average utilization: 85%.`, `Creating new instance app-3...`, `Instance app-3 healthy.`, `Nginx reloaded.`, `Scaled out. Active instances: 3.`
16. Health failure: the container is removed, `Apply` is never called, the failure line is logged.
17. Reload failure: the new container is removed and `Apply` is called again with the old list.
18. Scale in: `Apply` without the target happens **before** `Remove(target)` (call order recorded); lines `EXCESS CAPACITY DETECTED. Total requests (60s): 32; 2 instances stay under 80%.`, `Terminating app-3.`, `Nginx reloaded.`, `Scaled in. Active instances: 2.`
19. A tick while an action is in flight (blocked fake `Create`) refreshes metrics but starts no second action.
20. Two ticks at max log `Maximum instance limit reached; cannot scale out.` once.
21. An unreachable instance is published with status `unreachable`.

API (`internal/api`, `httptest`):
22. `POST /api/config`: 0, 21, 2.5, `"3"`, and min > max are 400 with the right `field`; `{}` is 400; a valid body is 200, logs `Configuration updated. Min: 1, Max: 4.` and signals one tick.
23. `GET /api/status` and `GET /api/instances` return every contract field.
24. `GET /api/events` replays log lines as `data: {"message":...}`, then sends `event: status` and `event: instances`.
25. Event log keeps 500 lines; a new subscriber gets the last 200.

Integration (`internal/dockerpool`, real Docker, `make test-int`):
26. On a throwaway network: `Create` from `autoscale-app:latest` with a test label → `WaitHealthy` → `List` finds it with its name → exec `/app healthcheck` in it exits 0 → `Remove` → `List` is empty.

End to end (headless Chromium against `make up`, scratch Playwright script, not committed, as in the sibling labs): the brief's click flow 1–5 at desktop width and at 390 px, then `make down` leaves no `autoscale.role=app` containers.

## Failure modes to inject

| Failure | My prediction | What actually happened |
|---|---|---|
| Slider to 30 req/s with Max 5: how many 429s per minute once at max? | | |
| Stop traffic: how long until the first scale-in, and why that long? | | |
| `docker stop app-3` while at max: what does the card and the average show? | | |
| Set Max to 3 while 5 run: what happens, and why? | | |

## Decisions made without asking

Auto mode: each of these was my recommendation, taken without a question round.

1. **Project name `auto-scaling-lab`**, matching `bloom-filter-lab` and `idempotency-keys-lab`.
2. **Go**, the brief's language; it runs fine locally.
3. **Claude writes all code**; Darshan learns from the walkthrough and the learning doc (same as the last three labs).
4. **Inspired by `DarshanGupta17/auto-scaling-demo`**: compose layout, nginx routes, the label filter, the `upstream.conf` rewrite + `nginx -t` + reload sequence, the traffic generator. The backend is in Go. The page, `nginx.conf` and `compose.yaml` were rewritten from scratch in December 2026 and were inspired by that repo.
5. **nginx on host port 8003**, the API port from the port scheme. One port serves the page, `/api/` and `/proxy/`, because nginx is both the load balancer and the static host.
6. **No Postgres or Redis.** The brief needs neither.
7. **Docker SDK `github.com/docker/docker` v28.5.2** as the brief names it, not the newer `github.com/moby/moby/client`.
8. **Container names stay `app-N`** as in the brief, so `docker ps` matches the log. Only containers labelled `autoscale.role=app` are ever listed or removed.
9. **`./shared` is mounted as a directory into nginx** (the reference mounts the single file, which breaks atomic rename).
10. **At max is shown whenever avg > OUT and count ≥ MAX**, without waiting for the cooldown; above OUT inside the cooldown the pill shows "Scaling out" (pending). The brief's tests still hold.
11. **"Keep scaled_out/scaled_in visible 5 s"** is done as a 5 s hold of the `scaling_out` / `scaling_in` pill, since the screen lists only five pill values.
12. **Ticks overlap actions**: metrics keep updating while a container starts; only the decision is skipped.
13. **Failure log lines** the brief does not give: `Instance app-N failed health check; removed.`, `Nginx reload failed; removed app-N.`, `Nginx reload failed; kept app-N.`
14. **`LastScaleAt` is set after failed actions too**, to stop a create loop.
15. **Count below MIN does not trigger a scale-out**: the brief's rule has no such branch. Lowering Max below the current count does not force a scale-in either.
16. **`/api/config` 400 adds `field`** so the page can put the error under the right input.
17. **`/api/status` and `/api/instances` serve the last tick** instead of polling every instance per request.
18. **Instance status is `running` or `unreachable`**. Active instances and Total capacity count reachable instances only; the cards still list every container.
19. **Click flow is verified with a scratch Playwright script**, not committed, as in the sibling labs.
20. **Traffic generator rate is true to the readout.** The brief sends 2 requests per tick from 10 req/s at an interval of `1000/rate` ms, which is twice the readout. The interval is `max(20, floor(1000 × perTick / rate))` instead, so 30 req/s means 30 requests a second.
21. **`upstream.conf` is restored only when nginx rejects it.** A failed `nginx -t` or reload (exit code) puts the old file back; an exec that cannot run (nginx not started) keeps the new file, which nginx reads when it starts.
22. **In threshold must be below Out threshold (startup check).** `SCALE_IN_THRESHOLD >= SCALE_OUT_THRESHOLD` stops the autoscaler at startup, naming both variables.
23. **A dead container is not capacity.** The rule counts reachable instances only, scale-in removes an unreachable container first, and at Max with a dead container a scale-out may start one more container.
24. **The 429 body names the instance.** `{"error":"overloaded","capacity":20,"instance_name":"app-1"}`. The brief's body has no name, so the page could not tell which rail rejected a request. One added field; the error and capacity stay as the brief gives them.

## Who writes what this time

- Tests: Claude (test-first, numbers from the brief)
- Core (window, scaling rule, scaler): Claude, every non-obvious line explained in the phase 3 walkthrough
- Visualiser: Claude
- Walkthrough answers, the predictions column, "Core rule in my own words": Darshan
