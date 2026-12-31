.PHONY: up down test test-int dev logs scan hooks

up:
	docker compose up -d --build --wait

# Stop the autoscaler first so it cannot create more, then remove the containers it made:
# compose cannot remove autoscale-net while they are still attached.
down:
	-docker compose stop autoscaler
	docker ps -aq --filter label=autoscale.role=app | xargs -r docker rm -f
	docker compose down -v

test:
	! grep -n '5432:' compose.yaml  # host port 5432 stays free
	cd server && go test ./...

# Real Docker: needs the app image, so build it first.
test-int:
	docker compose build app-1
	cd server && go test -tags integration -count=1 ./internal/dockerpool/...

# Everything runs in Docker (the autoscaler reaches apps by container name); attached logs.
dev:
	docker compose up --build

logs:
	docker compose logs -f autoscaler

scan:
	gitleaks detect --no-banner --redact

hooks:
	git config core.hooksPath .githooks
