// Package events is the in-memory event log plus a fan-out for live SSE updates.
package events

import (
	"fmt"
	"io"
	"sync"
	"time"
)

const (
	keep      = 500
	chanDepth = 64
)

// Type is "message" for a log line (Data is the line), or "status" / "instances" (Data is JSON).
type Event struct{ Type, Data string }

type Log struct {
	Out   io.Writer // optional: every line is also written here (docker logs)
	now   func() time.Time
	mu    sync.Mutex
	lines []string
	subs  map[chan Event]struct{}
}

func New(now func() time.Time) *Log {
	return &Log{now: now, subs: map[chan Event]struct{}{}}
}

// Add stores "[HH:MM:SS] msg" and sends it to subscribers.
func (l *Log) Add(msg string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	line := "[" + l.now().Format("15:04:05") + "] " + msg
	l.lines = append(l.lines, line)
	if len(l.lines) > keep {
		l.lines = l.lines[len(l.lines)-keep:]
	}
	if l.Out != nil {
		fmt.Fprintln(l.Out, line)
	}
	l.send(Event{"message", line})
}

// Publish sends a non-logged event (status, instances) to subscribers.
func (l *Log) Publish(typ, data string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.send(Event{typ, data})
}

// send never blocks: a full channel drops the event for that subscriber. Caller holds mu.
func (l *Log) send(e Event) {
	for ch := range l.subs {
		select {
		case ch <- e:
		default:
		}
	}
}

func (l *Log) Last(n int) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last(n)
}

func (l *Log) last(n int) []string {
	return append([]string(nil), l.lines[max(0, len(l.lines)-n):]...)
}

// Subscribe returns the last n lines and a live channel, taken together so no line is missed or doubled.
func (l *Log) Subscribe(n int) (backlog []string, live <-chan Event, cancel func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ch := make(chan Event, chanDepth)
	l.subs[ch] = struct{}{}
	return l.last(n), ch, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.subs, ch)
	}
}
