# Tickets: Auto-scaling lab

Vertical slices from [PLAN.md](PLAN.md). A ticket starts only when every ticket in "Blocked by" is done.

How to work a ticket:
1. Set its status to `in progress`.
2. Write the failing tests first, then the code, until the ticket's tests and all earlier tests pass (`make test`).
3. Commit with the ticket id in the message, e.g. `T2: scaling rule as a pure function`.
4. Set its status to `done`, fill in the commit hash, and add one line to "Notes" for anything the next ticket must know.

Run mode: two lanes. Lane A is the backend chain T1 to T5. Lane B is T6, built in a worktree against the API contract in PLAN.md with a mock server, once T0 is done. After each ticket: spec review and standards review on its diff, findings applied. Then merge Lane B, drive the click flow on the real stack, and push once at the end.

| # | Ticket | Blocked by | Lane | Status | Commit |
|---|---|---|---|---|---|
| T0 | Scaffold | none | – | done | 63cd4bb |
| T1 | Rolling window and app service | T0 | A | done | 0acda0e |
| T2 | Scaling rule (pure) | T0 | A | done | aa498d6 |
| T3 | Scaler tick on fakes, event log | T2 | A | done | 043ade8 |
| T4 | HTTP API and SSE | T3 | A | done | 4f9f745 |
| T5 | Docker adapters, wiring, integration test | T1, T4 | A | done | 20f1b00 |
| T6 | Visualiser | T0 | B | done | 05be7d3 |

## What each ticket delivers

**T0 Scaffold.** From `~/Developer/system-design`, run `bin/new-project.sh 03 auto-scaling-lab go "Auto-scaling lab"`. It keeps this PLAN.md and TICKETS.md and creates the private GitHub repo. Then:
- `server/go.mod` (module `autoscalelab`, Go 1.26), `server/Dockerfile` with a shared build stage and two `FROM scratch` targets, `app` and `autoscaler`, each with its `HEALTHCHECK` on a `healthcheck` subcommand.
- Stub `cmd/app` (serves `/health`, `/stats`, `/`) and stub `cmd/autoscaler` (writes `shared/upstream.conf` for `app-1`, `app-2`; serves `GET /api/status` with a fixed body).
- `nginx/nginx.conf` with the routes in PLAN.md; `compose.yaml` with `app-1`, `app-2`, `autoscaler`, `nginx` on network `autoscale-net`; the template's `postgres` service removed.
- Makefile: `up` adds `--build`; `down` removes labelled containers before `compose down -v`; `test-int`, `dev` (`docker compose up --build`, attached), `logs`.
- `.env.example` with the brief's config and `HOST_PORT=8003`; `.gitignore` adds `shared/upstream.conf*`; CLAUDE.md ports line updated.

Done when `make up` reports all four services healthy, `curl localhost:8003/api/status` and `curl localhost:8003/proxy/` return 200 JSON, and `make down` leaves no container labelled `autoscale.role=app` and no `autoscale-net`.

**T1 Rolling window and app service.** `internal/window`, `internal/appserver`, real `cmd/app`. Tests 1–5.

**T2 Scaling rule (pure).** `internal/scaling`: `Decide`, `Aggregate`, `NextName`, `PickScaleIn`. Tests 6–14.

**T3 Scaler tick on fakes, event log.** `internal/scaler` (seams `Runtime`, `Balancer`, `StatsFetcher`, clock; `Tick`, scale out, scale in, mutex) and `internal/events` (ring of 500, subscribers, `[HH:MM:SS]` lines). Tests 15–21, 25.

**T4 HTTP API and SSE.** `internal/api`: the four routes in PLAN.md's contract, served from the scaler's last snapshot. Tests 22–24.

**T5 Docker adapters, wiring, integration test.** `internal/upstream` (render, atomic write), `internal/dockerpool` (`Runtime` and `Balancer` on the Docker SDK, stats fetcher over HTTP), real `cmd/autoscaler` (env config, startup apply, monitor loop, HTTP server). Test 26 behind the `integration` build tag (`make test-int`). README: what it shows, run, cleanup, and that the Docker socket mount is for local dev only. Done when, on `make up`, sending 200 quick requests to `localhost:8003/proxy/` makes the autoscaler log `HIGH LOAD DETECTED` and start `app-3`.

**T6 Visualiser.** `viz/index.html`, `app.js`, `style.css`, plain JS, no build step. (The page was rewritten from scratch in December 2026 and was inspired by the reference repo.) Everything in PLAN.md's Visualiser section. Built against `tests/mock/server.mjs` (Node, no dependencies, port 5103): serves `viz/`, fakes the SSE stream and its ticks, validates `POST /api/config` like the contract, answers `/proxy/` with 200 or 429. Done when the brief's click flow 1–5 works on the mock at desktop width and 390 px.

