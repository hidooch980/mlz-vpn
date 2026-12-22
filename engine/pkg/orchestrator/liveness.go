package orchestrator

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/resilience"
)

// DeadNodeTTL is how long a server that failed its re-test or a connected
// health check is skipped by auto-connect before it gets another chance.
var DeadNodeTTL = 30 * time.Minute

// liveness tracks which feed servers passed the quick re-test that runs when
// the feed updates, and runs the connected-server health monitor.
type liveness struct {
	mu        sync.Mutex
	dead      map[string]time.Time // endpoint -> when it failed
	verified  map[string]time.Time // endpoint -> when it last passed
	screenOn  bool
	powerSave bool

	monitorCancel context.CancelFunc
	monitorGen    int
	lastSlowSwap  time.Time // wave 2.6.0 hysteresis cooldown

	// Test seams; nil means the real implementation.
	check    func(ctx context.Context) error
	failover func(ctx context.Context, req ConnectRequest, failed model.Node)
}

func newLiveness() *liveness {
	return &liveness{dead: map[string]time.Time{}, verified: map[string]time.Time{}, screenOn: true}
}

func endpointKey(n model.Node) string {
	return strings.ToLower(n.Protocol) + "://" + net.JoinHostPort(strings.ToLower(n.Address), strconv.Itoa(n.Port))
}

func (l *liveness) markDead(n model.Node) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := endpointKey(n)
	l.dead[k] = time.Now()
	delete(l.verified, k)
}

func (l *liveness) isDead(n model.Node, now time.Time) bool {
	at, ok := l.dead[endpointKey(n)]
	return ok && now.Sub(at) < DeadNodeTTL
}

// filterDead drops servers that recently failed. If every server is marked
// dead it returns the input unchanged: trying a "dead" server beats refusing
// to connect at all.
func (l *liveness) filterDead(nodes []model.Node) []model.Node {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	out := make([]model.Node, 0, len(nodes))
	for _, n := range nodes {
		if !l.isDead(n, now) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return nodes
	}
	return out
}

