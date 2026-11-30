package probe

import "time"

// Liveness budgets shared by the CI subscription tester, the in-app re-test
// that runs whenever the feed or subscriptions update, and the connected
// health monitor. They are package variables (not constants) so platforms and
// tests can tune them without a rebuild of every caller.
var (
	// ServerTestBudget is the hard wall-clock budget for testing one server
	// end to end: tunnel connect, generate_204 checks, exit-IP lookup and the
	// small throughput download. A server that has not passed inside this
	// window is treated as dead and dropped.
	ServerTestBudget = 10 * time.Second

	// FeedRetestConcurrency bounds parallel re-tests of new feed nodes in the
	// app so a refresh finishes in roughly one ServerTestBudget.
	FeedRetestConcurrency = 32

	// ActiveHealthInterval is how often the connected server is checked.
	ActiveHealthInterval = 10 * time.Second

	// ActiveHealthIntervalThrottled is used instead of ActiveHealthInterval
	// when the Android screen is off or battery saver is on.
	ActiveHealthIntervalThrottled = 60 * time.Second

	// ActiveHealthTimeout bounds a single health check of the active server.
	ActiveHealthTimeout = 5 * time.Second

	// HealthFailuresBeforeFailover is how many consecutive failed health
	// checks trigger automatic failover. Two avoids flapping on one lost probe.
	HealthFailuresBeforeFailover = 2
)

// HealthInterval returns the active-server check period for the current
// power state.
func HealthInterval(screenOn, batterySaver bool) time.Duration {
	if !screenOn || batterySaver {
		return ActiveHealthIntervalThrottled
	}
	return ActiveHealthInterval
}
