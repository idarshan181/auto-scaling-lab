# Auto-Scaling Lab: how it works

**Start here:** run `make up`, open http://localhost:8003, and keep this doc beside the page. Every section below matches something you can see on the page, in the event log or in the code.

Read one section at a time. Some end with a **Checkpoint**: one question to answer before you move on.

Words in *italics* the first time are in the [Glossary](#glossary) at the bottom.

---

## 1. The whole thing in 30 seconds

Traffic goes up and down. If you run enough servers for the peak, most of them sit idle most of the day. If you run enough for the average, the peak fails.

So a small program, the *autoscaler*, watches the pool and changes its size:

1. **Measure:** ask every instance how full it is.
2. **Decide:** compare the average with a high threshold and a low one.
3. **Act:** start one container and add it to the load balancer, or take one out of the load balancer and stop it.
4. **Wait:** let the change show up in the numbers before deciding again.

It is a *feedback loop*, like a thermostat. Starting a container is the easy part. The hard parts are:

- **What to measure.** The signal must rise with demand. Section 5 shows where this lab's signal stops rising.
- **When to do nothing.** Without a pause and a gap between "too hot" and "too cold", the pool grows and shrinks forever. That is *flapping*.
- **What order to act in.** An instance must be healthy before it gets traffic, and must lose its traffic before it stops.

> **In one line:** measure, decide, act, wait. Most of the rule is about when *not* to act.

---

## 2. What we built

### The pieces

| Piece | Where | Job |
|---|---|---|
| Visualiser | `viz/` | One rail per instance, the traffic slider, the Min / Max form, the event log |
| Load balancer | `nginx:1.27-alpine` | Serves the page, sends `/proxy/` to the pool ([nginx.conf:26-27](../nginx/nginx.conf#L26-L27)) and `/api/` to the autoscaler |
| App instance | `server/cmd/app`, `internal/appserver`, `internal/window` | Answers 200 while its 60 s window has room, 429 when it is full |
| Autoscaler | `server/cmd/autoscaler` | Runs a *tick* every 2 s and serves the API on `:9000` |
| Rule | `internal/scaling` | A pure function: numbers in, decision out |
| Loop | `internal/scaler` | One tick: poll, decide, act, log |
| Docker and nginx adapter | `internal/dockerpool`, `internal/upstream` | Containers through the Docker API, `upstream.conf`, nginx reload |

Only nginx has a host port, **8003**, bound to 127.0.0.1 ([compose.yaml:69](../compose.yaml#L69)). The app instances and the autoscaler are reachable only inside the Docker network.

### One request, one tick

```
browser ── /proxy/ ──> nginx ──> app-1, app-2, ... app-N      200, or 429 when full
                         ^            |
          upstream.conf  |            |  GET /stats, every 2 s
             + reload    |            v
                         └─────── autoscaler ──> Docker API   create, start, stop, remove
```

The two paths are separate. The autoscaler is not in the request path, so if it dies, the pool keeps serving at its current size.

### Why the core looks the way it does

The rule, `Decide`, has no clock, no Docker and no network ([scaling.go:107](../server/internal/scaling/scaling.go#L107)). It takes the config, its own small memory, the metrics and the time, and returns a decision and the new memory. A cooldown test passes in two timestamps and never sleeps.

The loop around it, `Scaler`, talks to the outside through *seams*:

| Seam | Question it answers | Real adapter | Fake (tests) |
|---|---|---|---|
| `Runtime` ([scaler.go:33](../server/internal/scaler/scaler.go#L33)) | list, create, wait for healthy, remove a container | Docker SDK | in-memory pool |
| `Balancer` ([scaler.go:41](../server/internal/scaler/scaler.go#L41)) | make exactly these names the pool | `upstream.conf` + nginx reload | records each call and its order |
| `StatsFetcher` ([scaler.go:44](../server/internal/scaler/scaler.go#L44)) | how full is this instance? | HTTP GET `/stats` | a map |
| clock | what time is it? | `time.Now` | set by hand |

---

## 3. One instance: the 60-second window

Each app keeps the timestamps of the requests it accepted. For every new request, `Allow` does three things ([window.go:33-42](../server/internal/window/window.go#L33-L42)):

1. Drop every timestamp that is 60 s old or older ([`prune`](../server/internal/window/window.go#L24)).
2. If 20 are left, refuse. The app answers **429** ([appserver.go:36-37](../server/internal/appserver/appserver.go#L36-L37)).
3. Otherwise record this request and accept it.

Utilization is `count / capacity × 100`, rounded to 2 decimals ([window.go:50](../server/internal/window/window.go#L50)). 7 of 20 is 35 %.

Two details matter later:

- **A refused request is not recorded.** Step 2 returns before step 3. Section 5 is about what that hides.
- **`/health` and `/stats` do not count.** Every other path does ([appserver.go:12](../server/internal/appserver/appserver.go#L12)). If polling counted, the autoscaler would create load by measuring it: 30 polls a minute against a capacity of 20.

It is a *rolling window*, so it has a memory. After traffic stops, the count falls only as each request turns 60 s old. The number you see is always "the last minute", never "right now".

> **In one line:** an instance is a bucket of 20 requests, and each one leaves 60 s after it arrived.

**Checkpoint:** traffic jumps from 0 to a steady level. How long until the window tells the whole truth about that level?

---

## 4. One tick, end to end

The loop starts a tick every `POLL_INTERVAL`, 2 s by default ([main.go:42-43](../server/cmd/autoscaler/main.go#L42-L43)). `Tick` ([scaler.go:196](../server/internal/scaler/scaler.go#L196)) then does this:

| # | Step | What really happens |
|---|---|---|
| 1 | Copy the config | One copy for the whole tick, so a "Save limits" click cannot change the limits halfway through. |
| 2 | Try the action lock | If a scale-out or scale-in is still running, refresh the numbers, make no decision and return ([scaler.go:202](../server/internal/scaler/scaler.go#L202)). |
| 3 | List and poll | Every container with the label `autoscale.role=app`, running or stopped, polled in parallel with a 3 s timeout ([pool.go:210](../server/internal/dockerpool/pool.go#L210)). |
| 4 | Aggregate | `Count`, `Avg` and `Total` over the instances that answered ([scaling.go:82](../server/internal/scaling/scaling.go#L82)). |
| 5 | Decide | The rule in section 6. |
| 6 | Publish | Status and instances go to the page over *SSE*. |
| 7 | Act | At most **one** container added or removed, while holding the lock. |
| 8 | Stamp the time | `LastScaleAt` is set when the action **ends**, whether it worked or not ([scaler.go:255](../server/internal/scaler/scaler.go#L255)). |

**Why lock before reading?** If the tick read the numbers first and then waited for the lock, it could decide with a picture of the pool from before the last action.

**Why stamp the time after a failed action too?** A broken image fails its health check every time. Without the stamp, the next tick would try again 2 s later, forever. With it, retries are at least one cooldown apart.

**An instance that does not answer** is marked `unreachable` and is left out of all three numbers. A dead container is not capacity, and counting it as 0 % busy would pull the average down exactly when the pool has lost a member.

> **In one line:** many ticks may measure at once, but only one may act.

---

## 5. The signal, and its blind spot

The rule sees the pool as three numbers:

| Number | Meaning |
|---|---|
| `Count` | instances that answered |
| `Avg` | the mean of their utilizations |
| `Total` | requests they accepted in the last 60 s |

**Why the average?** One instance can be hot by chance. Adding capacity helps when the pool as a whole is busy, and nginx shares requests between all the servers in the pool. The price: an average hides one instance that is stuck at 100 % beside idle ones.

**The blind spot.** Rejected requests never enter a window (section 3). So:

- Utilization stops at 100 %. An overload of 20 % looks the same as an overload of 200 %.
- `Total` and the "Incoming (last 60s)" figure count **accepted** requests, not demand. The page counts the 429s it receives itself, in the browser. The autoscaler never hears about them.

Real systems count demand that was not served as well: *queue depth*, or the rate of 429 and 503 responses.

**New containers pull the average down.** A new instance starts with an empty window and a utilization of 0 %. Two full instances and one new one average 67 %, which is below the threshold, although nothing about the demand has changed. In an earlier run of this lab, 8 containers at 5 req/s showed "Steady" at a 78 % average while more than half of the requests failed. The demand was 300 req/min and the capacity was 8 × 20 = 160 req/min. Those numbers alone mean that about 47 % must fail over a full minute; within a shorter stretch it can be more. "Steady" there meant "the windows are still filling", not "all is well".

> **In one line:** a saturated signal tells you *that* you are short, not *by how much*.

---

## 6. The rule

All of it is in `Decide` ([scaling.go:107-143](../server/internal/scaling/scaling.go#L107-L143)). With the defaults: Min 2, Max 5, capacity 20, out-threshold 80 %, in-threshold 20 %, cooldown 10 s.

```mermaid
flowchart TD
  A[Count, Avg, Total] --> B{Avg > 80 %?}
  B -- yes --> C{Count >= Max?}
  C -- yes --> D[at_max: do nothing]
  C -- no --> E{cooldown over?}
  E -- no --> F[scaling_out: wait]
  E -- yes --> G[ADD ONE]
  B -- no --> H{Count > Min, and<br/>low average or fits in one fewer?}
  H -- no --> I[steady]
  H -- yes --> J{low for a full cooldown,<br/>and cooldown over?}
  J -- no --> K[low_load: wait]
  J -- yes --> L[REMOVE ONE]
```

### Scale out

- The test is `Avg > OUT`, strictly above ([scaling.go:111](../server/internal/scaling/scaling.go#L111)). Exactly 80 % does nothing.
- There is no "must stay high for a while" gate. The first high tick acts if the cooldown is over. Being late on the way up costs users errors.
- One container per action, however large the gap is.

### Scale in: two triggers

Either one makes the pool "low" ([scaling.go:123-124](../server/internal/scaling/scaling.go#L123-L124)):

| Trigger | Question it asks | Log line |
|---|---|---|
| `Avg < IN` | Is the pool nearly idle **now**? | `LOW LOAD DETECTED` |
| `Total <= (Count − 1) × Capacity × OUT / 100` | Would the same traffic still fit under the out-threshold with **one fewer** instance? | `EXCESS CAPACITY DETECTED` |

The second one is the *headroom* check. The unit test's example: 3 instances and 32 requests in the window. Two instances can hold 2 × 20 × 0.8 = 32, so one can go. With 33 requests it stays.

The headroom check looks at the pool **after** the change. Since 32 requests on two instances is an average of exactly 80 %, and scale-out needs *more* than 80 %, the same traffic cannot cause an immediate scale-out again.

### Scale in: two gates

Being low is not enough. Both of these must hold ([scaling.go:129-130](../server/internal/scaling/scaling.go#L129-L130)):

1. **Low for a full cooldown.** `LowSince` is set on the first low tick. Any tick that is not low clears it, and the wait starts again.
2. **The last action ended at least one cooldown ago.**

After a scale-in, `LowSince` is cleared too, so each removal must earn its own quiet period. The pool therefore steps down slowly. On the real stack, one instance left about every 14 s.

### Why the two directions differ

| | Scale out | Scale in |
|---|---|---|
| Evidence needed | one tick | a full cooldown of low ticks |
| Cost of a mistake | one container you did not need | rejected requests |

Up fast, down slowly. Most real autoscalers make the same choice (section 9).

### What the status plate says

| Status | Meaning |
|---|---|
| Steady | nothing to do |
| Scaling out | a container is starting, **or** load is high and the cooldown is still running |
| At max | load is high and `Count` has reached Max |
| Low load | a scale-in is waiting for its gates |
| Scaling in | a container is being removed |

After an action, "Steady" and "Low load" are hidden for 5 s behind the last action's status, so that you can see it ([`held`](../server/internal/scaling/scaling.go#L146)).

> **In one line:** add one on the first proof of high load; remove one only after a full cooldown of proof that the rest can cope.

**Checkpoint:** why does the headroom check use the *out* threshold and not the *in* threshold?

---

## 7. Acting: order is everything

### Scale out: healthy first, traffic second

[`scaleOut`](../server/internal/scaler/scaler.go#L288):

1. Pick the name: one above the highest suffix in the pool ([`NextName`](../server/internal/scaling/scaling.go#L174)).
2. Create and start the container, with the pool's label ([`Create`](../server/internal/dockerpool/pool.go#L62)). On the Docker network its name is also its DNS name.
3. Wait until Docker reports it **healthy**, checking every second for up to 60 s ([`WaitHealthy`](../server/internal/dockerpool/pool.go#L85), [scaler.go:20](../server/internal/scaler/scaler.go#L20)).
4. Write the new pool and reload nginx.

If the health check fails, the container is removed and nginx never hears of it. If the reload fails, the container is removed and the old pool is written back.

**Why about 18 s per instance?** That was measured on the real stack, and it adds up from the settings: a 10 s cooldown, up to 2 s until the next tick, and about 6 s to become healthy. The first health check runs about 5 s after the start, because the image sets `--interval=5s` ([Dockerfile:14](../server/Dockerfile#L14)).

### Scale in: traffic first, container second

[`scaleIn`](../server/internal/scaler/scaler.go#L313):

1. Pick the target: an unreachable instance first, otherwise the highest number ([`PickScaleIn`](../server/internal/scaling/scaling.go#L178)).
2. Write the pool **without** it and reload nginx ([scaler.go:329](../server/internal/scaler/scaler.go#L329)).
3. Only then stop and remove the container ([scaler.go:334](../server/internal/scaler/scaler.go#L334)). Docker allows it 10 s to stop before killing it ([pool.go:110](../server/internal/dockerpool/pool.go#L110)).

If the reload fails, the container is kept: nginx may still be sending it traffic.

**Why the highest number?** It keeps the pool tidy: `app-1` and `app-2` belong to compose, and the extras go in reverse order. Nothing in the apps is worth more on one instance than on another, because they hold no user data.

### How nginx learns the new pool

nginx reads a small file ([`Render`](../server/internal/upstream/upstream.go#L14)):

```nginx
upstream backend {
    server app-1:5000;
    server app-2:5000;
    server app-3:5000;
}
```

[`Apply`](../server/internal/dockerpool/pool.go#L123) changes it in four steps:

1. **Keep only running containers.** Docker's DNS cannot resolve a stopped one, and nginx refuses a config with a name it cannot resolve.
2. **Write a temp file, then rename it** over `upstream.conf` ([upstream.go:45](../server/internal/upstream/upstream.go#L45)). The rename is *atomic*: nginx reads the whole old file or the whole new one.
3. **`nginx -t`**: check the config without using it.
4. **`nginx -s reload`**: use it. If nginx rejects the file in step 3 or 4, the old file is put back.

**Why a reload does not cut requests off:** nginx starts new worker processes with the new config, and tells the old ones to finish the requests they hold and then exit ([nginx docs](https://nginx.org/en/docs/control.html)).

**Why the directory is mounted, not the file** ([compose.yaml:72](../compose.yaml#L72)): a rename makes a new *inode*. A single-file bind mount keeps pointing at the old one, so nginx would never see the change.

> **In one line:** join after healthy, leave before stopping.

**Checkpoint:** both directions end with "nginx reloaded" and "container changed", but in the opposite order. What would a user see if scale-out used the scale-in order?

---

## 8. What a container's capacity really is

### The lab's capacity is a fake limit

`CAPACITY_PER_MINUTE=20` is only a counter ([window.go:37](../server/internal/window/window.go#L37)). The container is nowhere near busy when it says no. The counter checks "20 requests in the last 60 s, so reject". It exists so that overload happens at a speed you can follow in a browser.

A real container has no such wall. As load rises it gets slower, then requests time out, then it may run out of memory. Its capacity is the number of requests per second it can serve before latency or errors cross your limit. That number is **measured, not configured**.

### What sets real capacity

The first resource to run out, the *bottleneck*:

| Resource | What uses it up |
|---|---|
| CPU | Work done per request: JSON parsing, templates, crypto, compression |
| Concurrency slots | Thread pool size, worker count, the event loop (Python gunicorn workers, Java threads, a single-threaded Node process) |
| Waiting on I/O | Database queries and calls to other services. A slot stays busy while it waits. |
| Database connection pool | Often 10 to 20 connections per container. When all are in use, requests queue. |
| Memory | Memory per request times concurrent requests, plus garbage-collection pauses |
| Downstream limits | The database itself, or a third-party API's rate limit |

### Two formulas

For CPU-bound work:

```
max RPS ≈ cores / CPU time per request
```

Example: 1 vCPU and 5 ms of CPU per request gives 1 / 0.005 = 200 requests per second.

For work that mostly waits, use *Little's Law* (things in flight = arrival rate × time each spends in the system):

```
max RPS ≈ concurrent slots / time per request
```

Example: 10 database connections and 50 ms per request gives 10 / 0.05 = 200 requests per second, even with the CPU at 5 %.

The container's ceiling is the smaller of the two.

### Why nobody runs at 100 %

As a server gets busier, the time a request waits in the queue grows sharply:

```
wait ≈ service time × ρ / (1 − ρ)        ρ = utilization, from 0 to 1
```

| Utilization | Queue wait compared with service time |
|---|---|
| 50 % | 1× |
| 80 % | 4× |
| 90 % | 9× |
| 99 % | 99× |

This is the textbook result for one server with random arrivals and random service times (the M/M/1 queue). Real services differ in the numbers, not in the shape of the curve.

That is why scale-out thresholds sit around 60 to 80 %. The lab's 80 % comes from the same idea, although a counter has no queue. The spare 20 % has a second job: it carries the traffic while a new container starts.

### How real teams find the number

1. Run one container with fixed limits, for example `--cpus=1 --memory=512m`.
2. Increase the load step by step with a load-testing tool such as `k6`, `wrk`, `hey` or `vegeta`.
3. Watch *p99 latency* (the slowest 1 % of requests) and the error rate.
4. The load at which p99 breaks your target (for example 300 ms) is the capacity.
5. Set the autoscaler's target to about 60 to 70 % of that.

### Rough orders of magnitude

These are rules of thumb, not benchmarks. They vary by 10× or more between services. Always measure your own.

| Kind of service | Per vCPU |
|---|---|
| Go returning JSON, no database | tens of thousands of requests per second |
| Typical CRUD API with one database query | hundreds to low thousands |
| Python sync worker (Django, Flask) | tens to hundreds per worker |
| Heavy work (image resizing, PDFs, ML inference) | single digits to tens |

### More containers do not always mean more capacity

If the database is the bottleneck, adding app containers does not help. It sends **more** load to the database. An autoscaler that watches only the app can make this kind of outage worse.

### Saying no on purpose

Real systems also reject on purpose. This is *load shedding*. Envoy, for example, limits the parallel requests to a cluster (`max_requests`, [1024 by default](https://www.envoyproxy.io/docs/envoy/latest/api-v3/config/cluster/v3/circuit_breaker.proto)) and answers 503 above the limit; its docs say it is "nearly always better to [fail quickly](https://www.envoyproxy.io/docs/envoy/latest/intro/arch_overview/upstream/circuit_breaking)". Services also set their own concurrency limits and return 503 when they are reached. The lab's 429 is a toy version of that. It shows why a fast "no" beats a slow timeout: the client knows at once, and the server spends almost nothing.

> **In one line:** capacity is the load at which the first resource runs out, and you find it by testing.

**Checkpoint:** a container has 4 vCPUs, uses 10 ms of CPU per request, and holds one of 10 database connections for 40 ms per request. What is its ceiling, and which resource sets it?

---

## 9. The options, and what each one trades

### The knobs in this lab

Set them in `.env` or the shell. They are checked at startup ([config.go:54-62](../server/cmd/autoscaler/config.go#L54-L62)). Min and Max can also be changed on the page while it runs.

| Knob | Default | Lower | Higher |
|---|---|---|---|
| `SCALE_OUT_THRESHOLD` | 80 % | Reacts earlier, more spare room, more idle containers | Cheaper, but less room while a container starts. At 100 the lab never scales out: utilization cannot go above 100. |
| `SCALE_IN_THRESHOLD` | 20 % | The low-average trigger fires in fewer cases | It fires in more cases. Too close to the out-threshold, the pool can flap. It must be below it, or startup fails ([config.go:74](../server/cmd/autoscaler/config.go#L74)). The headroom trigger does not use this knob. |
| `SCALING_COOLDOWN` | 10 s | Follows load closely, but acts before the last change shows in the numbers | Calm, but slow to grow when the gap is large. It is used in both directions. |
| `MIN_INSTANCES` | 2 | Cheaper when idle. At 1, one crash takes the whole service down. | Covers a sudden spike and a crash, costs money all night |
| `MAX_INSTANCES` | 5 | Caps the bill and protects what is behind the app | More room before 429s, and a bigger bill if the traffic is an attack or a retry storm |
| `POLL_INTERVAL` | 2 s | Sees changes sooner, more polling | Adds delay to every decision |
| `CAPACITY_PER_MINUTE` | 20 | Overload comes sooner | Overload needs more traffic |

**Min and Max are gates, not targets.** The rule reads Max only when it wants to add and Min only when it wants to remove. It has no branch that says "bring the count back inside the limits". A Kubernetes ReplicaSet works the other way round: it is given a number and [keeps that many pods running](https://kubernetes.io/docs/concepts/workloads/controllers/replicaset/). This difference is called *imperative* against *desired state*.

### What can trigger a scale-in

| Trigger | Good | Bad |
|---|---|---|
| Low average | Simple, easy to explain | Says nothing about whether the rest can cope |
| Headroom: does it fit in one fewer? | Looks at the result before acting | Needs a trustworthy capacity number, and requests that cost about the same |
| Stabilization window: use the highest recommendation of the last N minutes | Rides out short dips | Holds capacity longer than needed |
| Never automatically | No surprise | You pay for the peak all day |

The lab uses the first two and makes the low state last for a full cooldown.

### How to decide the new size

| Policy | How it decides | Good for | Weak point |
|---|---|---|---|
| **Threshold, one at a time** (this lab, AWS *simple scaling*) | above X, add 1, wait for the cooldown | Learning; small pools | Slow when the gap is large. AWS itself [recommends against it](https://docs.aws.amazon.com/autoscaling/ec2/userguide/ec2-auto-scaling-scaling-cooldowns.html). |
| **Step scaling** | the further above X, the more it adds | Known, uneven load jumps | You tune every step by hand |
| **Target tracking** | "keep the metric at 60 %"; it computes the size | The usual default: one number to choose | The metric must fall when capacity is added |
| **Scheduled** | "20 instances at 08:55 on weekdays" | Known events | Blind to surprises |
| **Predictive** | forecasts from daily and weekly patterns and starts capacity early | Cyclical traffic, slow starts | Needs history; a surprise is still a surprise |
| **Queue-based** | *backlog per worker* | Background jobs | Not for requests a user is waiting on |

These combine: a schedule or a forecast sets the floor, and target tracking handles the rest.

**Target tracking, with numbers.** Kubernetes computes the size directly ([docs](https://kubernetes.io/docs/concepts/workloads/autoscaling/horizontal-pod-autoscale/)):

```
desired = ceil(current × currentMetric / targetMetric)
```

Four instances at 120 % (CPU use is measured against what the pod *requested*, so it can pass 100 %), with a target of 80 %, gives ceil(4 × 120 / 80) = 6. That is two at once, with no walking.

But the formula is only as good as its signal. In this lab the metric cannot pass 100 %, so from 2 instances it would say ceil(2 × 100 / 80) = 3: the same single step. Fed with real demand instead, for example 300 req/min against 16 per instance (80 % of 20), it says ceil(300 / 16) = 19 in one go. **A better policy does not fix a saturated signal.**

**Why the queue is a good signal.** A queue keeps the work it could not do yet, so its length shows the size of the gap. The AWS guide warns against using the raw number of messages, because that ignores how many workers you already have. It uses [backlog per instance](https://docs.aws.amazon.com/autoscaling/ec2/userguide/as-using-sqs-queue.html).

### Horizontal or vertical?

More instances (*horizontal*, this lab) needs a stateless app and a load balancer, and it also survives a crash. A bigger instance (*vertical*) needs no change to the app, but it has a largest size and often needs a restart.

> **In one line:** choose a signal that rises with demand first, and the policy second.

---

## 10. Where you'd see this for real

| System | Signal | How it avoids flapping |
|---|---|---|
| **Kubernetes HPA** ([docs](https://kubernetes.io/docs/concepts/workloads/autoscaling/horizontal-pod-autoscale/)) | CPU utilization (for example a 70 % target), or a custom metric such as requests per second. Checked every 15 s by default. | Does nothing within 10 % of the target. Scale-down uses the highest recommendation of the last 300 s; scale-up has no such wait. |
| **AWS EC2 Auto Scaling, target tracking** ([docs](https://docs.aws.amazon.com/autoscaling/ec2/userguide/as-scaling-target-tracking.html)) | Average CPU, network, or `ALBRequestCountPerTarget`, for example 1000 requests per minute per target. The last one is the closest to this lab. | Scales in more gradually than out. New instances can have a *warm-up* time during which they do not count in the metrics. |
| **Knative** ([docs](https://knative.dev/docs/serving/autoscaling/concurrency/)) | Concurrent requests per container. Default target 100, used at 70 %. | The 70 % leaves room while new pods start. |
| **Cloud Run** ([concurrency](https://docs.cloud.google.com/run/docs/about-concurrency), [autoscaling](https://docs.cloud.google.com/run/docs/about-instance-autoscaling)) | CPU and concurrent requests per instance. The concurrency limit is 80 by default from the console, and 80 × vCPUs from the CLI or Terraform. | Targets 60 % by default and does nothing within 10 % of the target. |
| **KEDA** ([docs](https://keda.sh/docs/latest/concepts/)) | Queue length and other event sources, passed to the HPA. Can scale to zero. | Uses the HPA's rules above one pod. |

Look back at section 5, "New containers pull the average down". The AWS warm-up is the direct answer to it: a new instance is left out of the average until it is ready. When the HPA wants to scale up on CPU, it does the opposite on purpose: it counts pods that are not ready yet as 0 % busy, to avoid adding too many.

**Draining** is the other half of a clean scale-in. An AWS load balancer stops sending new requests to a target that is leaving, and [waits 300 s by default](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/edit-target-group-attributes.html) before it finishes the removal. The lab does the first part and not the second (section 11).

### In a design interview

Say it in this order:

1. **The signal**, and why it rises with demand: CPU for CPU-bound work, concurrency for I/O-bound work, backlog for workers.
2. **The target**, about 60 to 70 %, because of the queue curve and the start-up time.
3. **Min and Max**: Min for crashes and sudden spikes, Max for the bill and the database.
4. **Up fast, down slowly.**
5. **What happens before new capacity arrives:** shed load, queue it, or keep headroom. Autoscaling takes seconds to minutes. It does not save you from a spike that takes one second.

Then name the catch: **is the app really the bottleneck?**

---

## 11. Limits of this lab (good talking points)

- **Capacity is a counter, not a resource** (section 8). Nothing gets slower here, so you see 429s but never the latency curve.
- **The autoscaler cannot see rejections** (section 5). It knows it is short, not by how much.
- **One container per cooldown.** Large gaps close slowly.
- **The signal is up to 60 s old.** The window that makes the numbers smooth also makes them slow to fall.
- **No connection draining.** `nginx -s reload` returns before the old workers have finished, and the container is told to stop right after. The app has no graceful shutdown ([main.go:34](../server/cmd/app/main.go#L34)), so a request still in flight on that instance could be cut off. App responses take almost no time, so this is hard to hit here. With requests that take seconds it would matter.
- **nginx is told only when the pool changes.** If a container dies, the autoscaler leaves it out of the average, but it does not rewrite `upstream.conf` until the next scale action. In between, nginx copes alone: by default it [tries the next server](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_next_upstream) after a connection error, and [avoids the failed one](https://nginx.org/en/docs/http/ngx_http_upstream_module.html#server) for a short time.
- **Dead containers are not replaced as such.** A dead instance lowers `Count`, and the pool grows only if the average of the others passes the threshold. An AWS Auto Scaling group [replaces an unhealthy instance](https://docs.aws.amazon.com/autoscaling/ec2/userguide/ec2-auto-scaling-health-checks.html) to keep its desired capacity.
- **A 429 is final.** nginx does not try another instance after a 429 unless `proxy_next_upstream` lists it, so a request can be refused while another instance has room.
- **One machine.** The "new" containers share the same CPU and memory. Real scaling also has to find or start a machine, which adds time.
- **One autoscaler, state in memory.** After a restart it forgets the cooldown and the low period. Two copies would act twice: the lock is inside one process.
- **The Docker socket is mounted into the autoscaler** ([compose.yaml:43](../compose.yaml#L43)). That is root-equivalent control of the host. Local use only.

---

## 12. API cheat sheet

All through nginx at `http://localhost:8003`. The full contract is in [PLAN.md](../PLAN.md#api-contract-autoscaler-reached-through-nginx-at-httplocalhost8003).

| Method | Path | Notes |
|---|---|---|
| GET | `/proxy/` | One request to the pool. 200 with the instance's stats, or 429 `{error, capacity, instance_name}` |
| GET | `/api/status` | Count, limits, thresholds, average, `incoming_rpm`, `scaling_status`, from the last tick |
| GET | `/api/instances` | One entry per container, `running` or `unreachable` |
| POST | `/api/config` | `{"min_instances"?, "max_instances"?}`, integers 1–20 and min ≤ max; 400 names the field. Triggers one extra tick. |
| GET | `/api/events` | SSE: the last 200 log lines, then live `message`, `status` and `instances` events |

```bash
curl -s localhost:8003/proxy/                  # spend one slot of one instance
curl -s localhost:8003/api/status
cat shared/upstream.conf                       # the pool nginx was last given
docker ps --filter label=autoscale.role=app    # the pool Docker is running
```

### Make commands

| Command | Does |
|---|---|
| `make up` | Build and start app-1, app-2, autoscaler and nginx; wait until all are healthy |
| `make down` | Stop the autoscaler, remove every `autoscale.role=app` container, then `compose down -v` |
| `make test` | Fast tests on fakes |
| `make test-int` | Docker adapter tests against the real engine |
| `make logs` | Follow the autoscaler's event log |
| `make scan` | gitleaks |

---

## 13. What next

- Answer the questions in [WALKTHROUGH.md](../WALKTHROUGH.md).
- Write your predictions in the PLAN.md "Failure modes to inject" table **before** you run each one.
- Then write "Core rule in my own words" in PLAN.md.

---

## Glossary

### The idea

- **Autoscaler**: a program that changes the number of instances to match the load.
- **Instance**: one running copy of the app. Here, one container.
- **Pool**: all the instances behind the load balancer.
- **Scale out / scale in**: add / remove instances (*horizontal* scaling).
- **Scale up / scale down**: a bigger / smaller instance (*vertical* scaling). Some systems, Kubernetes among them, also use these words for adding and removing instances.
- **Feedback loop**: measure, act, then measure the effect of the action.
- **Flapping**: growing and shrinking again and again without a real change in load.

### The rule

- **Tick**: one pass of the loop: poll, decide, maybe act.
- **Capacity**: how much one instance accepts. Here 20 requests per 60 s.
- **Utilization**: requests in the window divided by capacity, in percent.
- **Rolling window**: the requests of the last 60 s, moving with the clock.
- **Threshold**: the utilization at which the rule wants to act: out above 80 %, in below 20 %.
- **Headroom**: spare capacity. The headroom check asks whether the load still fits with one instance fewer.
- **Cooldown**: the pause after an action. Here also the time a low state must last.
- **Stabilization window**: keep the highest recent recommendation, so that a short dip removes nothing.
- **Warm-up**: the time a new instance needs before its numbers count.
- **Desired state**: "there must be N", which the system keeps true. The opposite, *imperative*, is "add one now".
- **At max**: the load is high, but the pool may not grow.
- **Unreachable**: the container exists but did not answer `/stats`.

### Capacity and load

- **Bottleneck**: the first resource to run out.
- **Little's Law**: things in flight = arrival rate × time in the system.
- **ρ (rho)**: utilization from 0 to 1 in queueing formulas.
- **p99 latency**: 99 % of requests are faster than this.
- **Queue depth / backlog per worker**: work waiting, in total or per worker.
- **Load shedding**: rejecting some requests on purpose to protect the rest.
- **429 Too Many Requests / 503 Service Unavailable**: the two usual ways to say "not now".
- **Target tracking**: name a metric value, and the system computes the size.
- **Predictive scaling**: start capacity from a forecast, before the load arrives.

### nginx and Docker

- **Upstream**: nginx's name for the servers it forwards to.
- **Reload**: `nginx -s reload`. New workers take the new config, old ones finish their requests.
- **Atomic rename**: replacing a file in one step, so a reader never sees half of it.
- **Inode**: the filesystem's id for a file. A rename brings in a new one.
- **Connection draining**: no new requests to a leaving instance, then time to finish the current ones.
- **Health check**: a command Docker runs in the container to ask "can you serve?".
- **SSE (Server-Sent Events)**: one long HTTP response on which the server pushes events to the page.

### Code design

- **Pure function**: the result depends only on the inputs, and nothing else changes.
- **Seam**: an interface where a real dependency can be swapped for a fake in tests.
