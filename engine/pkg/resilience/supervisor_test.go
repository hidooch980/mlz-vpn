package resilience

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeHost struct {
	connected   bool
	want        bool
	healthErr   error
	mode        Mode
	detects     int
	reconnects  []ReconnectOptions
	reconnectFn func(opt ReconnectOptions) error
	class       TransportClass
	stale       bool
	haveIPs     bool
	scans       int
	fp          string
	battery     bool
}

func (h *fakeHost) Connected() bool                   { return h.connected }
func (h *fakeHost) WantsConnection() bool             { return h.want }
func (h *fakeHost) HealthCheck(context.Context) error { return h.healthErr }
func (h *fakeHost) ActiveClass() TransportClass       { return h.class }
func (h *fakeHost) CleanIPsStale() (bool, bool)       { return h.stale, h.haveIPs }
func (h *fakeHost) NetworkFingerprint() string        { return h.fp }
func (h *fakeHost) BatterySaver() bool                { return h.battery }
func (h *fakeHost) ScanCleanIPs(context.Context) error {
	h.scans++
	h.stale = false
	h.haveIPs = true
	return nil
}
func (h *fakeHost) Detect(context.Context) Result {
	h.detects++
	return Result{Mode: h.mode, DetectedAt: time.Now()}
}
func (h *fakeHost) Reconnect(_ context.Context, opt ReconnectOptions) error {
	h.reconnects = append(h.reconnects, opt)
	if h.reconnectFn != nil {
		return h.reconnectFn(opt)
	}
	h.connected = true
	return nil
}

var t0 = time.Unix(1_700_000_000, 0)

func testSup(h *fakeHost, mobile bool) *Supervisor {
	cfg := DefaultSupervisorConfig(mobile)
	return NewSupervisor(h, cfg)
}

func TestStartupDetectsAndScansInWhitelist(t *testing.T) {
	h := &fakeHost{mode: ModeWhitelist, stale: true, fp: "wifi"}
	s := testSup(h, false)
	s.Tick(context.Background(), t0)
	if h.detects != 1 || h.scans != 1 {
		t.Fatalf("startup must detect and scan: detects=%d scans=%d", h.detects, h.scans)
	}
	// no repeated detection/scan on the next tick
	h.stale = true
	s.Tick(context.Background(), t0.Add(5*time.Second))
	if h.detects != 1 || h.scans != 1 {
		t.Fatalf("throttling broken: detects=%d scans=%d", h.detects, h.scans)
	}
	// scan throttle: still stale, but only after ScanMinInterval
	s.Tick(context.Background(), t0.Add(31*time.Minute))
	if h.scans != 2 {
		t.Fatalf("expected second scan after min interval, got %d", h.scans)
	}
}

func TestOpenNetworkDoesNotScan(t *testing.T) {
	h := &fakeHost{mode: ModeOpen, stale: true, fp: "wifi"}
	testSup(h, false).Tick(context.Background(), t0)
	if h.scans != 0 {
		t.Fatal("open network must not spend data on scanning")
	}
}

func TestMobileBatterySaverScansOnlyWhenNothingCached(t *testing.T) {
	h := &fakeHost{mode: ModeHeavyDPI, stale: true, haveIPs: true, battery: true, fp: "mci"}
	s := testSup(h, true)
	s.Tick(context.Background(), t0)
	if h.scans != 0 {
		t.Fatal("battery saver + heavy DPI + cached IPs: skip scan")
	}
	h2 := &fakeHost{mode: ModeWhitelist, stale: true, haveIPs: false, battery: true, fp: "mci"}
	testSup(h2, true).Tick(context.Background(), t0)
	if h2.scans != 1 {
		t.Fatal("whitelist with no cached IPs must scan even on battery saver")
	}
	// mobile scan interval is 3h
	h3 := &fakeHost{mode: ModeWhitelist, stale: true, fp: "mci"}
	s3 := testSup(h3, true)
	s3.Tick(context.Background(), t0)
	h3.stale = true
	s3.Tick(context.Background(), t0.Add(time.Hour))
	if h3.scans != 1 {
		t.Fatalf("mobile must not rescan within 3h, scans=%d", h3.scans)
	}
}

func TestNetworkChangeTriggersRedetect(t *testing.T) {
	h := &fakeHost{mode: ModeOpen, fp: "wifi"}
	s := testSup(h, false)
	s.Tick(context.Background(), t0)
	s.Tick(context.Background(), t0.Add(5*time.Second))
	if h.detects != 1 {
		t.Fatal("no redetect without change")
	}
	h.fp = "mobile"
	s.Tick(context.Background(), t0.Add(10*time.Second))
	if h.detects != 2 {
		t.Fatal("fingerprint change must re-detect")
	}
	s.NotifyNetworkChanged() // Android callback
	s.Tick(context.Background(), t0.Add(15*time.Second))
	if h.detects != 3 {
		t.Fatal("platform callback must re-detect")
	}
}

