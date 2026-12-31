package scaling

import (
	"testing"
	"time"
)

var (
	now = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cfg = Config{Min: 2, Max: 5, Capacity: 20, OutPct: 80, InPct: 20, Cooldown: 10 * time.Second}
)

func ago(s int) time.Time { return now.Add(-time.Duration(s) * time.Second) }

func expect(t *testing.T, d Decision, action Action, status, reason string) {
	t.Helper()
	if d.Action != action || d.Status != status || d.Reason != reason {
		t.Fatalf("got %+v, want action=%v status=%q reason=%q", d, action, status, reason)
	}
}

func TestScaleOutAboveThreshold(t *testing.T) { // test 6
	d, _ := Decide(cfg, State{LastScaleAt: ago(11)}, Metrics{Count: 2, Avg: 85, Total: 34}, now)
	expect(t, d, Out, "scaling_out", "high_load")
}

func TestNoActionInsideCooldown(t *testing.T) { // test 7
	d, _ := Decide(cfg, State{LastScaleAt: ago(5)}, Metrics{Count: 2, Avg: 85, Total: 34}, now)
	expect(t, d, None, "scaling_out", "")
}

func TestAtMax(t *testing.T) { // test 8
	d, _ := Decide(cfg, State{LastScaleAt: ago(60)}, Metrics{Count: 5, Avg: 90, Total: 90}, now)
	expect(t, d, None, "at_max", "")
}

func TestHeadroomScaleIn(t *testing.T) { // test 9
	st := State{LastScaleAt: ago(20), LowSince: ago(10)}
	d, _ := Decide(cfg, st, Metrics{Count: 3, Avg: 53.33, Total: 32}, now)
	expect(t, d, In, "scaling_in", "excess_capacity")
	d, _ = Decide(cfg, st, Metrics{Count: 3, Avg: 55, Total: 33}, now)
	expect(t, d, None, "steady", "")
}

func TestNoScaleInBelowMin(t *testing.T) { // test 10
	d, st := Decide(cfg, State{LastScaleAt: ago(60)}, Metrics{Count: 2, Avg: 0}, now)
	expect(t, d, None, "steady", "")
	if !st.LowSince.IsZero() {
		t.Fatal("LowSince set")
	}
}

func TestLowStateHoldsFullCooldown(t *testing.T) { // test 11
	m := Metrics{Count: 3, Avg: 5, Total: 3}
	st := State{LastScaleAt: ago(100)}
	d, st := Decide(cfg, st, m, now)
	expect(t, d, None, "low_load", "")
	d, st = Decide(cfg, st, m, now.Add(9*time.Second))
	expect(t, d, None, "low_load", "")
	d, _ = Decide(cfg, st, m, now.Add(10*time.Second))
	expect(t, d, In, "scaling_in", "low_load")

	d, _ = Decide(cfg, State{LastScaleAt: ago(4), LowSince: ago(10)}, m, now)
	if d.Action != None {
		t.Fatalf("scaled in %d s after the last scale", 4)
	}
}

func TestStatusHold(t *testing.T) { // test 12
	m := Metrics{Count: 2, Avg: 0}
	st := State{LastScaleAt: ago(3), LastAction: In}
	d, _ := Decide(cfg, st, m, now)
	expect(t, d, None, "scaling_in", "")
	st.LastScaleAt = ago(6)
	d, _ = Decide(cfg, st, m, now)
	expect(t, d, None, "steady", "")
}

func TestStatusHoldAfterScaleOut(t *testing.T) {
	d, _ := Decide(cfg, State{LastScaleAt: ago(3), LastAction: Out}, Metrics{Count: 3, Avg: 50, Total: 30}, now)
	expect(t, d, None, "scaling_out", "")
}

func TestNames(t *testing.T) { // test 13
	names := []string{"app-1", "app-2", "app-4"}
	if got := NextName(names); got != "app-5" {
		t.Fatal(got)
	}
	if got := PickScaleIn(names, nil); got != "app-4" {
		t.Fatal(got)
	}
	if got := PickScaleIn([]string{"app-9", "app-10", "app-2"}, nil); got != "app-10" {
		t.Fatal(got)
	}
	if got := NextName([]string{"app-9", "app-10", "app-2"}); got != "app-11" {
		t.Fatal(got)
	}
}

func TestAggregate(t *testing.T) { // test 14: unreachable instances are not capacity
	m := Aggregate([]InstanceStats{{Requests: 10, Utilization: 50}, {Requests: 20, Utilization: 100}, {Unreachable: true}})
	if m != (Metrics{Count: 2, Avg: 75, Total: 30}) {
		t.Fatalf("%+v", m)
	}
	if m := Aggregate([]InstanceStats{{Unreachable: true}}); m != (Metrics{}) {
		t.Fatalf("%+v", m)
	}
}

func TestDeadInstanceDoesNotBlockScaleInDecision(t *testing.T) { // (a) 3 instances, app-2 dead
	m := Aggregate([]InstanceStats{{Requests: 16, Utilization: 80}, {Unreachable: true}, {Requests: 16, Utilization: 80}})
	if m.Count != 2 || m.Total != 32 {
		t.Fatalf("%+v", m)
	}
	c := cfg
	c.Min = 1
	d, _ := Decide(c, State{LastScaleAt: ago(60), LowSince: ago(20)}, m, now) // 16 < 32: one fewer would not fit
	if d.Action != None {
		t.Fatalf("scaled in: %+v", d)
	}
}

func TestAllUnreachableIsSteady(t *testing.T) { // (b)
	m := Aggregate([]InstanceStats{{Unreachable: true}, {Unreachable: true}, {Unreachable: true}})
	d, st := Decide(cfg, State{LastScaleAt: ago(60), LowSince: ago(20)}, m, now)
	if m.Count != 0 {
		t.Fatalf("%+v", m)
	}
	expect(t, d, None, "steady", "")
	if !st.LowSince.IsZero() {
		t.Fatal("LowSince set")
	}
}

func TestPickScaleInPrefersUnreachable(t *testing.T) { // (c)
	all := []string{"app-1", "app-2", "app-3"}
	if got := PickScaleIn(all, []string{"app-2"}); got != "app-2" {
		t.Fatal(got)
	}
	if got := PickScaleIn(all, []string{"app-1", "app-2"}); got != "app-2" {
		t.Fatal(got)
	}
}
