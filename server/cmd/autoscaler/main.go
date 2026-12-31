// Autoscaler: monitor loop, Docker adapters and the HTTP API on :9000.
package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/docker/docker/client"

	"autoscalelab/internal/api"
	"autoscalelab/internal/dockerpool"
	"autoscalelab/internal/events"
	"autoscalelab/internal/scaler"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		resp, err := http.Get("http://127.0.0.1:9000/api/status")
		if err != nil || resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		os.Exit(0)
	}
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		log.Fatalf("bad configuration: %v", err)
	}
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		log.Fatal(err)
	}
	pool := dockerpool.New(cli, cfg.Pool)
	evlog := events.New(time.Now)
	evlog.Out = os.Stdout
	s := scaler.New(pool, pool, dockerpool.NewHTTPStats(), evlog, cfg.Scaling, time.Now)
	if err := s.Start(); err != nil {
		log.Fatalf("startup: %v", err)
	}
	go func() {
		for range time.Tick(cfg.Poll) {
			go s.Tick()
		}
	}()
	// No WriteTimeout: /api/events is a long-lived SSE stream.
	srv := &http.Server{Addr: ":9000", Handler: api.New(s, evlog, func() { go s.Tick() }), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
