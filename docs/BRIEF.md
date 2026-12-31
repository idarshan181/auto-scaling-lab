# 03 — Auto-scaling with real containers

Read [README.md](README.md) first; it sets the environment, layout, build steps and visualiser rules.

**Detail level: reference repo.** Behaviour below was read from a public demo. Build it from this brief in Go; do not copy the reference code.

## What it shows

Traffic from the browser rises, app containers hit their capacity, and an autoscaler starts new real Docker containers and adds them to an nginx pool. Traffic stops, and the extra containers are removed one at a time.

## Stack

- Go 1.23. App service and autoscaler are two `main` packages in one module.
- Docker Desktop (Linux containers). Autoscaler uses the official Docker Go SDK (`github.com/docker/docker/client`, `client.FromEnv`).
- nginx 1.27-alpine as the load balancer and static host.
- Visualiser: vanilla HTML/JS/CSS served by nginx.

## Services (docker compose, network `autoscale-net`, set with `name:` so it is not prefixed)

| Service | Role |
|---|---|
| `app-1`, `app-2` | App on :5000, label `autoscale.role=app`, image `autoscale-app:latest` (built by `app-1`; `app-2` reuses it) |
| `autoscaler` | HTTP on :9000; mounts `/var/run/docker.sock` and `./shared`; runs the monitor loop |
| `nginx` | Publishes `127.0.0.1:${HOST_PORT:-8080}:80`; `/` static viz, `/proxy/` to upstream pool, `/api/` to autoscaler, `/api/events` with buffering off for SSE |

The pool lives in `shared/upstream.conf`, included by nginx: one `server app-N:5000;` per instance. The autoscaler writes it atomically (temp file then rename), runs `nginx -t`, then `nginx -s reload` via Docker exec in the nginx container.

## Config (env, all with defaults)

`HOST_PORT=8080`, `MIN_INSTANCES=2`, `MAX_INSTANCES=5`, `CAPACITY_PER_MINUTE=20`, `SCALE_OUT_THRESHOLD=80`, `SCALE_IN_THRESHOLD=20`, `SCALING_COOLDOWN=10` (s), `POLL_INTERVAL=2` (s).

## App service

- Rolling 60 s window of request timestamps. `/health` and `/stats` are not counted.
- When the window holds `CAPACITY` requests, respond 429 `{"error":"overloaded","capacity":20}`; otherwise record the request.
- `utilization = count / capacity * 100`, rounded to 2 decimals.
- `GET /` and `GET /stats` → `{instance_name, instance_id, requests_last_60s, capacity, utilization_percent}`. `GET /health` → `{"status":"healthy","instance_name":...}`.
- Docker HEALTHCHECK on `/health`: interval 5 s, timeout 3 s, start-period 5 s, retries 3. Use a static Go binary plus a tiny `healthcheck` subcommand, since the image has no curl.

## Scaling rule (the core; unit-test it as a pure function)

Each tick: poll every instance's `/stats` (3 s timeout; unreachable is excluded from the average and shown as `unreachable`). Compute `avg` utilization and `total` requests in 60 s.

1. **Scale out** when `avg > OUT` and cooldown passed. If `count < MAX`, add one instance; else status `at_max`.
2. **Scale in** when `count > MIN` and either `avg < IN`, or `total <= (count-1) * capacity * OUT/100` (the pool still fits under the threshold with one fewer). The low state must hold for one full cooldown, and the last scale must be one cooldown ago. Remove one instance.
3. Otherwise status `steady`.

Statuses: `steady`, `scaling_out`, `scaling_in`, `at_max`, `low_load`. Keep `scaled_out`/`scaled_in` visible for at least 5 s after an action, so you can see it.

**Scale out**: name = `app-<highest suffix + 1>`, create the container on `autoscale-net` with the label and env `INSTANCE_NAME`, wait healthy (60 s max, poll 1 s), then rewrite upstream and reload. On health failure remove the container. On reload failure remove the container and rewrite the upstream.

**Scale in**: pick the highest-numbered instance above `MIN`. Rewrite upstream and reload **before** stopping the container (stop timeout 10 s), so no request hits a dying instance.

Guard both with one mutex; skip the tick when an action is in flight.

## Event log lines (exact text; format `[HH:MM:SS] message`)

`Autoscaler started.` · `HIGH LOAD DETECTED. Average utilization: X%.` · `Creating new instance app-N...` · `Instance app-N healthy.` · `Nginx reloaded.` · `Scaled out. Active instances: N.` · `Maximum instance limit reached; cannot scale out.` · `EXCESS CAPACITY DETECTED. Total requests (60s): T; N instances stay under 80%.` · `LOW LOAD DETECTED. Average utilization: X%.` · `Terminating app-N.` · `Scaled in. Active instances: N.` · `Configuration updated. Min: X, Max: Y.`

