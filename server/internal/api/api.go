// Package api serves the autoscaler's HTTP routes from the scaler's last snapshot.
package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"autoscalelab/internal/events"
	"autoscalelab/internal/scaler"
	"autoscalelab/internal/scaling"
)

// tick triggers one extra scaler tick after a config change.
func New(s *scaler.Scaler, log *events.Log, tick func()) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, s.Status())
	})
	mux.HandleFunc("GET /api/instances", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"instances": s.Instances()})
	})
	mux.HandleFunc("POST /api/config", func(w http.ResponseWriter, r *http.Request) {
		config(w, r, s, log, tick)
	})
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) { stream(w, r, s, log) })
	return mux
}

func config(w http.ResponseWriter, r *http.Request, s *scaler.Scaler, log *events.Log, tick func()) {
	bad := func(field, msg string) { writeJSON(w, 400, map[string]string{"error": msg, "field": field}) }
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if len(bytes.TrimSpace(body)) == 0 {
		bad("", "nothing to update")
		return
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(body, &raw) != nil {
		bad("", "body must be a JSON object")
		return
	}
	var lo, hi *int
	got := 0
	for _, f := range []struct {
		field string
		dst   **int
	}{{"min_instances", &lo}, {"max_instances", &hi}} {
		v, ok := raw[f.field]
		if !ok {
			continue
		}
		got++
		// Atoi rejects 2.5 and "3" (a JSON string keeps its quotes).
		n, err := strconv.Atoi(string(bytes.TrimSpace(v)))
		if err != nil || n < scaling.MinLimit || n > scaling.MaxLimit {
			bad(f.field, fmt.Sprintf("%s must be an integer from %d to %d", f.field, scaling.MinLimit, scaling.MaxLimit))
			return
		}
		*f.dst = &n
	}
	if got == 0 {
		bad("", "nothing to update")
		return
	}
	newLo, newHi, field, err := s.UpdateLimits(lo, hi)
	if err != nil {
		bad(field, err.Error())
		return
	}
	log.Add(fmt.Sprintf("Configuration updated. Min: %d, Max: %d.", newLo, newHi))
	tick()
	writeJSON(w, 200, map[string]int{"min_instances": newLo, "max_instances": newHi})
}

func stream(w http.ResponseWriter, r *http.Request, s *scaler.Scaler, log *events.Log) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", 500)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")

	backlog, live, cancel := log.Subscribe(200)
	defer cancel()
	for _, line := range backlog {
		writeEvent(w, events.Event{Type: "message", Data: line})
	}
	st, _ := json.Marshal(s.Status())
	in, _ := json.Marshal(map[string]any{"instances": s.Instances()})
	writeEvent(w, events.Event{Type: "status", Data: string(st)})
	writeEvent(w, events.Event{Type: "instances", Data: string(in)})
	fl.Flush()

	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-live:
			writeEvent(w, e)
		case <-keepalive.C:
			fmt.Fprint(w, ": keepalive\n\n")
		}
		fl.Flush()
	}
}

func writeEvent(w io.Writer, e events.Event) {
	if e.Type == "message" {
		b, _ := json.Marshal(map[string]string{"message": e.Data})
		fmt.Fprintf(w, "data: %s\n\n", b)
		return
	}
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Type, e.Data)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
