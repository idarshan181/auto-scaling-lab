// App service: one instance of the pool, a rolling 60 s window behind HTTP.
package main

import (
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"autoscalelab/internal/appserver"
	"autoscalelab/internal/window"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		resp, err := http.Get("http://127.0.0.1:5000/health")
		if err != nil || resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		os.Exit(0)
	}
	capacity := 20
	if v := os.Getenv("CAPACITY_PER_MINUTE"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			log.Fatalf("CAPACITY_PER_MINUTE must be a positive integer, got %q", v)
		}
		capacity = n
	}
	// The container hostname is the short container id.
	id, _ := os.Hostname() // on error id is empty: instance_id is informational, so harmless
	h := appserver.New(os.Getenv("INSTANCE_NAME"), id, capacity, window.New(capacity), time.Now)
	log.Fatal(http.ListenAndServe(":5000", h))
}
