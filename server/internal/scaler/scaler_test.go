package scaler

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"autoscalelab/internal/events"
	"autoscalelab/internal/scaling"
)

// fakes record every call, in order, in one shared slice.
type world struct {
	mu        sync.Mutex
	calls     []string
	instances []Instance
	stats     map[string]Stats
	down      map[string]bool // fetch fails
	healthErr error
	applyErrs []error // consumed one per Apply call
	createGo  chan struct{}
	createIn  chan struct{}
	clock     time.Time
	listErr   error // List fails
}

func (w *world) rec(s string) { w.mu.Lock(); w.calls = append(w.calls, s); w.mu.Unlock() }

func (w *world) List() ([]Instance, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.listErr != nil {
		return nil, w.listErr
	}
	return append([]Instance(nil), w.instances...), nil
}
func (w *world) Create(name string) (string, error) {
	w.rec("Create " + name)
	if w.createGo != nil {
		w.createIn <- struct{}{}
		<-w.createGo
	}
	w.mu.Lock()
	w.instances = append(w.instances, Instance{Name: name, ID: "id-" + name})
	w.mu.Unlock()
	return "id-" + name, nil
}
func (w *world) WaitHealthy(id string, _ time.Duration) error {
	w.rec("WaitHealthy " + id)
	return w.healthErr
}
func (w *world) Remove(id string) error {
	w.rec("Remove " + id)
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, in := range w.instances {
		if in.ID == id {
			w.instances = append(w.instances[:i], w.instances[i+1:]...)
			break
		}
	}
	return nil
}
func (w *world) Apply(names []string) error {
	w.rec("Apply " + strings.Join(names, ","))
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.applyErrs) > 0 {
		err := w.applyErrs[0]
		w.applyErrs = w.applyErrs[1:]
		return err
	}
	return nil
}
func (w *world) Fetch(name string) (Stats, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.down[name] {
		return Stats{}, errors.New("down")
	}
	return w.stats[name], nil
}

var cfg = scaling.Config{Min: 2, Max: 5, Capacity: 20, OutPct: 80, InPct: 20, Cooldown: 10 * time.Second}

