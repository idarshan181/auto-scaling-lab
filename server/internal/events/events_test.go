package events

import (
	"fmt"
	"testing"
	"time"
)

var clock = func() time.Time { return time.Date(2026, 1, 1, 14, 2, 7, 0, time.Local) }

func TestKeepsLast500AndReplaysLast200(t *testing.T) { // test 25
	l := New(clock)
	for i := range 600 {
		l.Add(fmt.Sprint("m", i))
	}
	if got := len(l.Last(1000)); got != 500 {
		t.Fatalf("kept %d lines", got)
	}
	backlog, _, cancel := l.Subscribe(200)
	defer cancel()
	if len(backlog) != 200 || backlog[0] != "[14:02:07] m400" || backlog[199] != "[14:02:07] m599" {
		t.Fatalf("backlog %d: first %q last %q", len(backlog), backlog[0], backlog[len(backlog)-1])
	}
}

func TestSubscriberGetsLiveEventsAndSlowOneDropsNotBlocks(t *testing.T) {
	l := New(clock)
	_, ch, cancel := l.Subscribe(0)
	l.Add("hello")
	l.Publish("status", `{"a":1}`)
	if e := <-ch; e != (Event{"message", "[14:02:07] hello"}) {
		t.Fatalf("%+v", e)
	}
	if e := <-ch; e != (Event{"status", `{"a":1}`}) {
		t.Fatalf("%+v", e)
	}
	for range 1000 { // nobody reads: must not block
		l.Add("x")
	}
	cancel()
	l.Add("after cancel")
}