## Notes

- T1: Go module lives in server/ (go test from there). Window prunes with a slice, fine for capacity 20.
- T2: Decide does not set LastScaleAt; the scaler sets it (and LastAction) after the action finishes. Status in Decision is the pre-hold pill for actions: scaling_out/scaling_in.
- T3: events.Log.Publish(type,data) carries status/instances SSE events; Subscribe(n) returns backlog+live chan atomically. scaler exposes Status(), Instances(), Limits(), SetLimits(), Start(), Tick() and the JSON-tagged Status/InstanceInfo types for the API. Seams have no ctx; adapters own their timeouts. Extra log lines not in PLAN: 'Could not create/remove app-N: err.' and 'Could not list instances: err'.
- T4: api.New(scaler, log, tick func()) returns the handler for all four routes; main passes tick = func(){ go s.Tick() }. Status/instances SSE frames are the scaler's JSON types.
- T5: events.Log.Out mirrors every line to stdout so docker logs shows the event log. dockerpool.List uses All:true so a stopped container stays in the pool as unreachable. Apply leaves a rewritten upstream.conf in place when nginx -t fails (scaler restores the old list only on scale-out failure).
- T6: built in a worktree against `tests/mock/server.mjs` (8 s window, 6 s cooldown so the mock flow is quick), merged at 897da75. Cards present in the first `instances` event do not fade in; only later arrivals get the accent (held 3 s). A server 400 whose `field` is empty shows under the Apply button.

## Review

Each ticket's diff had a spec review and a standards review. Applied in 8e9d920, 9d087fc, 2108dd5, 3d57650 (backend), cec05d1 (visualiser), 580925c (found while running the stack). The main fixes:

- `Pool.Apply` wrote stopped containers into `upstream.conf`. Docker DNS does not resolve them, so `nginx -t` failed and scaling stopped for good after a `docker stop app-N`. `Apply` now keeps only running names (test 27) and restores the old file when nginx rejects the new one.
- That restore then put a stale file back at startup, when nginx was not running yet, and nginx refused to start. It now restores only when nginx ran and rejected the file (exit code), not when the exec could not run.
- A tick now decides on data polled after it takes the action lock, and refreshes the pool right after an action, so the page shows the new card without waiting a tick.
- Limits are merged and validated under one lock (`UpdateLimits`); an empty body is 400 `nothing to update`; integer env vars use `Atoi` and NaN is rejected; Docker calls have timeouts; a failing `List` logs once per streak.
- Visualiser: a reconnect cleared nothing, so the replayed 200 lines duplicated the log. The log now restarts on `onopen`. Above 10 req/s the brief's generator sends 2 per tick at `1000/rate` ms, which doubled the real rate against the readout; the interval is now `max(20, floor(1000 × perTick / rate))`, so the readout is true. Cards move only when out of order (bar transitions keep running), Enter applies the config, the accent is kept for new things only, and the 429 count is a key number (28 px).

### Second review (code-review + ponytail-review, whole build)

Changed:

- Dead containers no longer count as capacity: `Aggregate` leaves unreachable instances out of `Count`, `Avg` and `Total`; `PickScaleIn` removes an unreachable instance first; `Status.ActiveInstances` and `TotalCapacity` use the reachable count (the cards still list every container). At max with one dead container a scale-out may start a 6th container: Max counts serving instances.
- `SCALE_IN_THRESHOLD >= SCALE_OUT_THRESHOLD` is rejected at startup (decision 22).
- One home for the instance limit (`scaling.MinLimit`, `MaxLimit`), status and reason constants in `scaling`, `upstream.AppPort`, `healthTimeout`.
- `scaling_cooldown` is float seconds, so 0.5 s shows 0.5.
- Deleted test-only code: `window.Count`, `window.Utilization`, `Scaler.Limits`, `Stats.InstanceID`. Doc comments on the seams and on the 12-char container id cut.
- Visualiser: heading "Instances"; the min > max check now comes from the server's 400 only.

Left on purpose:

- The `num` and `integer` closures in `loadConfig`: same shape, different parse types; merging them gains nothing.
- `Pool.List` delegating to `list(true)`: `Apply` needs `list(false)`.
- The e2e click-flow script stays uncommitted (decision 19).

Findings rejected, with the reason:

