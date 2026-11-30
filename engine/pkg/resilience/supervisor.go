package resilience

import (
	"context"
	"sync"
	"time"
)

// ReconnectReason explains why the supervisor rebuilds the tunnel.
type ReconnectReason string

const (
	ReasonStall         ReconnectReason = "stall"          // tunnel stopped carrying traffic
	ReasonDropped       ReconnectReason = "dropped"        // user wanted a tunnel but it is down
	ReasonNetworkChange ReconnectReason = "network_change" // Wi-Fi/mobile switch while unhealthy
	ReasonClimb         ReconnectReason = "climb"          // periodic attempt to return to a better transport
)

// ReconnectOptions is passed to Host.Reconnect.
type ReconnectOptions struct {
	Reason ReconnectReason
	// ModeOverride, when set, is treated as the minimum restrictiveness for
	// ordering (escalation after repeated stalls). Empty = trust detection.
	ModeOverride Mode
}

// Host is the orchestrator-side surface the supervisor drives. Keeping it an
// interface lets every automatic behaviour be unit-tested with fakes.
type Host interface {
	Connected() bool
	// WantsConnection is true after the user pressed connect and until they disconnect.
	WantsConnection() bool
	// HealthCheck verifies end-to-end traffic through the running tunnel.
	HealthCheck(ctx context.Context) error
	// Detect runs filtering-mode detection (only called while not connected).
	Detect(ctx context.Context) Result
	// Reconnect stops the tunnel, re-detects, and connects with mode-aware
	// ordering, stepping down to fallbacks and the DNS tunnel as needed.
	Reconnect(ctx context.Context, opt ReconnectOptions) error
	// ActiveClass is the transport class of the connected node ("" if none).
	ActiveClass() TransportClass
	// CleanIPsStale reports whether the clean-IP cache for the current network is stale.
	CleanIPsStale() (stale bool, haveAny bool)
	// ScanCleanIPs runs a bounded clean-IP scan and caches the result.
	ScanCleanIPs(ctx context.Context) error
	// NetworkFingerprint changes whenever the underlying network changes.
	NetworkFingerprint() string
	// BatterySaver reports whether the user enabled battery saver.
	BatterySaver() bool
}

// SupervisorConfig tunes the automatic behaviour. Mobile defaults are slower
// and scan far less to protect battery and data.
type SupervisorConfig struct {
	Mobile          bool
	TickInterval    time.Duration
	DetectInterval  time.Duration // re-detect while disconnected
	HealthInterval  time.Duration // tunnel health probe while connected
	StallThreshold  int           // consecutive failed health checks = stall
	EscalateWindow  time.Duration // a second stall inside this window escalates the mode
	ClimbBase       time.Duration // first climb-back attempt after degrading
	ClimbMax        time.Duration
	ScanMinInterval time.Duration // never scan more often than this
	RetryBase       time.Duration // reconnect retry after a drop / failed reconnect
	RetryMax        time.Duration
}

// DefaultSupervisorConfig returns platform defaults.
func DefaultSupervisorConfig(mobile bool) SupervisorConfig {
	c := SupervisorConfig{
		Mobile: mobile, TickInterval: 5 * time.Second, DetectInterval: 10 * time.Minute,
		HealthInterval: 30 * time.Second, StallThreshold: 3, EscalateWindow: 10 * time.Minute,
		ClimbBase: 15 * time.Minute, ClimbMax: 60 * time.Minute, ScanMinInterval: 30 * time.Minute,
		RetryBase: 20 * time.Second, RetryMax: 5 * time.Minute,
	}
	if mobile {
		c.DetectInterval = 20 * time.Minute
		c.HealthInterval = 45 * time.Second
		c.ScanMinInterval = 3 * time.Hour
		c.ClimbBase = 20 * time.Minute
		c.ClimbMax = 90 * time.Minute
	}
	return c
}

// SupervisorStatus is exposed over the engine API for diagnostics.
type SupervisorStatus struct {
	LastMode       Mode      `json:"last_mode"`
	ModeOverride   Mode      `json:"mode_override,omitempty"`
	LastDetect     time.Time `json:"last_detect"`
	LastScan       time.Time `json:"last_scan"`
	HealthFailures int       `json:"health_failures"`
	Stalls         int       `json:"stalls"`
	Failovers      int       `json:"failovers"`
	Climbs         int       `json:"climbs"`
	NextClimb      time.Time `json:"next_climb,omitempty"`
	LastEvent      string    `json:"last_event"`
}

// Supervisor is a tick-driven state machine: Run calls Tick periodically and
// tests call Tick with a fake clock.
type Supervisor struct {
	host Host
	cfg  SupervisorConfig

	mu             sync.Mutex
	netChanged     bool
	lastFP         string
	lastDetect     time.Time
	lastMode       Mode
	lastScan       time.Time
	nextHealth     time.Time
	healthFailures int
	lastStall      time.Time
	override       Mode
	climbAt        time.Time
	climbBackoff   time.Duration
	retryAt        time.Time
	retryBackoff   time.Duration
	status         SupervisorStatus
}

