package main

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadConfigDefaults(t *testing.T) {
	c, err := loadConfig(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Scaling.Min != 2 || c.Scaling.Max != 5 || c.Scaling.Capacity != 20 || c.Scaling.OutPct != 80 || c.Scaling.InPct != 20 ||
		c.Scaling.Cooldown != 10*time.Second || c.Poll != 2*time.Second || c.Pool.Network != "autoscale-net" || c.Pool.Role != "app" {
		t.Fatalf("%+v", c)
	}
}

func TestLoadConfigRejectsBadValues(t *testing.T) {
	for k, v := range map[string]string{
		"MIN_INSTANCES": "0", "MAX_INSTANCES": "many", "CAPACITY_PER_MINUTE": "-1", "SCALE_OUT_THRESHOLD": "150",
		"SCALE_IN_THRESHOLD": "x", "SCALING_COOLDOWN": "0", "POLL_INTERVAL": "-2",
	} {
		_, err := loadConfig(env(map[string]string{k: v}))
		if err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%s: err = %v", k, v, err)
		}
	}
	for k, v := range map[string]string{
		"MIN_INSTANCES": "2.5", "MAX_INSTANCES": "3.0", "CAPACITY_PER_MINUTE": "1e1",
		"SCALE_OUT_THRESHOLD": "NaN", "SCALE_IN_THRESHOLD": "Inf", "SCALING_COOLDOWN": "+Inf", "POLL_INTERVAL": "nan",
	} {
		_, err := loadConfig(env(map[string]string{k: v}))
		if err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%s: err = %v", k, v, err)
		}
	}
	if _, err := loadConfig(env(map[string]string{"MIN_INSTANCES": "6"})); err == nil {
		t.Error("min > max accepted")
	}
}

func TestLoadConfigRejectsInvertedThresholds(t *testing.T) {
	for _, m := range []map[string]string{
		{"SCALE_IN_THRESHOLD": "80"},
		{"SCALE_IN_THRESHOLD": "90", "SCALE_OUT_THRESHOLD": "50"},
	} {
		_, err := loadConfig(env(m))
		if err == nil || !strings.Contains(err.Error(), "SCALE_IN_THRESHOLD") || !strings.Contains(err.Error(), "SCALE_OUT_THRESHOLD") {
			t.Errorf("%v: err = %v", m, err)
		}
	}
}
