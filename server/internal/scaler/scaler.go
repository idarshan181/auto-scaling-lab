// Package scaler runs one tick of the monitor loop: poll, publish, decide, act.
package scaler

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"autoscalelab/internal/events"
	"autoscalelab/internal/scaling"
)

// healthTimeout is how long a new container gets to pass its health check.
const healthTimeout = 60 * time.Second

// Instance is one app container as the Runtime reports it.
type Instance struct{ Name, ID string }

// Stats is one app's /stats reading, as the StatsFetcher returns it.
type Stats struct {
	Requests    int
	Capacity    int
	Utilization float64
}

// Runtime is the seam to the container engine; the fake in tests keeps the pool in memory.
type Runtime interface {
	List() ([]Instance, error)
	Create(name string) (id string, err error)
	WaitHealthy(id string, timeout time.Duration) error
	Remove(id string) error
}

// Balancer is the seam to the load balancer: Apply makes exactly these names its upstream pool.
type Balancer interface{ Apply(names []string) error }

// StatsFetcher is the seam to an app's /stats endpoint, so tests need no network.
type StatsFetcher interface {
	Fetch(name string) (Stats, error)
}

// Status and InstanceInfo are the API's JSON shapes.
type Status struct {
	ActiveInstances     int     `json:"active_instances"`
	MinInstances        int     `json:"min_instances"`
	MaxInstances        int     `json:"max_instances"`
	CapacityPerInstance int     `json:"capacity_per_instance"`
	TotalCapacity       int     `json:"total_capacity"`
	IncomingRPM         int     `json:"incoming_rpm"`
	ScalingStatus       string  `json:"scaling_status"`
	AverageUtilization  float64 `json:"average_utilization"`
	ScaleOutThreshold   float64 `json:"scale_out_threshold"`
	ScaleInThreshold    float64 `json:"scale_in_threshold"`
	ScalingCooldown     float64 `json:"scaling_cooldown"`
}

type InstanceInfo struct {
	Name        string  `json:"instance_name"`
	ContainerID string  `json:"container_id"`
	Requests    int     `json:"requests_last_60s"`
	Capacity    int     `json:"capacity"`
	Utilization float64 `json:"utilization_percent"`
	Status      string  `json:"status"`
}

// Scaler owns the pool state and runs one decide-and-act tick at a time; the API reads its last snapshot.
type Scaler struct {
	rt    Runtime
	bal   Balancer
	fetch StatsFetcher
	log   *events.Log
	now   func() time.Time

	action sync.Mutex // held for the whole of a scale-out or scale-in

	mu          sync.Mutex // guards everything below
	cfg         scaling.Config
	st          scaling.State
	metrics     scaling.Metrics
	status      string
	busy        string // scaling_out / scaling_in while an action runs
	atMaxSeen   bool
	listFailing bool // the last List failed
	instances   []InstanceInfo
}

func New(rt Runtime, bal Balancer, fetch StatsFetcher, log *events.Log, cfg scaling.Config, now func() time.Time) *Scaler {
	return &Scaler{rt: rt, bal: bal, fetch: fetch, log: log, cfg: cfg, now: now, status: scaling.Steady, instances: []InstanceInfo{}}
}

// Start writes the pool for the instances that already exist. nginx may not be up yet and
// reads the file when it starts, so a reload error is ignored.
func (s *Scaler) Start() error {
	in, err := s.rt.List()
	if err != nil {
		return err
	}
	_ = s.bal.Apply(names(in))
	s.log.Add("Autoscaler started.")
	return nil
}

func (s *Scaler) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

func (s *Scaler) statusLocked() Status {
	status := s.status
	if s.busy != "" {
		status = s.busy
	}
	return Status{
		ActiveInstances:     s.metrics.Count,
		MinInstances:        s.cfg.Min,
		MaxInstances:        s.cfg.Max,
		CapacityPerInstance: s.cfg.Capacity,
		TotalCapacity:       s.metrics.Count * s.cfg.Capacity,
		IncomingRPM:         s.metrics.Total,
		ScalingStatus:       status,
		AverageUtilization:  math.Round(s.metrics.Avg*100) / 100,
		ScaleOutThreshold:   s.cfg.OutPct,
		ScaleInThreshold:    s.cfg.InPct,
		ScalingCooldown:     s.cfg.Cooldown.Seconds(),
	}
}

