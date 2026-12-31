// Package scaling is the scaling rule as a pure function: no I/O, no clock, no goroutines.
package scaling

import (
	"strconv"
	"strings"
	"time"
)

// Action is what the caller must do after a tick.
type Action int

const (
	None Action = iota // nothing to do
	Out                // add an instance
	In                 // remove an instance
)

// Instance limits, shared by the env config and POST /api/config.
const (
	MinLimit = 1
	MaxLimit = 20
)

// Status values of Decision.Status (also the API's scaling_status).
const (
	Steady     = "steady"
	ScalingOut = "scaling_out"
	ScalingIn  = "scaling_in"
	AtMax      = "at_max"
	LowLoad    = "low_load"
)

// Reason values of Decision.Reason.
const (
	ReasonHighLoad       = "high_load"
	ReasonLowLoad        = "low_load"
	ReasonExcessCapacity = "excess_capacity"
)

// holdFor keeps the scaling_out / scaling_in pill visible after an action.
const holdFor = 5 * time.Second

// Config is the rule's tuning: instance limits, per-instance capacity, thresholds in percent.
type Config struct {
	Min, Max, Capacity int
	OutPct, InPct      float64
	Cooldown           time.Duration
}

// Metrics is one tick's view of the pool.
//
// Count, Avg and Total cover reachable instances only: a dead container is not capacity.
type Metrics struct {
	Count int
	Avg   float64
	Total int
}

// State is the memory the rule needs between ticks.
// LastScaleAt is set by the caller after an action finishes (it can take a minute).
type State struct {
	LastScaleAt, LowSince time.Time
	LastAction            Action
}

// Decision is the rule's answer. Reason is high_load, excess_capacity or low_load when Action is not None.
type Decision struct {
	Action Action
	Status string
	Reason string
}

// InstanceStats is one instance's poll result; Unreachable ones are left out of Avg and Total.
type InstanceStats struct {
	Requests    int
	Utilization float64
	Unreachable bool
}

// Aggregate folds the per-instance stats into Metrics.
func Aggregate(stats []InstanceStats) Metrics {
	var m Metrics
	var sum float64
	for _, s := range stats {
		if s.Unreachable {
			continue
		}
		m.Count++
		sum += s.Utilization
		m.Total += s.Requests
	}
	if m.Count > 0 {
		m.Avg = sum / float64(m.Count)
	}
	return m
}

// Decide applies the scaling rule to one tick and returns the Decision plus the updated State.
// The caller owns State: it stores the returned copy, and sets LastScaleAt and LastAction itself
// once an action has finished. The only field Decide changes is LowSince.
//
// Scale-out (avg above OutPct) resets LowSince: a spike means the pool is no longer idle, so a
// later low period must hold a full cooldown again. Scale-in needs two gates, see below.
// Reason is high_load for scale-out; for scale-in it is low_load when avg is under InPct,
// else excess_capacity (one fewer instance would still fit under OutPct).
func Decide(cfg Config, st State, m Metrics, now time.Time) (Decision, State) {
	// cooledDown: no action within Cooldown of the last one, so a slow create cannot repeat.
	cooledDown := now.Sub(st.LastScaleAt) >= cfg.Cooldown

	if m.Avg > cfg.OutPct {
		st.LowSince = time.Time{}
		switch {
		case m.Count >= cfg.Max:
			return Decision{Status: AtMax}, st
		case cooledDown:
			return Decision{Action: Out, Status: ScalingOut, Reason: ReasonHighLoad}, st
		}
		return Decision{Status: ScalingOut}, st // a scale-out is pending
	}

	// One fewer instance must still fit under the scale-out threshold.
	fitsOneLess := float64(m.Total) <= float64(m.Count-1)*float64(cfg.Capacity)*cfg.OutPct/100
	if m.Count > cfg.Min && (m.Avg < cfg.InPct || fitsOneLess) {
		if st.LowSince.IsZero() {
			st.LowSince = now
		}
		// lowHeld: the low state has lasted a full Cooldown, so a blip does not scale in.
		lowHeld := now.Sub(st.LowSince) >= cfg.Cooldown
		if lowHeld && cooledDown {
			st.LowSince = time.Time{}
			reason := ReasonExcessCapacity
			if m.Avg < cfg.InPct {
				reason = ReasonLowLoad
			}
			return Decision{Action: In, Status: ScalingIn, Reason: reason}, st
		}
		return held(Decision{Status: LowLoad}, st, now), st
	}

	st.LowSince = time.Time{}
	return held(Decision{Status: Steady}, st, now), st
}

// held swaps steady / low_load for the pill of a just-finished action.
func held(d Decision, st State, now time.Time) Decision {
	if st.LastAction != None && now.Sub(st.LastScaleAt) < holdFor {
		d.Status = ScalingOut
		if st.LastAction == In {
			d.Status = ScalingIn
		}
	}
	return d
}

// suffix returns N of "app-N", or -1.
func suffix(name string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(name, "app-"))
	if err != nil {
		return -1
	}
	return n
}

func highest(names []string) int {
	h := 0
	for _, n := range names {
		h = max(h, suffix(n))
	}
	return h
}

// NextName is app-N with N one above the highest suffix, never reusing a number in the list.
func NextName(names []string) string { return "app-" + strconv.Itoa(highest(names)+1) }

// PickScaleIn returns the instance to remove: an unreachable one first (highest suffix among
// them), else the highest suffix overall.
func PickScaleIn(names, unreachable []string) string {
	if len(unreachable) > 0 {
		names = unreachable
	}
	return "app-" + strconv.Itoa(highest(names))
}
