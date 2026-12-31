# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Primary: Darshan, a software engineer learning system design by building and breaking each mechanism. He uses this page alone, at a desk, to run the walkthrough in `docs/BRIEF.md`: raise traffic, watch instances appear, stop traffic, watch them go, and fill in the predictions table in `PLAN.md`.

Secondary, later: engineers who see the lab in a demo video or a portfolio link. They have not read the brief and must understand what happened from the screen alone.

## Product Purpose

A local lab that makes horizontal auto-scaling visible with real Docker containers. Browser traffic goes through nginx to a pool of app containers; an autoscaler polls each one, and when average utilization stays above 80 % it starts a new container and adds it to nginx, and when load falls it takes one out of nginx and stops it. Success: after one run the viewer can explain why each instance appeared or left (threshold, cooldown, headroom) and why requests were rejected while the pool was too small.

## Positioning

Every instance on the page is a real container that the autoscaler created through the Docker API, every request goes through a real nginx upstream, and every 429 is a real rejection from an app whose 60-second window is full. Nothing on the page is simulated or pre-animated.

## Operating Context

- Runs at `http://localhost:8003`; nginx serves `viz/`, proxies `/api/` to the autoscaler and `/proxy/` to the app pool. One `make up`, cleanup with `make down`.
- Live data arrives over one SSE stream (`/api/events`): log lines, `status` and `instances` events every 2 s tick. No polling.
- Used alongside `docs/BRIEF.md`, `PLAN.md` (predictions table), `docs/HOW-IT-WORKS.md` (section 8 covers real container capacity), and the terminal (`docker ps`, `make logs`).
- Sessions are minutes long: scale-out takes about 18 s per instance and scale-in waits for the 60 s window to drain, so the page is watched, not clicked continuously.
- Failure injection happens outside the page too (`docker stop app-N`); the page must show the result (an `unreachable` instance, the Active instances tile dropping).

## Capabilities and Constraints

- Every control and figure in the brief's "Screen" section stays, under this page's own labels: the six overview figures (Serving now, Floor / ceiling, Pool room (req/min), Demand, last 60 s, Mean load, Autoscaler), instance rails (Requests (60s), Capacity, Utilization N%, status badge, red at ≥ 80 %), load generator (Send rate slider 0–50, Add 5 req/s, Drop 5 req/s, Stop sending, Turned away (429)), pool limits (Fewest instances, Most instances, Save limits, inline field errors), and the autoscaler log. The click flow 1–5 in the brief must keep working.
- Scaling status pill values: Steady, Scaling out, At max, Low load, Scaling in.
- The API contract in `PLAN.md` does not change.
- Plain HTML, CSS and JavaScript in `viz/`, served by nginx. No build step, no framework, no CDN, no external fonts or assets fetched at runtime.
- Terms used on screen: instance, pool, capacity (requests per minute per instance), utilization, scale out, scale in, cooldown, at max, unreachable, rejected (429).

## Evidence on Hand

- Live data only: instances, utilization, the event log and 429 counts come from the running stack. Defaults: Min 2, Max 5, capacity 20 requests per minute per instance, thresholds 80 % and 20 %, cooldown 10 s.
- No users, testimonials or metrics exist; none may be invented.

## Product Principles

1. **Instances follow load.** The instance count rising and falling with traffic is the headline; average utilization is shown as its reason.
2. **Every step is real.** Show only what the autoscaler and the containers actually did; never fake or pre-animate a scale event.
3. **Every change has a cause on screen.** A new or removed instance is always traceable to a log line that says why (high load, excess capacity, low load).
4. **Overload stays visible.** Rejected requests are part of the story, not an error to hide: they are the gap the autoscaler is closing.
5. **Mechanism over chrome.** Explanation first, dashboard second; no theme that hides how it works.

## Accessibility & Inclusion

All controls reachable by keyboard with visible focus. Meaning never carried by colour alone (the utilization number sits next to every bar, status text in every pill and badge). Respect `prefers-reduced-motion`. Works in one column at 390 px.
