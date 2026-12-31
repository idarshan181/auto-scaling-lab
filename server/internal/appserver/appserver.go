// Package appserver is the HTTP handler of one app instance.
package appserver

import (
	"encoding/json"
	"net/http"
	"time"

	"autoscalelab/internal/window"
)

// New returns the app handler: /health and /stats are free, every other path spends window capacity.
func New(name, id string, capacity int, w *window.Window, now func() time.Time) http.Handler {
	stats := func() map[string]any {
		t := now()
		count, util := w.Snapshot(t)
		return map[string]any{
			"instance_name":       name,
			"instance_id":         id,
			"requests_last_60s":   count,
			"capacity":            capacity,
			"utilization_percent": util,
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(rw http.ResponseWriter, _ *http.Request) {
		writeJSON(rw, 200, struct {
			Status       string `json:"status"`
			InstanceName string `json:"instance_name"`
		}{"healthy", name})
	})
	mux.HandleFunc("/stats", func(rw http.ResponseWriter, _ *http.Request) {
		writeJSON(rw, 200, stats())
	})
	mux.HandleFunc("/", func(rw http.ResponseWriter, _ *http.Request) {
		if !w.Allow(now()) {
			writeJSON(rw, 429, struct {
				Error        string `json:"error"`
				Capacity     int    `json:"capacity"`
				InstanceName string `json:"instance_name"` // lets the page send the rejected request's dot to the right rail
			}{"overloaded", capacity, name})
			return
		}
		writeJSON(rw, 200, stats())
	})
	return mux
}

func writeJSON(rw http.ResponseWriter, code int, v any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(code)
	_ = json.NewEncoder(rw).Encode(v)
}