func (s *Scaler) Instances() []InstanceInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.instances)
}

// UpdateLimits merges the given limits (nil keeps the current value), checks min <= max and
// stores them under one lock hold. On error nothing changes and field names the culprit.
func (s *Scaler) UpdateLimits(min, max *int) (lo, hi int, field string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lo, hi = s.cfg.Min, s.cfg.Max
	if min != nil {
		lo = *min
	}
	if max != nil {
		hi = *max
	}
	if lo > hi {
		return lo, hi, "max_instances", errors.New("min_instances must not be greater than max_instances")
	}
	s.cfg.Min, s.cfg.Max = lo, hi
	return lo, hi, "", nil
}

// publish sends the stored status and instances to SSE subscribers.
func (s *Scaler) publish() {
	s.mu.Lock()
	st, in := s.statusLocked(), slices.Clone(s.instances)
	s.mu.Unlock()
	b, _ := json.Marshal(st)
	s.log.Publish("status", string(b))
	b, _ = json.Marshal(map[string]any{"instances": in})
	s.log.Publish("instances", string(b))
}

// observe lists the pool and polls every instance. A list failure is logged on the first
// failure of a streak only, and recovery is logged once.
func (s *Scaler) observe(capacity int) (list []Instance, infos []InstanceInfo, m scaling.Metrics, ok bool) {
	list, err := s.rt.List()
	s.mu.Lock()
	was := s.listFailing
	s.listFailing = err != nil
	s.mu.Unlock()
	if err != nil {
		if !was {
			s.log.Add("Could not list instances: " + err.Error())
		}
		return nil, nil, m, false
	}
	if was {
		s.log.Add("Docker reachable again.")
	}
	// app-9 < app-10: shorter first, then lexical.
	slices.SortFunc(list, func(a, b Instance) int {
		return cmp.Or(cmp.Compare(len(a.Name), len(b.Name)), cmp.Compare(a.Name, b.Name))
	})
	infos, stats := s.poll(list, capacity)
	return list, infos, scaling.Aggregate(stats), true
}

func (s *Scaler) Tick() {
	s.mu.Lock()
	cfg := s.cfg // one copy per tick; the rest of the tick never reads s.cfg
	s.mu.Unlock()

	// Lock first, then read: a decision never uses a snapshot taken before an action finished.
	if !s.action.TryLock() {
		// An action is running: refresh metrics, make no decision.
		if _, infos, m, ok := s.observe(cfg.Capacity); ok {
			s.mu.Lock()
			s.instances, s.metrics = infos, m
			s.mu.Unlock()
			s.publish()
		}
		return
	}
	defer s.action.Unlock()

	list, infos, m, ok := s.observe(cfg.Capacity)
	if !ok {
		return
	}
	now := s.now()
	s.mu.Lock()
	d, st := scaling.Decide(cfg, s.st, m, now)
	s.st, s.instances, s.metrics, s.status = st, infos, m, d.Status
	logAtMax := d.Status == scaling.AtMax && !s.atMaxSeen
	s.atMaxSeen = d.Status == scaling.AtMax
	if d.Action != scaling.None {
		s.busy = d.Status
	}
	s.mu.Unlock()
	s.publish()

	if logAtMax {
		s.log.Add("Maximum instance limit reached; cannot scale out.")
	}
	switch d.Action {
	case scaling.Out:
		s.log.Add(fmt.Sprintf("HIGH LOAD DETECTED. Average utilization: %s%%.", num(m.Avg)))
		s.scaleOut(list, m.Count)
	case scaling.In:
		if d.Reason == scaling.ReasonLowLoad {
			s.log.Add(fmt.Sprintf("LOW LOAD DETECTED. Average utilization: %s%%.", num(m.Avg)))
		} else {
			s.log.Add(fmt.Sprintf("EXCESS CAPACITY DETECTED. Total requests (60s): %d; %d instances stay under %s%%.", m.Total, m.Count-1, num(cfg.OutPct)))
		}
		s.scaleIn(list, unreachable(infos), m.Count)
	default:
		return
	}

	// Look at the new pool now, so the page does not wait one more tick for it.
	_, infos, m, ok = s.observe(cfg.Capacity)
	// Set after every attempt, success or not, so a broken image cannot cause a create loop.
	s.mu.Lock()
	if ok {
		s.instances, s.metrics = infos, m
	}
	s.st.LastScaleAt, s.st.LastAction = s.now(), d.Action
	s.busy = ""
	s.mu.Unlock()
	s.publish()
}

