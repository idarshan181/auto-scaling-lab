package main

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"autoscalelab/internal/dockerpool"
	"autoscalelab/internal/scaling"
)

type config struct {
	Scaling scaling.Config
	Pool    dockerpool.Config
	Poll    time.Duration
}

// loadConfig reads the env with the brief's defaults and names the variable that is wrong.
func loadConfig(getenv func(string) string) (config, error) {
	var err error
	num := func(key string, def, lo, hi float64) float64 {
		s := getenv(key)
		if s == "" || err != nil {
			return def
		}
		v, perr := strconv.ParseFloat(s, 64)
		if perr != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < lo || v > hi {
			err = fmt.Errorf("%s=%q: must be a number from %v to %v", key, s, lo, hi)
			return def
		}
		return v
	}
	// whole numbers: Atoi rejects 2.5 and 1e1, which a float parse would let through
	integer := func(key string, def, lo, hi int) int {
		s := getenv(key)
		if s == "" || err != nil {
			return def
		}
		v, perr := strconv.Atoi(s)
		if perr != nil || v < lo || v > hi {
			err = fmt.Errorf("%s=%q: must be an integer from %d to %d", key, s, lo, hi)
			return def
		}
		return v
	}
	str := func(key, def string) string {
		if s := getenv(key); s != "" {
			return s
		}
		return def
	}
	var c config
	c.Scaling = scaling.Config{
		Min:      integer("MIN_INSTANCES", 2, scaling.MinLimit, scaling.MaxLimit),
		Max:      integer("MAX_INSTANCES", 5, scaling.MinLimit, scaling.MaxLimit),
		Capacity: integer("CAPACITY_PER_MINUTE", 20, 1, 100000),
		OutPct:   num("SCALE_OUT_THRESHOLD", 80, 1, 100),
		InPct:    num("SCALE_IN_THRESHOLD", 20, 0, 100),
		Cooldown: time.Duration(num("SCALING_COOLDOWN", 10, 0.001, 3600) * float64(time.Second)),
	}
	c.Poll = time.Duration(num("POLL_INTERVAL", 2, 0.001, 3600) * float64(time.Second))
	c.Pool = dockerpool.Config{
		Image:        str("APP_IMAGE", "autoscale-app:latest"),
		Network:      str("DOCKER_NETWORK", "autoscale-net"),
		Role:         "app",
		Capacity:     c.Scaling.Capacity,
		Nginx:        str("NGINX_CONTAINER", "autoscale-nginx"),
		UpstreamPath: str("UPSTREAM_PATH", "/shared/upstream.conf"),
	}
	if err == nil && c.Scaling.Min > c.Scaling.Max {
		err = fmt.Errorf("MIN_INSTANCES (%d) must not be greater than MAX_INSTANCES (%d)", c.Scaling.Min, c.Scaling.Max)
	}
	if err == nil && c.Scaling.InPct >= c.Scaling.OutPct {
		err = fmt.Errorf("SCALE_IN_THRESHOLD (%v) must be below SCALE_OUT_THRESHOLD (%v)", c.Scaling.InPct, c.Scaling.OutPct)
	}
	return c, err
}