// untested returns nodes that have neither passed recently nor are marked dead.
func (l *liveness) untested(nodes []model.Node) []model.Node {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	var out []model.Node
	for _, n := range nodes {
		k := endpointKey(n)
		if at, ok := l.verified[k]; ok && now.Sub(at) < DeadNodeTTL {
			continue
		}
		if l.isDead(n, now) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func (l *liveness) record(nodes []model.Node, alive map[string]bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for _, n := range nodes {
		k := endpointKey(n)
		if alive[k] {
			l.verified[k] = now
			delete(l.dead, k)
		} else {
			l.dead[k] = now
			delete(l.verified, k)
		}
	}
}

// SetPowerState is called by the Android service when the screen turns on
// or off or battery saver changes; the health monitor throttles accordingly.
func (o *Orchestrator) SetPowerState(screenOn, powerSave bool) {
	o.live.mu.Lock()
	o.live.screenOn = screenOn
	o.live.powerSave = powerSave
	o.live.mu.Unlock()
}

func (o *Orchestrator) healthInterval() time.Duration {
	o.mu.RLock()
	battery := o.batterySaver
	o.mu.RUnlock()
	o.live.mu.Lock()
	defer o.live.mu.Unlock()
	return probe.HealthInterval(o.live.screenOn, o.live.powerSave || battery)
}

// RetestNewNodes gives every server the app has not verified yet a quick,
// parallel end-to-end re-test (probe.ServerTestBudget per batch of
// probe.FeedRetestConcurrency servers) and marks the ones that fail as dead
// so auto-connect never picks them. It runs after each feed update.
//
// Desktop runners test through a temporary core (real HTTP 204 through the
// proxy). Without a core prober (Android) it falls back to a TCP reachability
// check, and only while disconnected, since a connected tunnel would test the
// tunnel's exit rather than the user's own network.
func (o *Orchestrator) RetestNewNodes(ctx context.Context, nodes []model.Node) (tested, dead int) {
	pending := o.live.untested(nodes)
	coreProber, hasCore := o.runner.(nodeDelayProber)
	if !hasCore {
		// Wave 2.5.0: the Android fallback below is a TCP reachability
		// check. UDP transports (Hysteria2/TUIC/...) have no TCP
		// listener to answer it, so probing them this way marked
		// every UDP node "dead" and auto-connect never tried them.
		// They stay untested (not dead) until the real connect loop
		// verifies them end to end through the tunnel.
		kept := pending[:0]
		for _, n := range pending {
			if !probe.IsUDPProtocol(n) {
				kept = append(kept, n)
			}
		}
		pending = kept
	}
	if len(pending) == 0 {
		return 0, 0
	}
	if !hasCore {
		o.mu.RLock()
		connected := o.state == model.StateConnected || o.state == model.StateConnecting
		o.mu.RUnlock()
		if connected {
			return 0, 0
		}
	}
	batch := max(1, probe.FeedRetestConcurrency)
	for lo := 0; lo < len(pending) && ctx.Err() == nil; lo += batch {
		chunk := pending[lo:min(lo+batch, len(pending))]
		alive := map[string]bool{}
		measured := map[string]int{} // NodeKey -> delay ms (0 = failed)
		bctx, cancel := context.WithTimeout(ctx, probe.ServerTestBudget)
		if hasCore {
			withIDs := make([]model.Node, len(chunk))
			for i, n := range chunk {
				n.ID = fmt.Sprintf("retest-%d", i)
				withIDs[i] = n
			}
			delays, err := coreProber.ProbeNodeDelays(bctx, withIDs)
			if err != nil {
				// The prober itself failed (no core binary, startup error):
				// that says nothing about the servers, so mark nothing.
				cancel()
				continue
			}
			for i, n := range withIDs {
				if delays[n.ID] > 0 {
					alive[endpointKey(chunk[i])] = true
				}
				measured[probe.NodeKey(chunk[i])] = delays[n.ID]
			}
		} else {
			var mu sync.Mutex
			var wg sync.WaitGroup
			for _, n := range chunk {
				wg.Add(1)
				go func(n model.Node) {
					defer wg.Done()
					ms, err := (probe.TCPDialer{Timeout: probe.ServerTestBudget}).ProbeGenerate204(bctx, n, "")
					mu.Lock()
					if err == nil && ms > 0 {
						alive[endpointKey(n)] = true
						measured[probe.NodeKey(n)] = ms
					} else {
						measured[probe.NodeKey(n)] = 0
					}
					mu.Unlock()
				}(n)
			}
			wg.Wait()
		}
		interrupted := ctx.Err() != nil
		cancel()
		if interrupted {
			break // shutting down: results are incomplete, not failures
		}
		o.live.record(chunk, alive)
		// Feed the server-health report: healthy counts and last-tested time
		// stay fresh even before the user connects.
		results := make([]probe.ProbeResult, len(chunk))
		for i, n := range chunk {
			results[i] = probe.ProbeResult{Node: n, RealDelayMS: measured[probe.NodeKey(n)]}
		}
		o.recordHealth(results, measured, time.Now())
		tested += len(chunk)
		dead += len(chunk) - len(alive)
	}
	return tested, dead
}

// startHealthMonitor checks the active server every probe.HealthInterval
// (10 s; throttled when the screen is off or battery saver is on). After
// probe.HealthFailuresBeforeFailover consecutive failures it marks the server
// dead and fails over to the next best one.
func (o *Orchestrator) startHealthMonitor(req ConnectRequest, active model.Node) {
	o.live.mu.Lock()
	if o.live.monitorCancel != nil {
		o.live.monitorCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	o.live.monitorCancel = cancel
	o.live.monitorGen++
	gen := o.live.monitorGen
	o.live.mu.Unlock()
	go o.runHealthMonitor(ctx, gen, req, active)
}

func (o *Orchestrator) stopHealthMonitor() {
	o.live.mu.Lock()
	defer o.live.mu.Unlock()
	if o.live.monitorCancel != nil {
		o.live.monitorCancel()
		o.live.monitorCancel = nil
	}
}

func (o *Orchestrator) runHealthMonitor(ctx context.Context, gen int, req ConnectRequest, active model.Node) {
	failures := 0
	slowStreak := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(o.healthInterval()):
		}
		cctx, cancel := context.WithTimeout(ctx, probe.ActiveHealthTimeout)
		delayMS, err := o.checkActiveDelay(cctx)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			failures = 0
			// Wave 2.6.0: real-delay slow-server auto-switch with
			// hysteresis. Only a measured, clearly faster candidate
			// and an elapsed cooldown trigger a swap.
			if delayMS > slowDelayThresholdMS {
				slowStreak++
			} else {
				slowStreak = 0
			}
			o.live.mu.Lock()
			sinceSwap := time.Since(o.live.lastSlowSwap)
			if o.live.lastSlowSwap.IsZero() {
				sinceSwap = slowSwapCooldown
			}
			o.live.mu.Unlock()
			if slowSwapDecision(slowStreak, delayMS, o.bestMeasuredCandidateDelay(probe.NodeKey(active)), sinceSwap) {
				o.live.mu.Lock()
				current := o.live.monitorGen == gen
				if current {
					o.live.lastSlowSwap = time.Now()
				}
				o.live.mu.Unlock()
				if !current {
					return
				}
				o.failoverFrom(ctx, req, active)
				return
			}
			continue
		}
		slowStreak = 0
		failures++
		if failures < probe.HealthFailuresBeforeFailover {
			continue
		}
		o.live.mu.Lock()
		current := o.live.monitorGen == gen
		o.live.mu.Unlock()
		if !current {
			return
		}
		o.live.markDead(active)
		o.failoverFrom(ctx, req, active)
		return
	}
}