func TestDroppedConnectionAutoReconnectsWithBackoff(t *testing.T) {
	h := &fakeHost{mode: ModeHeavyDPI, want: true, fp: "wifi"}
	h.reconnectFn = func(ReconnectOptions) error { return errors.New("no server") }
	s := testSup(h, false)
	s.Tick(context.Background(), t0)
	if len(h.reconnects) != 1 || h.reconnects[0].Reason != ReasonDropped {
		t.Fatalf("expected immediate reconnect: %+v", h.reconnects)
	}
	s.Tick(context.Background(), t0.Add(5*time.Second))
	if len(h.reconnects) != 1 {
		t.Fatal("retry must back off")
	}
	s.Tick(context.Background(), t0.Add(21*time.Second))
	if len(h.reconnects) != 2 {
		t.Fatalf("expected retry after base backoff, got %d", len(h.reconnects))
	}
	// second failure escalates the mode for the next attempt and doubles backoff
	s.Tick(context.Background(), t0.Add(50*time.Second))
	if len(h.reconnects) != 2 {
		t.Fatal("backoff should have doubled to 40s")
	}
	s.Tick(context.Background(), t0.Add(62*time.Second))
	if len(h.reconnects) != 3 || h.reconnects[2].ModeOverride != ModeWhitelist {
		t.Fatalf("expected escalated retry: %+v", h.reconnects)
	}
	// user disconnected: nothing more happens
	h.want = false
	s.Tick(context.Background(), t0.Add(10*time.Minute))
	if len(h.reconnects) != 3 {
		t.Fatal("must not reconnect after the user disconnects")
	}
}

func TestStallFailoverEscalatesAndClimbsBack(t *testing.T) {
	h := &fakeHost{mode: ModeHeavyDPI, want: true, connected: true, class: ClassReality, fp: "wifi"}
	s := testSup(h, false)
	s.NotifyDetected(Result{Mode: ModeHeavyDPI, DetectedAt: t0})
	now := t0
	s.Tick(context.Background(), now) // schedules first health check
	h.healthErr = errors.New("timeout")
	stallAfter := func() {
		for i := 0; i < 20 && len(h.reconnects) == 0; i++ {
			now = now.Add(15 * time.Second)
			s.Tick(context.Background(), now)
		}
	}
	stallAfter()
	if len(h.reconnects) != 1 || h.reconnects[0].Reason != ReasonStall || h.reconnects[0].ModeOverride != "" {
		t.Fatalf("first stall: plain failover expected: %+v", h.reconnects)
	}
	// second stall within the escalate window -> whitelist override (CDN/Tor/DNS tunnel)
	h.reconnects = nil
	h.class = ClassTor
	stallAfter()
	if len(h.reconnects) != 1 || h.reconnects[0].ModeOverride != ModeWhitelist {
		t.Fatalf("second stall must escalate: %+v", h.reconnects)
	}
	if s.Override() != ModeWhitelist {
		t.Fatal("override not kept")
	}
	// healthy on a degraded transport: climb back after ClimbBase
	h.healthErr = nil
	h.reconnects = nil
	now = now.Add(time.Second)
	s.Tick(context.Background(), now) // schedules climb
	s.Tick(context.Background(), now.Add(10*time.Minute))
	if len(h.reconnects) != 0 {
		t.Fatal("climb too early")
	}
	h.reconnectFn = func(opt ReconnectOptions) error { h.class = ClassTor; return nil } // still degraded
	s.Tick(context.Background(), now.Add(16*time.Minute))
	if len(h.reconnects) != 1 || h.reconnects[0].Reason != ReasonClimb || h.reconnects[0].ModeOverride != "" {
		t.Fatalf("expected climb attempt without override: %+v", h.reconnects)
	}
	// still degraded -> backoff doubles (30m)
	s.Tick(context.Background(), now.Add(40*time.Minute))
	if len(h.reconnects) != 1 {
		t.Fatal("climb backoff should have doubled")
	}
	h.reconnectFn = func(opt ReconnectOptions) error { h.class = ClassReality; return nil }
	s.Tick(context.Background(), now.Add(47*time.Minute))
	if len(h.reconnects) != 2 {
		t.Fatalf("expected second climb, got %d", len(h.reconnects))
	}
	// back on Reality: no more climbs
	s.Tick(context.Background(), now.Add(5*time.Hour))
	if len(h.reconnects) != 2 {
		t.Fatal("no climbs once on a good transport")
	}
	if st := s.Status(); st.Stalls != 2 || st.Climbs != 2 {
		t.Fatalf("status counters: %+v", st)
	}
}

func TestHealthyTunnelIsLeftAlone(t *testing.T) {
	h := &fakeHost{mode: ModeOpen, want: true, connected: true, class: ClassReality, fp: "wifi"}
	s := testSup(h, false)
	for i := 0; i < 200; i++ {
		s.Tick(context.Background(), t0.Add(time.Duration(i)*5*time.Second))
	}
	if len(h.reconnects) != 0 || h.detects != 0 || h.scans != 0 {
		t.Fatalf("healthy tunnel must not be touched: %+v detects=%d scans=%d", h.reconnects, h.detects, h.scans)
	}
}

func TestNetworkChangeWhileConnectedChecksHealthImmediately(t *testing.T) {
	h := &fakeHost{mode: ModeOpen, want: true, connected: true, class: ClassReality, fp: "wifi"}
	s := testSup(h, false)
	s.Tick(context.Background(), t0)
	h.fp = "mobile"
	h.healthErr = errors.New("dead")
	now := t0.Add(time.Second)
	for i := 0; i < 6; i++ {
		s.Tick(context.Background(), now)
		now = now.Add(10 * time.Second)
	}
	if len(h.reconnects) != 1 {
		t.Fatalf("network change + dead tunnel must fail over within ~30s, got %d", len(h.reconnects))
	}
}
