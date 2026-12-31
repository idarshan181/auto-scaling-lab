# Hand-off: Auto-scaling lab

Brief 03, built unattended (`/build-brief 03 auto`). Go 1.26, Docker Engine through the Docker SDK, nginx 1.27. Claude wrote all code. Plan: [PLAN.md](PLAN.md). Tickets, notes and the review record: [TICKETS.md](TICKETS.md).

## Run it

```bash
make up      # builds and starts app-1, app-2, autoscaler, nginx; waits until all are healthy
             # open http://localhost:8003
make down    # stops the autoscaler, removes every autoscale.role=app container, then compose down -v
make test    # fast tests (fakes, no Docker)
make test-int  # Docker adapter tests against the real daemon
```

The autoscaler container mounts `/var/run/docker.sock`. That is for local dev only: it gives the container root-equivalent control of the Docker host.

## What works

The brief's click flow was driven in headless Chromium against the real stack (`make up`, not the mock), at 1280 px and at 390 px, after the visualiser redesign below. All 31 checks passed at each width.

| Step | Result on the real stack |
|---|---|
| 1. Page load | SSE connects, the log replays newest-first, the pass fills (`2`, `2 / 5`, `40`, …, plate "Steady"), and two rails appear. The two limit inputs are filled once. |
| 2. Add 5 req/s ×6 | Readout "30 req/s". Requests flow through nginx `/proxy/`, and each response sends a dot along its instance's line into a slot. Slots fill and their top edges turn red. Red 429 dots stop at the full rails, each rail's `429 ×N` stamp counts up, and "Turned away (429)" climbs (1300 in the run). |
| 3. Sustained load | Log `HIGH LOAD DETECTED. Average utilization: 100%.` and plate "Scaling out". app-3, then app-4 and app-5 open (each line draws out from the nginx terminus), about one every 18 s (10 s cooldown, the next 2 s tick, about 6 s to become healthy). Then `Maximum instance limit reached; cannot scale out.` and plate "At max". |
| 4. Stop sending | Readout "0 req/s". About 25 s later `EXCESS CAPACITY DETECTED. Total requests (60s): 30; 4 instances stay under 80%.`, then one rail closes (its line retracts) about every 14 s. The last step is `LOW LOAD DETECTED`. The pool is back to 2 in about 60 s, and the stamps clear once their 60 s window passes. |
| 5. Save limits | Min 1, Max 3 gives the log line `Configuration updated. Min: 1, Max: 3.` and the tile "1 / 3". Min 0 shows "Enter a whole number from 1 to 20." under Fewest instances. Min 5, Max 3 shows an error under Most instances. A direct POST with min 0 gets a server 400. |
| Layout | No horizontal overflow at 390 px, all text 14 px or larger, no console errors, and no duplicate log lines. |

Also checked:
- `docker stop app-2` while running shows app-2 as `unreachable`, and the Serving now figure drops to 1 (a dead container is not capacity). Scale-out still works, nginx's pool skips the stopped container, and the first scale-in removes app-2 before any live container (`Terminating app-2.` then `Scaled in. Active instances: 4.`).
- `make down` leaves no `autoscale.role=app` containers and no `autoscale-net`.
- `make test` (8 packages, race-clean) and `make test-int` (tests 26 and 27 on real Docker) pass.
- `make scan` found no leaks, and `main` is pushed.

## Decisions made without asking

