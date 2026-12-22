package orchestrator

import (
	"testing"
	"time"
)

func TestSlowSwapHysteresis(t *testing.T) {
	cases := []struct {
		name                 string
		streak, active, cand int
		since                time.Duration
		want                 bool
	}{
		{"full streak, candidate twice as fast", 3, 1200, 400, time.Hour, true},
		{"streak too short", 2, 1200, 400, time.Hour, false},
		{"active not slow", 5, 700, 200, time.Hour, false},
		{"candidate not clearly faster", 5, 1200, 700, time.Hour, false},
		{"candidate unmeasured", 5, 1200, 0, time.Hour, false},
		{"cooldown not elapsed", 5, 1200, 400, time.Minute, false},
	}
	for _, c := range cases {
		if got := slowSwapDecision(c.streak, c.active, c.cand, c.since); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