- *Window behind an interface in `appserver`*: the window is pure in-process logic with time as a parameter, not an external dependency; CLAUDE.md asks for seams around databases, caches, clocks and networks.
- *Register `/{$}` instead of the catch-all in `appserver`*: the brief counts every path except `/health` and `/stats`, and nginx strips `/proxy/` to `/`.
- *413 via `MaxBytesReader` on `/api/config`*: an oversized body is already a 400; a local demo gains nothing from the extra status.
- *Serialise overlapping non-action ticks*: a slow poll (3 s timeout on an unreachable instance) can publish data one tick old; the next tick corrects it within 2 s, and serialising would hide the overlap that the action lock already handles.
- *Guard `PickScaleIn` against an empty list*: unreachable, scale-in needs `Count > Min >= 1`.
- *Rate doubling as "intended by the brief"* (one reviewer asked): not rejected, fixed as above, and recorded as PLAN decision 20.

## Visualiser redesign (`/impeccable`, after the build)

Darshan asked for it. He picked the Expo Rail direction out of four sketches, then the Midnight enamel palette, and asked for transit-style motion: a dot for every real response, riding its instance's line. The direction contract and the sketches are in `.impeccable/`, which is gitignored and stays local. The design system is in [DESIGN.md](DESIGN.md).

Server change for the dots: the 429 body names the instance (PLAN decision 24). The `appserver` test asserts the new body; it failed before the change and passes after it. `tests/mock/server.mjs` sends the same body.

Finish review (verdict "fix"), all five fixes applied:

1. **Event log, newest first,** with the newest line on a steel band. At 1440×900 with five rails only the top two tape lines are in view, so newest-first keeps the latest line on screen, which is what the brief's "auto-scroll" was for. The brief's "newest line highlighted" is back; the first redesign pass had dropped it. While you read older lines the view holds still (browser scroll anchoring, checked in Chromium).
2. **The Scaling status plate is always reversed porcelain,** and the state is in its text. The red At max plate broke the contract rule "red only for full rails, rejected requests and the 429 count".
3. **A per-rail `429 ×N` stamp:** the instance's rejections in the last 60 s, counted from real 429 responses. It sits in the rail head, not after the slots, so slot widths never change under a dot in flight. At 760 px and below the container id is hidden to make room. The legend explains the stamp.
4. **Contract colours.** Muted text is `#c9c4b3`. The large red figures (Utilization on a full rail, the Rejected count) use `#e03a3e`: 3.8:1 on the ground and 3.2:1 on steel, which passes for bold text of 20 px and above. `#ff8a8a` stays for 15 px red text only.
5. **The label reads "Utilization N%"**; it read "Utilization100%".

From the review's ceiling notes:
- Each rail's line now runs behind the slots to the rail's end, so a dot rides its line the whole way.
- Dots got a 2 px ink ring; without it they were invisible over filled porcelain slots.
- The rate readout is 54 px, as the contract asks.

Kept against the contract, on purpose:
- **The station column is 380 px, not 360 px,** so the traffic buttons fit on two rows.
- **One row of 20 slots at 390 px, not repacked,** so dot travel stays horizontal.
- **Only discrete changes snap:** Active instances, the status plate and slot fills. The other figures change in place, because flashing them every 2 s tick was the old to-do item 2.
- **`#ff8a8a` stays on the unreachable badge,** as the reviewer said.

Workspace visualiser rules (`documentation/briefs/README.md`):
- **Timing:** state changes snap in 3 steps of 100 ms, 300 ms in all (they took 180 ms). The rule asks for 300–600 ms. Slots fill and empty with the same step.
- **Key numbers:** the pass figures are 28 px at 390 px (they were 26). The per-rail figures (24 px, 20 px on mobile) are detail next to the slots, which carry each rail's state.
- **Background:** the dark palette departs on purpose from "light background, dark text". Darshan picked it.
- **Selection:** text selection is porcelain, not an instance ink.

Fonts: Barlow, Barlow Condensed and IBM Plex Mono are self-hosted in `viz/fonts/` (latin subsets, 92 KB), with their OFL licence files.

Detector:
- `gray-on-color` flags the muted `#c9c4b3`. It is suppressed for `viz/index.html` only, in the local `.impeccable/config.json`, because the contract pins that colour. It is a tint of porcelain, at 8:1 on steel.
- The `repeating-stripes` advisory is the dashed line of an unreachable rail. It marks a state, so it stays.

Click flow on the real stack: 31 checks pass at 1280 px and 31 at 390 px. The new checks:
- request dots and red 429 dots ride the lines;
- a full rail shows its `429 ×N` stamp, and the stamps age out after Stop;
- the plate stays porcelain at At max;
- the label reads "Utilization N%";
- the tape is newest-first and in view.

Rejected (429) ended at 1300 and 1376.