func (s *Scaler) poll(list []Instance, capacity int) ([]InstanceInfo, []scaling.InstanceStats) {
	infos := make([]InstanceInfo, len(list))
	stats := make([]scaling.InstanceStats, len(list))
	var wg sync.WaitGroup
	for i, in := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			info := InstanceInfo{Name: in.Name, ContainerID: shortID(in.ID), Capacity: capacity, Status: "running"}
			r, err := s.fetch.Fetch(in.Name)
			if err != nil {
				info.Status = "unreachable"
				stats[i] = scaling.InstanceStats{Unreachable: true}
			} else {
				info.Requests, info.Capacity, info.Utilization = r.Requests, r.Capacity, r.Utilization
				stats[i] = scaling.InstanceStats{Requests: r.Requests, Utilization: r.Utilization}
			}
			infos[i] = info
		}()
	}
	wg.Wait()
	return infos, stats
}

// scaleOut starts one more container. Max counts serving instances, so with a dead container
// at max this may start a container beyond Max in total; the dead one is removed first on scale-in.
// serving is the reachable count; the log reports serving instances, like the Active instances tile.
func (s *Scaler) scaleOut(list []Instance, serving int) {
	old := names(list)
	name := scaling.NextName(old)
	s.log.Add(fmt.Sprintf("Creating new instance %s...", name))
	id, err := s.rt.Create(name)
	if err != nil {
		s.log.Add(fmt.Sprintf("Could not create %s: %v.", name, err))
		return
	}
	if err := s.rt.WaitHealthy(id, healthTimeout); err != nil {
		_ = s.rt.Remove(id)
		s.log.Add(fmt.Sprintf("Instance %s failed health check; removed.", name))
		return
	}
	s.log.Add(fmt.Sprintf("Instance %s healthy.", name))
	if err := s.bal.Apply(append(slices.Clone(old), name)); err != nil {
		_ = s.rt.Remove(id)
		_ = s.bal.Apply(old)
		s.log.Add(fmt.Sprintf("Nginx reload failed; removed %s.", name))
		return
	}
	s.log.Add("Nginx reloaded.")
	s.log.Add(fmt.Sprintf("Scaled out. Active instances: %d.", serving+1))
}

func (s *Scaler) scaleIn(list []Instance, dead []string, serving int) {
	target := scaling.PickScaleIn(names(list), dead)
	if !slices.Contains(dead, target) {
		serving-- // removing a dead container leaves the serving count as it was
	}
	s.log.Add(fmt.Sprintf("Terminating %s.", target))
	var keep []string
	var id string
	for _, in := range list {
		if in.Name == target {
			id = in.ID
		} else {
			keep = append(keep, in.Name)
		}
	}
	// Take it out of the pool before stopping it, so no request reaches a dying instance.
	if err := s.bal.Apply(keep); err != nil {
		s.log.Add(fmt.Sprintf("Nginx reload failed; kept %s.", target))
		return
	}
	s.log.Add("Nginx reloaded.")
	if err := s.rt.Remove(id); err != nil {
		s.log.Add(fmt.Sprintf("Could not remove %s: %v.", target, err))
		return
	}
	s.log.Add(fmt.Sprintf("Scaled in. Active instances: %d.", serving))
}

func unreachable(infos []InstanceInfo) []string {
	var out []string
	for _, in := range infos {
		if in.Status == "unreachable" {
			out = append(out, in.Name)
		}
	}
	return out
}

func names(list []Instance) []string {
	out := make([]string, len(list))
	for i, in := range list {
		out[i] = in.Name
	}
	return out
}

// num prints a number rounded to 2 decimals without trailing zeros: 85 -> "85", 53.333 -> "53.33".
func num(f float64) string {
	return strconv.FormatFloat(math.Round(f*100)/100, 'f', -1, 64)
}

// shortID cuts a container id to Docker's short form, the first 12 hex chars.
func shortID(id string) string { return id[:min(12, len(id))] }
