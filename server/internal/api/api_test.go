package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"autoscalelab/internal/events"
	"autoscalelab/internal/scaler"
	"autoscalelab/internal/scaling"
)

type fake struct{}

func (fake) List() ([]scaler.Instance, error) {
	return []scaler.Instance{{Name: "app-1", ID: "3f2a9c1b7d4e0000"}, {Name: "app-2", ID: "aaaaaaaaaaaa"}}, nil
}
func (fake) Create(string) (string, error)           { return "", nil }
func (fake) WaitHealthy(string, time.Duration) error { return nil }
func (fake) Remove(string) error                     { return nil }
func (fake) Apply([]string) error                    { return nil }
func (fake) Fetch(string) (scaler.Stats, error) {
	return scaler.Stats{Requests: 4, Capacity: 20, Utilization: 20}, nil
}

type env struct {
	srv   *httptest.Server
	s     *scaler.Scaler
	log   *events.Log
	ticks int
}

func setup(t *testing.T) *env {
	t.Helper()
	e := &env{}
	now := func() time.Time { return time.Date(2026, 1, 1, 14, 2, 7, 0, time.UTC) }
	e.log = events.New(now)
	cfg := scaling.Config{Min: 2, Max: 5, Capacity: 20, OutPct: 80, InPct: 20, Cooldown: 10 * time.Second}
	e.s = scaler.New(fake{}, fake{}, fake{}, e.log, cfg, now)
	e.s.Tick()
	e.srv = httptest.NewServer(New(e.s, e.log, func() { e.ticks++ }))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) post(t *testing.T, body string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Post(e.srv.URL+"/api/config", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&m)
	return resp.StatusCode, m
}

func TestConfigRejectsBadInput(t *testing.T) { // test 22
	e := setup(t)
	for _, c := range []struct{ body, field string }{
		{`{"min_instances":0}`, "min_instances"},
		{`{"max_instances":21}`, "max_instances"},
		{`{"min_instances":2.5}`, "min_instances"},
		{`{"max_instances":"3"}`, "max_instances"},
		{`{"min_instances":4,"max_instances":3}`, "max_instances"},
		{`{"min_instances":6}`, "max_instances"}, // current max is 5
		{`{}`, ""},
		{``, ""},
		{" \n\t", ""},
	} {
		code, m := e.post(t, c.body)
		if code != 400 || m["field"] != c.field || m["error"] == "" {
			t.Errorf("%s: %d %v", c.body, code, m)
		}
	}
	if _, m := e.post(t, `{"min_instances":6,"max_instances":4}`); m["error"] != "min_instances must not be greater than max_instances" {
		t.Errorf("%v", m)
	}
	if _, m := e.post(t, `{"min_instances":0}`); m["error"] != "min_instances must be an integer from 1 to 20" {
		t.Errorf("%v", m)
	}
	for _, body := range []string{``, " \n"} {
		if _, m := e.post(t, body); m["error"] != "nothing to update" || m["field"] != "" {
			t.Errorf("%q: %v", body, m)
		}
	}
	if e.ticks != 0 {
		t.Fatal("tick signalled on bad input")
	}
}

func TestConfigAccepts(t *testing.T) { // test 22
	e := setup(t)
	code, m := e.post(t, `{"min_instances":1,"max_instances":4}`)
	if code != 200 || m["min_instances"] != 1.0 || m["max_instances"] != 4.0 {
		t.Fatalf("%d %v", code, m)
	}
	last := e.log.Last(1)[0]
	if last != "[14:02:07] Configuration updated. Min: 1, Max: 4." {
		t.Fatal(last)
	}
	if e.ticks != 1 {
		t.Fatalf("ticks = %d", e.ticks)
	}
	if st := e.s.Status(); st.MinInstances != 1 || st.MaxInstances != 4 {
		t.Fatal(st.MinInstances, st.MaxInstances)
	}
}

func getJSON(t *testing.T, url string) map[string]any {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStatusAndInstancesFields(t *testing.T) { // test 23
	e := setup(t)
	st := getJSON(t, e.srv.URL+"/api/status")
	for _, k := range []string{"active_instances", "min_instances", "max_instances", "capacity_per_instance", "total_capacity", "incoming_rpm", "scaling_status", "average_utilization", "scale_out_threshold", "scale_in_threshold", "scaling_cooldown"} {
		if _, ok := st[k]; !ok {
			t.Errorf("status missing %s", k)
		}
	}
	if st["active_instances"] != 2.0 || st["total_capacity"] != 40.0 || st["incoming_rpm"] != 8.0 || st["average_utilization"] != 20.0 || st["scaling_cooldown"] != 10.0 {
		t.Errorf("%v", st)
	}
	list := getJSON(t, e.srv.URL+"/api/instances")["instances"].([]any)
	first := list[0].(map[string]any)
	for _, k := range []string{"instance_name", "container_id", "requests_last_60s", "capacity", "utilization_percent", "status"} {
		if _, ok := first[k]; !ok {
			t.Errorf("instance missing %s", k)
		}
	}
	if len(list) != 2 || first["container_id"] != "3f2a9c1b7d4e" || first["status"] != "running" {
		t.Errorf("%v", list)
	}
}

func TestEventsStream(t *testing.T) { // test 24
	e := setup(t)
	e.log.Add("hello")
	resp, err := http.Get(e.srv.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers %v", resp.Header)
	}
	sc := bufio.NewScanner(resp.Body)
	var got []string
	for sc.Scan() && len(got) < 5 {
		if sc.Text() != "" {
			got = append(got, sc.Text())
		}
	}
	if got[0] != `data: {"message":"[14:02:07] hello"}` || got[1] != "event: status" || !strings.HasPrefix(got[2], `data: {"active_instances":2`) ||
		got[3] != "event: instances" || !strings.HasPrefix(got[4], `data: {"instances":[`) {
		t.Fatalf("%q", got)
	}
	e.log.Add("live")
	for sc.Scan() {
		if sc.Text() == `data: {"message":"[14:02:07] live"}` {
			return
		}
	}
	t.Fatal("live line not streamed")
}