Keep the last 500 lines in memory.

## Backend contract (autoscaler, reached through nginx)

| Method | Path | Response |
|---|---|---|
| GET | `/api/status` | `{active_instances, min_instances, max_instances, capacity_per_instance, total_capacity, incoming_rpm, scaling_status, average_utilization, scale_out_threshold, scale_in_threshold, scaling_cooldown}` |
| GET | `/api/instances` | `{instances:[{instance_name, container_id (short), requests_last_60s, capacity, utilization_percent, status}]}` |
| POST | `/api/config` | body `{min_instances?, max_instances?}`; validate integers 1–20 and `min <= max`, else 400 with a message; log the change; trigger one tick immediately |
| GET | `/api/events` | SSE: replay last 200 lines, then `data: {"message":"[HH:MM:SS] ..."}`; `: keepalive` every 25 s |

Push `status` and `instances` over the same SSE stream on every tick (event types `status`, `instances`), so the page needs no polling.

## Screen

Title "Local Auto Scaling Demo", subtitle "Go · Docker · nginx".

1. **Overview**: six tiles — "Active instances", "Min / Max" (`2 / 5`), "Total capacity (req/min)", "Incoming (last 60s)", "Avg utilization" (`12.5%`), "Scaling status" (pill: Steady, Scaling out, At max, Low load, Scaling in).
2. **Instances**: one card per instance — name, container id, "Requests (60s)", "Capacity", "Utilization N%", status badge, and a utilization bar (width = min(100, util)%, 300 ms transition, turns red at ≥ 80%). New cards fade in; removed cards fade out. Empty: "No instances reported."
3. **Traffic controls**: "Requests per second" slider 0–50 step 1, default 0, readout "N req/s"; buttons "Increase load" (+5), "Decrease load" (−5), "Stop traffic" (red, sets 0). Hint: "Requests go through nginx /proxy/ to the pool."
4. **Configuration**: "Minimum instances", "Maximum instances" (number 1–20), "Apply configuration". Inputs are filled once on load and only change when the user edits them.
5. **Event log**: monospace, newest line highlighted, auto-scroll, 300 lines max in the DOM.
6. **429 counter** next to the traffic readout: "Rejected (429): N", so overload is visible.

## Traffic generator (browser)

`fetch('/proxy/', {cache:'no-store'})` on a timer: interval `max(20, floor(1000/rate))` ms, 2 requests per tick when rate ≥ 10, at most 200 in flight. Count 429s.

## Click flow

1. Page load → SSE connects, log replays, tiles and two cards fill. SSE drop → reconnect after 3 s.
2. Drag slider or click "Increase load" → readout updates, traffic starts, bars climb.
3. Sustained avg > 80% → log "HIGH LOAD DETECTED…", pill "Scaling out", new card `app-3` fades in within one tick of healthy. Repeats to 5, then "At max".
4. "Stop traffic" → rate 0. After the 60 s window empties plus the cooldown, log "EXCESS CAPACITY…" or "LOW LOAD…", one card fades out per cooldown until 2 remain.
5. Edit Min/Max, "Apply configuration" → log line, "Min / Max" tile updates. Invalid input → inline error under the field.

## Walkthrough: check you understand it

`docker compose up --build -d` → open `http://localhost:8080` (2 instances, Steady) → slider to 30 → bars go red, log prints HIGH LOAD → app-3, app-4, app-5 appear → "At max" → Stop traffic (speed up the wait in edit) → instances shrink to 2.

## Run (PowerShell)

```powershell
Copy-Item .env.example .env
docker compose up --build -d
Start-Process http://localhost:8080
# cleanup, including containers the autoscaler created:
docker compose down
docker ps -aq --filter label=autoscale.role=app | ForEach-Object { docker rm -f $_ }
```

## Acceptance checks

- Unit tests for the scaling rule: scale out above 80% with cooldown passed; no action inside cooldown; at_max at 5; headroom scale-in at total ≤ 32 with 3 instances; no scale-in below MIN; low state must hold a full cooldown.
- Unit test for the app window: the 21st request in 60 s gets 429; requests older than 60 s drop out.
- The demo order above runs end to end with no manual step, and cleanup leaves no `autoscale.role=app` containers.
- The Docker socket mount is for local dev only; the README says so.
