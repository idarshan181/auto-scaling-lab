package appserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"autoscalelab/internal/window"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func newHandler() http.Handler {
	return New("app-1", "abc123", 20, window.New(20), func() time.Time { return t0 })
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec
}

func TestOverloadedAfterCapacity(t *testing.T) { // test 4
	h := newHandler()
	for i := 1; i <= 20; i++ {
		if rec := get(h, "/"); rec.Code != 200 {
			t.Fatalf("request %d: %d", i, rec.Code)
		}
	}
	rec := get(h, "/")
	if rec.Code != 429 {
		t.Fatalf("21st: %d", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"error":"overloaded","capacity":20,"instance_name":"app-1"}` {
		t.Fatalf("body %s", got)
	}
}

func TestRequestExpiresThroughHandler(t *testing.T) {
	clock := t0
	h := New("app-1", "abc123", 1, window.New(1), func() time.Time { return clock })
	if rec := get(h, "/"); rec.Code != 200 {
		t.Fatalf("first: %d", rec.Code)
	}
	if rec := get(h, "/"); rec.Code != 429 {
		t.Fatalf("second: %d", rec.Code)
	}
	clock = t0.Add(61 * time.Second)
	if rec := get(h, "/"); rec.Code != 200 {
		t.Fatalf("after 61 s: %d", rec.Code)
	}
}

func TestHealthAndStatsNotCounted(t *testing.T) { // test 5
	h := newHandler()
	for range 30 {
		get(h, "/health")
		get(h, "/stats")
	}
	var s map[string]any
	if err := json.Unmarshal(get(h, "/stats").Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"instance_name": "app-1", "instance_id": "abc123", "requests_last_60s": 0.0, "capacity": 20.0, "utilization_percent": 0.0}
	if len(s) != len(want) {
		t.Fatalf("fields: %v", s)
	}
	for k, v := range want {
		if s[k] != v {
			t.Fatalf("%s = %v, want %v", k, s[k], v)
		}
	}
	if rec := get(h, "/health"); rec.Body.String() != "{\"status\":\"healthy\",\"instance_name\":\"app-1\"}\n" {
		t.Fatalf("health: %q", rec.Body.String())
	}
}