// NewSupervisor builds a supervisor for host.
func NewSupervisor(host Host, cfg SupervisorConfig) *Supervisor {
	d := DefaultSupervisorConfig(cfg.Mobile)
	if cfg.TickInterval <= 0 {
		cfg.TickInterval = d.TickInterval
	}
	if cfg.DetectInterval <= 0 {
		cfg.DetectInterval = d.DetectInterval
	}
	if cfg.HealthInterval <= 0 {
		cfg.HealthInterval = d.HealthInterval
	}
	if cfg.StallThreshold <= 0 {
		cfg.StallThreshold = d.StallThreshold
	}
	if cfg.EscalateWindow <= 0 {
		cfg.EscalateWindow = d.EscalateWindow
	}
	if cfg.ClimbBase <= 0 {
		cfg.ClimbBase = d.ClimbBase
	}
	if cfg.ClimbMax <= 0 {
		cfg.ClimbMax = d.ClimbMax
	}
	if cfg.ScanMinInterval <= 0 {
		cfg.ScanMinInterval = d.ScanMinInterval
	}
	if cfg.RetryBase <= 0 {
		cfg.RetryBase = d.RetryBase
	}
	if cfg.RetryMax <= 0 {
		cfg.RetryMax = d.RetryMax
	}
	return &Supervisor{host: host, cfg: cfg, lastMode: ModeUnknown}
}

// NotifyNetworkChanged is called by platform callbacks (Android
// ConnectivityManager) in addition to the fingerprint polling.
func (s *Supervisor) NotifyNetworkChanged() {
	s.mu.Lock()
	s.netChanged = true
	s.mu.Unlock()
}

// NotifyConnected resets failover state after any successful (re)connect.
func (s *Supervisor) NotifyConnected(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.healthFailures = 0
	s.retryBackoff = 0
	s.retryAt = time.Time{}
	s.nextHealth = now.Add(s.healthInterval())
}

// NotifyDetected records a detection made outside the supervisor (on connect).
func (s *Supervisor) NotifyDetected(r Result) {
	s.mu.Lock()
	s.lastMode, s.lastDetect = r.Mode, r.DetectedAt
	s.mu.Unlock()
}

// Override returns the current escalation override ("" when none).
func (s *Supervisor) Override() Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.override
}

// Status returns a snapshot for diagnostics.
func (s *Supervisor) Status() SupervisorStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status
	st.LastMode, st.ModeOverride, st.LastDetect, st.LastScan = s.lastMode, s.override, s.lastDetect, s.lastScan
	st.HealthFailures, st.NextClimb = s.healthFailures, s.climbAt
	return st
}

// Run ticks until ctx is done. The first tick runs immediately (startup detection).
func (s *Supervisor) Run(ctx context.Context) {
	t := time.NewTicker(s.cfg.TickInterval)
	defer t.Stop()
	s.Tick(ctx, time.Now())
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s.Tick(ctx, now)
		}
	}
}

func (s *Supervisor) healthInterval() time.Duration {
	if s.host.BatterySaver() {
		return s.cfg.HealthInterval * 2
	}
	return s.cfg.HealthInterval
}

func (s *Supervisor) event(msg string) { s.status.LastEvent = msg }

// Tick advances the state machine once. Host calls are made without holding
// the lock so they may call back into Notify*.
func (s *Supervisor) Tick(ctx context.Context, now time.Time) {
	fp := s.host.NetworkFingerprint()
	s.mu.Lock()
	changed := s.netChanged || (s.lastFP != "" && fp != s.lastFP)
	s.netChanged = false
	s.lastFP = fp
	if changed {
		s.event("network changed")
		s.override = "" // a new network gets a fresh detection, not the old escalation
		s.lastDetect = time.Time{}
		s.nextHealth = now // verify the tunnel right away
		s.retryAt = time.Time{}
		s.retryBackoff = 0
	}
	s.mu.Unlock()

	if s.host.Connected() {
		s.tickConnected(ctx, now)
		return
	}
	s.tickDisconnected(ctx, now, changed)
}

func (s *Supervisor) tickDisconnected(ctx context.Context, now time.Time, changed bool) {
	s.mu.Lock()
	detectDue := s.lastDetect.IsZero() || now.Sub(s.lastDetect) >= s.cfg.DetectInterval
	s.mu.Unlock()
	if detectDue {
		r := s.host.Detect(ctx)
		s.mu.Lock()
		s.lastMode, s.lastDetect = r.Mode, now
		s.event("detected " + string(r.Mode))
		s.mu.Unlock()
	}
	s.maybeScan(ctx, now)

	if !s.host.WantsConnection() {
		return
	}
	s.mu.Lock()
	due := s.retryAt.IsZero() || !now.Before(s.retryAt) || changed
	override := s.override
	s.mu.Unlock()
	if !due {
		return
	}
	err := s.host.Reconnect(ctx, ReconnectOptions{Reason: ReasonDropped, ModeOverride: override})
	s.afterReconnect(now, err, ReasonDropped)
}

