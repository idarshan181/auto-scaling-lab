# One build stage compiles both binaries; each runtime target is a static binary on scratch.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/app \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/autoscaler ./cmd/autoscaler

FROM scratch AS app
COPY --from=build /out/app /app
EXPOSE 5000
# No curl in scratch: the binary checks its own /health.
HEALTHCHECK --interval=5s --timeout=3s --start-period=5s --retries=3 CMD ["/app", "healthcheck"]
ENTRYPOINT ["/app"]

FROM scratch AS autoscaler
COPY --from=build /out/autoscaler /autoscaler
EXPOSE 9000
HEALTHCHECK --interval=2s --timeout=3s --retries=20 CMD ["/autoscaler", "healthcheck"]
ENTRYPOINT ["/autoscaler"]