Details for each are in [PLAN.md, "Decisions made without asking"](PLAN.md#decisions-made-without-asking).

1. Project name `auto-scaling-lab`.
2. Go, the brief's language.
3. Claude writes all code; Darshan learns from the walkthrough.
4. Inspired by `DarshanGupta17/auto-scaling-demo`: compose layout, nginx routes, label filter, rewrite + `nginx -t` + reload, traffic generator. The page, `nginx.conf` and `compose.yaml` were rewritten from scratch in December 2026 and were inspired by that repo. See "Visualiser redesign" for the look.
5. nginx on host port 8003: one port for the page, `/api/` and `/proxy/`.
6. No Postgres or Redis.
7. Docker SDK `github.com/docker/docker` v28.5.2, as the brief names it.
8. Container names stay `app-N`. Only `autoscale.role=app` containers are ever touched.
9. `./shared` is mounted into nginx as a directory, so the atomic rename is seen.
10. "At max" shows as soon as avg > 80 % at Max, without waiting for the cooldown. Inside the cooldown, high load shows "Scaling out".
11. The 5 s "scaled" visibility is a 5 s hold of the Scaling out / Scaling in pill.
12. Ticks overlap actions: metrics keep updating while a container starts.
13. Three extra failure log lines (health fail, reload fail on scale-out and scale-in).
14. The cooldown also starts after a failed action, so a broken image cannot cause a create loop.
15. A count below Min does not scale out, and lowering Max does not force a scale-in (the brief's rule has neither).
16. The `/api/config` 400 body has a `field`.
17. `/api/status` and `/api/instances` serve the last tick.
18. Instance status is `running` or `unreachable`. Active instances, Total capacity and the scale log lines count reachable instances only.
19. The click flow is checked with a scratch Playwright script, not committed.
20. The traffic generator sends the rate the readout shows. The brief's formula sends twice that above 10 req/s.
21. `upstream.conf` is restored only when nginx rejects it, never just because nginx is not up yet.
22. The in-threshold must be below the out-threshold; startup refuses otherwise.
23. A dead container is not capacity: the rule counts reachable instances only, scale-in removes a dead container first, and at Max with a dead container a scale-out may start one more container.
24. The 429 body names the instance (`instance_name`), so the page can send a rejected request's dot to the right rail.

## Review findings rejected

Each one is in [TICKETS.md, "Review"](TICKETS.md#review).

- **Window behind an interface in `appserver`.** The window is pure in-process logic with time as a parameter. CLAUDE.md asks for seams around external dependencies.
- **`/{$}` instead of the catch-all route in the app.** The brief counts every path except `/health` and `/stats`, and nginx strips `/proxy/` to `/`.
- **413 for oversized `/api/config` bodies.** These are already a 400, and a local demo gains nothing from another status code.
- **Serialising overlapping non-action ticks.** A slow poll can publish data one tick old, and the next tick corrects it within 2 s.
- **Guarding `PickScaleIn` against an empty list.** Unreachable: scale-in needs `Count > Min >= 1`.
- **Second review, left on purpose:** the `num` and `integer` closures in `loadConfig` look alike but parse different types; `Pool.List` only calls `list(true)` because `Apply` needs `list(false)`; the click-flow script stays uncommitted (decision 19).

## Visualiser redesign

Darshan asked for it after the build and ran it with `/impeccable`. He chose the Expo Rail direction out of four sketches, the Midnight enamel palette and transit-style motion. The design system is in [DESIGN.md](DESIGN.md), and the review record is in [TICKETS.md, "Visualiser redesign"](TICKETS.md#visualiser-redesign-impeccable-after-the-build).

- **The pass** (top band) holds Serving now at 96 px, the four figures, and the Autoscaler status plate. The plate is always porcelain; its text carries the state.
- **Rails:** one per instance, each in its own line colour. 20 slots is the instance's capacity for 60 s. A slot fills for each request in the window, and the top edges turn red at 80 % or more. A red `429 ×N` stamp counts the instance's rejections in the last 60 s.
- **Dots:** every real response sends a dot from the nginx terminus along its instance's line. A 200 lands in the next free slot. A 429 runs red and stops at the rail's mouth. At most 40 are on screen at once, and none appear with reduced motion.
- **Opening and closing:** a new rail draws its line, then shows its slots, and its name is underlined for 3 s. A removed rail's line retracts.
- **Event log:** the newest line comes first, on a steel band.
- **The dark background** departs on purpose from the workspace rule "light background, dark text": Darshan picked the palette. The other workspace rules hold: changes animate for 300 ms, key numbers are 28 px or larger, all text is 14 px or larger, and the page is one column at 390 px.

The old frontend to-do list, item by item:

1. **Pill colour flash.** Fixed: the plate never changes colour; its text snaps in 3 steps of 100 ms.
2. **Tiles flicker under load.** Fixed: only Serving now, the plate and the slots snap. The other figures change in place.
3. **Sixth tile wraps at 1280 px.** Fixed: the figures are one band.
4. **Utilization dominates each card.** Fixed: rail figures are 24 px, and the slots carry the state.
5. **Page too tall at 390 px.** Fixed: the pass and the rails are compact, and the traffic bar sticks to the bottom, so you can watch the rails while you change the load. With five rails the page is about 1930 px tall, down from about 3000 px.
6. **"Rejected (429): N" wraps at 390 px.** Fixed: it sits on the first row of the traffic bar. It still does not reset on Stop, on purpose: it is the session total, so overload stays visible. The stamps show the last 60 s per rail.
7. **Slider too narrow at 390 px.** Fixed: it is full width on its own row.
8. **Event log height and wrapping.** Partly fixed: the log is 40 vh tall on mobile. Long lines still wrap at 390 px.
9. **Title wraps at 390 px.** Fixed: the title is 22 px, and the subtitle is hidden on mobile.
10. **Motion.** Fixed: dots, the line draw and retract, and stepped snaps.
    **Still open:** there is no cue for a scale-out that is waiting for the cooldown, or for a container that is starting.
