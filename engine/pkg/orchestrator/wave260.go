package orchestrator

import "time"

// Wave 2.6.0: real-speed server selection with automatic switching.
// The health monitor measures the active server's real delay through
// the tunnel; a server that stays slow across consecutive checks is
// replaced only when a measured candidate is clearly faster, with a
// cooldown so the tunnel never flaps between servers (hysteresis).
const (
	slowDelayThresholdMS = 800
	slowStreakBeforeSwap = 3
	slowSwapCooldown     = 10 * time.Minute
)

// slowSwapDecision is the pure hysteresis rule. activeDelayMS and
// bestCandidateDelayMS are real measured delays (0 = unmeasured).
// A swap needs: a full slow streak, the active server still slow,
// a candidate measured at most half the active delay, and the
// cooldown since the last swap elapsed.
func slowSwapDecision(streak, activeDelayMS, bestCandidateDelayMS int, sinceLastSwap time.Duration) bool {
	if streak < slowStreakBeforeSwap {
		return false
	}
	if activeDelayMS <= slowDelayThresholdMS {
		return false
	}
	if bestCandidateDelayMS <= 0 || bestCandidateDelayMS*2 > activeDelayMS {
		return false
	}
	return sinceLastSwap >= slowSwapCooldown
}

// bestMeasuredCandidateDelay returns the fastest real delay measured
// for any server other than the active one (0 when none measured).
func (o *Orchestrator) bestMeasuredCandidateDelay(activeKey string) int {
	o.mu.RLock()
	defer o.mu.RUnlock()
	best := 0
	for key, ms := range o.lastDelays {
		if key == activeKey || ms <= 0 {
			continue
		}
		if best == 0 || ms < best {
			best = ms
		}
	}
	return best
}
