package window

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func TestAllowRefusesPastCapacity(t *testing.T) { // test 1
	w := New(20)
	for i := 1; i <= 20; i++ {
		if !w.Allow(t0.Add(time.Duration(i) * time.Second)) {
			t.Fatalf("request %d refused", i)
		}
	}
	if w.Allow(t0.Add(30 * time.Second)) {
		t.Fatal("21st request allowed")
	}
}

func TestOldRequestsDropOut(t *testing.T) { // test 2
	w := New(20)
	for range 20 {
		w.Allow(t0)
	}
	later := t0.Add(61 * time.Second)
	if c, _ := w.Snapshot(later); c != 0 {
		t.Fatalf("count = %d, want 0", c)
	}
	if !w.Allow(later) {
		t.Fatal("Allow refused after window emptied")
	}
}

func TestExactly60sOldHasDroppedOut(t *testing.T) {
	w := New(20)
	w.Allow(t0)
	if c, _ := w.Snapshot(t0.Add(60*time.Second - time.Nanosecond)); c != 1 {
		t.Fatalf("just under 60 s: count = %d, want 1", c)
	}
	if c, _ := w.Snapshot(t0.Add(60 * time.Second)); c != 0 {
		t.Fatalf("exactly 60 s: count = %d, want 0", c)
	}
}

func TestSnapshotAgrees(t *testing.T) {
	w := New(20)
	for range 7 {
		w.Allow(t0)
	}
	if c, u := w.Snapshot(t0); c != 7 || u != 35 {
		t.Fatalf("got %d, %v", c, u)
	}
}

func TestUtilization(t *testing.T) { // test 3
	w := New(20)
	for range 7 {
		w.Allow(t0)
	}
	if _, u := w.Snapshot(t0); u != 35 {
		t.Fatalf("got %v, want 35", u)
	}
	w = New(30)
	w.Allow(t0)
	if _, u := w.Snapshot(t0); u != 3.33 {
		t.Fatalf("got %v, want 3.33", u)
	}
}
