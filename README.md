# Auto-scaling lab

Brief 03 from my System Design Build Plan ([docs/BRIEF.md](docs/BRIEF.md)). Language: Go.

There is a short video of this lab at [idarshan18.com/work](https://www.idarshan18.com/work).

## What this shows

Traffic from the browser rises until the app containers hit their per-minute capacity. An autoscaler watches the average utilization and starts new real Docker containers, adds them to an nginx pool (rewrite `upstream.conf`, `nginx -t`, reload), and removes the extra ones one at a time when traffic stops. Scale-in takes the instance out of the pool before stopping it, so no new request is sent to a container that is stopping. It does not wait for requests already running there. To break it: push the traffic slider past what five instances can serve and watch the 429s, or `docker stop` a running instance and see it go unreachable.

## Run

    make up      # build and start app-1, app-2, autoscaler and nginx
    # open http://localhost:8003
    make down    # remove the containers the autoscaler created, then the stack
    make test    # unit tests
    make test-int  # real-Docker integration test (builds the app image first)

`make down` also removes the containers the autoscaler created (label `autoscale.role=app`); plain `docker compose down` would leave them behind and fail to remove the network.

## Config (env, set in `.env` or the shell)

| Variable | Default | Meaning |
|---|---|---|
| `HOST_PORT` | 8003 | host port of nginx (page, `/api/`, `/proxy/`) |
| `MIN_INSTANCES` / `MAX_INSTANCES` | 2 / 5 | pool size limits (1-20) |
| `CAPACITY_PER_MINUTE` | 20 | requests per 60 s one instance accepts before answering 429 |
| `SCALE_OUT_THRESHOLD` / `SCALE_IN_THRESHOLD` | 80 / 20 | average utilization percent |
| `SCALING_COOLDOWN` | 10 | seconds between scale actions, and how long a low state must hold |
| `POLL_INTERVAL` | 2 | seconds between autoscaler ticks |

The autoscaler also reads `APP_IMAGE`, `DOCKER_NETWORK`, `NGINX_CONTAINER` and `UPSTREAM_PATH`; compose sets them. A bad value stops it at startup with a message naming the variable.

## How it works

[docs/HOW-IT-WORKS.md](docs/HOW-IT-WORKS.md): the scaling rule step by step, what really sets a container's capacity, the options and their trade-offs, the lab's limits and a glossary.

## Security note: Docker socket

The autoscaler container mounts `/var/run/docker.sock` so it can create and remove containers and exec into nginx. That gives it root-equivalent control of the Docker host. It is for local development only. Never run this setup on a shared or public host.

## What I learned by breaking it

Not written yet. I fill this in after step 5 of [WALKTHROUGH.md](WALKTHROUGH.md).

## How this was built

I made this lab to learn the topic. I chose it and directed the work. Claude, an AI assistant, wrote the code and the docs. It is inspired by [auto-scaling-demo](https://github.com/DarshanGupta17/auto-scaling-demo).

The study notes are for me to write, not Claude: "Core rule in my own words" and the predictions in [PLAN.md](PLAN.md), and "What I learned by breaking it" above. Blank ones are still to do.

## Licence

[MIT](LICENSE). The bundled fonts and libraries in `viz/` keep their own licences, next to their files.