func setup(n int, reqs int) (*Scaler, *world, *events.Log) {
	w := &world{stats: map[string]Stats{}, down: map[string]bool{}, clock: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	for i := 1; i <= n; i++ {
		name := fmt.Sprintf("app-%d", i)
		w.instances = append(w.instances, Instance{Name: name, ID: "id-" + name})
		w.stats[name] = Stats{Requests: reqs, Capacity: 20, Utilization: float64(reqs) * 5}
	}
	log := events.New(func() time.Time { return w.clock })
	return New(w, w, w, log, cfg, func() time.Time { return w.clock }), w, log
}

// lines returns the log messages without the "[HH:MM:SS] " prefix.
func lines(l *events.Log) []string {
	var out []string
	for _, s := range l.Last(500) {
		out = append(out, s[11:])
	}
	return out
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

func TestScaleOut(t *testing.T) { // test 15
	s, w, log := setup(2, 17) // 85%
	s.Tick()
	eq(t, w.calls, []string{"Create app-3", "WaitHealthy id-app-3", "Apply app-1,app-2,app-3"})
	eq(t, lines(log), []string{
		"HIGH LOAD DETECTED. Average utilization: 85%.",
		"Creating new instance app-3...",
		"Instance app-3 healthy.",
		"Nginx reloaded.",
		"Scaled out. Active instances: 3.",
	})
}

func TestHealthFailureRemovesAndSkipsApply(t *testing.T) { // test 16
	s, w, log := setup(2, 17)
	w.healthErr = errors.New("unhealthy")
	s.Tick()
	eq(t, w.calls, []string{"Create app-3", "WaitHealthy id-app-3", "Remove id-app-3"})
	if got := lines(log); got[len(got)-1] != "Instance app-3 failed health check; removed." {
		t.Fatal(got)
	}
}

func TestReloadFailureRemovesAndRestoresOldList(t *testing.T) { // test 17
	s, w, log := setup(2, 17)
	w.applyErrs = []error{errors.New("nginx -t failed")}
	s.Tick()
	eq(t, w.calls, []string{"Create app-3", "WaitHealthy id-app-3", "Apply app-1,app-2,app-3", "Remove id-app-3", "Apply app-1,app-2"})
	if got := lines(log); got[len(got)-1] != "Nginx reload failed; removed app-3." {
		t.Fatal(got)
	}
}

func TestScaleInAppliesBeforeRemove(t *testing.T) { // test 18
	s, w, log := setup(3, 0)
	w.stats["app-1"] = Stats{Requests: 11, Utilization: 55}
	w.stats["app-2"] = Stats{Requests: 11, Utilization: 55}
	w.stats["app-3"] = Stats{Requests: 10, Utilization: 50} // total 32
	s.Tick()                                                // starts the low-load timer
	w.clock = w.clock.Add(10 * time.Second)
	s.Tick()
	eq(t, w.calls, []string{"Apply app-1,app-2", "Remove id-app-3"})
	eq(t, lines(log), []string{
		"EXCESS CAPACITY DETECTED. Total requests (60s): 32; 2 instances stay under 80%.",
		"Terminating app-3.",
		"Nginx reloaded.",
		"Scaled in. Active instances: 2.",
	})
}

func TestTickDuringActionOnlyRefreshesMetrics(t *testing.T) { // test 19
	s, w, _ := setup(2, 17)
	w.createGo, w.createIn = make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	go func() { s.Tick(); close(done) }()
	<-w.createIn // Create is blocked
	w.mu.Lock()
	w.stats["app-1"] = Stats{Requests: 3, Utilization: 15}
	w.mu.Unlock()
	s.Tick()
	if got := s.Instances()[0].Requests; got != 3 {
		t.Fatalf("metrics not refreshed: %d", got)
	}
	if got := s.Status().ScalingStatus; got != "scaling_out" {
		t.Fatalf("status %q", got)
	}
	close(w.createGo)
	<-done
	creates := 0
	for _, c := range w.calls {
		if strings.HasPrefix(c, "Create") {
			creates++
		}
	}
	if creates != 1 {
		t.Fatalf("%d creates", creates)
	}
}

func TestAtMaxLoggedOnce(t *testing.T) { // test 20
	s, _, log := setup(5, 18)
	s.Tick()
	s.Tick()
	n := 0
	for _, l := range lines(log) {
		if l == "Maximum instance limit reached; cannot scale out." {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("logged %d times", n)
	}
	if s.Status().ScalingStatus != "at_max" {
		t.Fatal(s.Status().ScalingStatus)
	}
}

func TestUnreachableInstancePublished(t *testing.T) { // test 21
	s, w, _ := setup(2, 5)
	w.down["app-2"] = true
	s.Tick()
	in := s.Instances()
	if len(in) != 2 || in[0].Status != "running" || in[1].Status != "unreachable" || in[1].ContainerID != "id-app-2" {
		t.Fatalf("%+v", in)
	}
}

func TestScaleOutPublishesNewPoolWithoutAnotherTick(t *testing.T) {
	s, _, _ := setup(2, 17)
	s.Tick()
	in := s.Instances()
	if len(in) != 3 || in[2].Name != "app-3" {
		t.Fatalf("instances after one tick: %+v", in)
	}
	if got := s.Status().ActiveInstances; got != 3 {
		t.Fatalf("active = %d", got)
	}
}

func TestListErrorLoggedOncePerStreak(t *testing.T) {
	s, w, log := setup(2, 5)
	count := func(msg string) int {
		n := 0
		for _, l := range lines(log) {
			if strings.HasPrefix(l, msg) {
				n++
			}
		}
		return n
	}
	w.listErr = errors.New("docker down")
	s.Tick()
	s.Tick()
	s.Tick()
	if n := count("Could not list instances: docker down"); n != 1 {
		t.Fatalf("logged %d times in one streak", n)
	}
	w.listErr = nil
	s.Tick()
	s.Tick()
	if n := count("Docker reachable again."); n != 1 {
		t.Fatalf("recovery logged %d times", n)
	}
	w.listErr = errors.New("docker down")
	s.Tick()
	if n := count("Could not list instances"); n != 2 {
		t.Fatalf("second streak: %d lines", n)
	}
}

func TestDeadContainerIsNotCapacity(t *testing.T) {
	s, w, _ := setup(3, 5)
	w.down["app-2"] = true
	s.Tick()
	st := s.Status()
	if st.ActiveInstances != 2 || st.TotalCapacity != 40 || len(s.Instances()) != 3 {
		t.Fatalf("%+v, %d cards", st, len(s.Instances()))
	}
}

func TestScaleInRemovesDeadContainerFirst(t *testing.T) {
	s, w, log := setup(4, 0)
	w.down["app-2"] = true
	s.Tick() // starts the low-load timer
	w.clock = w.clock.Add(10 * time.Second)
	s.Tick()
	eq(t, w.calls, []string{"Apply app-1,app-3,app-4", "Remove id-app-2"})
	// The log counts serving instances, like the tile: removing a dead one leaves 3 serving.
	if l := lines(log); l[len(l)-1] != "Scaled in. Active instances: 3." {
		t.Fatalf("last line %q", l[len(l)-1])
	}
}

// Max counts serving instances: at max with one dead container, a scale-out starts a 6th container.
func TestScaleOutAtMaxWithDeadContainer(t *testing.T) {
	s, w, log := setup(5, 18)
	w.down["app-5"] = true
	s.Tick()
	if len(w.calls) == 0 || w.calls[0] != "Create app-6" {
		t.Fatalf("calls %q", w.calls)
	}
	if l := lines(log); l[len(l)-1] != "Scaled out. Active instances: 5." {
		t.Fatalf("last line %q", l[len(l)-1])
	}
}

func TestCooldownIsFractionalSeconds(t *testing.T) {
	s, _, _ := setup(2, 5)
	s.cfg.Cooldown = 500 * time.Millisecond
	if got := s.Status().ScalingCooldown; got != 0.5 {
		t.Fatal(got)
	}
}