func (s *Supervisor) maybeScan(ctx context.Context, now time.Time) {
	s.mu.Lock()
	mode := s.lastMode
	if s.override != "" && s.override.Severity() > mode.Severity() {
		mode = s.override
	}
	tooSoon := !s.lastScan.IsZero() && now.Sub(s.lastScan) < s.cfg.ScanMinInterval
	s.mu.Unlock()
	if !mode.NeedsCleanIPs() || tooSoon {
		return
	}
	stale, haveAny := s.host.CleanIPsStale()
	if !stale {
		return
	}
	// On Android with battery saver only scan when there is nothing cached in
	// whitelist mode, i.e. when connecting would otherwise be impossible.
	if s.cfg.Mobile && s.host.BatterySaver() && (haveAny || mode != ModeWhitelist) {
		return
	}
	s.mu.Lock()
	s.lastScan = now
	s.event("clean-ip scan")
	s.mu.Unlock()
	_ = s.host.ScanCleanIPs(ctx)
}

func (s *Supervisor) tickConnected(ctx context.Context, now time.Time) {
	s.mu.Lock()
	if s.nextHealth.IsZero() {
		s.nextHealth = now.Add(s.healthInterval())
	}
	healthDue := !now.Before(s.nextHealth)
	s.mu.Unlock()

	if healthDue {
		err := s.host.HealthCheck(ctx)
		s.mu.Lock()
		s.nextHealth = now.Add(s.healthInterval())
		if err != nil {
			s.healthFailures++
			// probe faster while unhealthy so a stall is confirmed in ~30s
			s.nextHealth = now.Add(s.cfg.TickInterval * 2)
		} else {
			s.healthFailures = 0
		}
		stalled := s.healthFailures >= s.cfg.StallThreshold
		var opt ReconnectOptions
		if stalled {
			s.healthFailures = 0
			s.status.Stalls++
			if !s.lastStall.IsZero() && now.Sub(s.lastStall) < s.cfg.EscalateWindow {
				base := s.lastMode
				if s.override != "" {
					base = s.override
				}
				s.override = base.Escalate()
			}
			s.lastStall = now
			opt = ReconnectOptions{Reason: ReasonStall, ModeOverride: s.override}
			s.event("stall: failing over")
		}
		s.mu.Unlock()
		if stalled {
			err := s.host.Reconnect(ctx, opt)
			s.afterReconnect(now, err, ReasonStall)
			return
		}
	}

	// Climb back towards a better transport after degrading.
	s.mu.Lock()
	degraded := s.override != "" || isDegradedClass(s.host.ActiveClass())
	if !degraded {
		s.climbAt, s.climbBackoff = time.Time{}, 0
		s.mu.Unlock()
		return
	}
	if s.climbAt.IsZero() {
		s.climbBackoff = s.cfg.ClimbBase
		if s.host.BatterySaver() {
			s.climbBackoff *= 2
		}
		s.climbAt = now.Add(s.climbBackoff)
		s.mu.Unlock()
		return
	}
	if now.Before(s.climbAt) {
		s.mu.Unlock()
		return
	}
	prevOverride := s.override
	s.override = ""
	s.status.Climbs++
	s.event("climb-back attempt")
	s.mu.Unlock()

	err := s.host.Reconnect(ctx, ReconnectOptions{Reason: ReasonClimb})
	s.mu.Lock()
	stillDegraded := err != nil || isDegradedClass(s.host.ActiveClass())
	if err != nil && prevOverride != "" {
		s.override = prevOverride
	}
	if stillDegraded {
		s.climbBackoff *= 2
		if s.climbBackoff > s.cfg.ClimbMax {
			s.climbBackoff = s.cfg.ClimbMax
		}
		s.climbAt = now.Add(s.climbBackoff)
	} else {
		s.climbAt, s.climbBackoff = time.Time{}, 0
	}
	s.mu.Unlock()
	if err == nil {
		s.NotifyConnected(now)
	}
}

func (s *Supervisor) afterReconnect(now time.Time, err error, reason ReconnectReason) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.status.Failovers++
		s.healthFailures = 0
		s.retryBackoff = 0
		s.retryAt = time.Time{}
		s.nextHealth = now.Add(s.healthInterval())
		return
	}
	if s.retryBackoff == 0 {
		s.retryBackoff = s.cfg.RetryBase
	} else {
		s.retryBackoff *= 2
		if s.retryBackoff > s.cfg.RetryMax {
			s.retryBackoff = s.cfg.RetryMax
		}
		// Two failed reconnects in a row: the detector is probably optimistic.
		base := s.lastMode
		if s.override != "" {
			base = s.override
		}
		s.override = base.Escalate()
	}
	s.retryAt = now.Add(s.retryBackoff)
	s.event("reconnect failed (" + string(reason) + ")")
}

func isDegradedClass(c TransportClass) bool {
	return c == ClassFallback || c == ClassTor || c == ClassDNSTunnel
}