func (o *Orchestrator) checkActive(ctx context.Context) error {
	_, err := o.checkActiveDelay(ctx)
	return err
}

// checkActiveDelay is checkActive plus the real measured delay (ms)
// through the tunnel; 0 when unmeasured or failed.
func (o *Orchestrator) checkActiveDelay(ctx context.Context) (int, error) {
	if o.live.check != nil {
		return 0, o.live.check(ctx)
	}
	o.mu.RLock()
	secret := o.clashSecret
	port := o.cfg.ClashAPIPort
	o.mu.RUnlock()
	client := cores.NewClashClient(fmt.Sprintf("http://127.0.0.1:%d", port), secret)
	timeout := probe.ActiveHealthTimeout
	if ms, err := client.TestDelay(ctx, "proxy-out", probe.DefaultProbeURL, timeout); err == nil {
		return ms, nil
	}
	ms, err := client.TestDelay(ctx, "proxy-out", probe.FallbackProbeURL, timeout)
	return ms, err
}

// failoverFrom reconnects after the active server failed its health checks;
// the failed server is already marked dead so ranking skips it. While the
// user wants a tunnel the reconnect goes through the resilience supervisor's
// stall path (re-detect the filtering mode, refresh clean IPs, mode-aware
// order, fallbacks and the DNS tunnel); otherwise it reconnects with the
// same request.
func (o *Orchestrator) failoverFrom(_ context.Context, req ConnectRequest, failed model.Node) {
	if o.live.failover != nil {
		o.live.failover(context.Background(), req, failed)
		return
	}
	o.mu.RLock()
	still := o.state == model.StateConnected && o.activeNode != nil && endpointKey(*o.activeNode) == endpointKey(failed)
	o.mu.RUnlock()
	if !still {
		return
	}
	o.res.mu.Lock()
	want := o.res.want
	o.res.mu.Unlock()
	if want {
		_ = orchHost{o}.Reconnect(context.Background(), resilience.ReconnectOptions{Reason: resilience.ReasonStall})
		return
	}
	_ = o.Connect(context.Background(), req)
}
