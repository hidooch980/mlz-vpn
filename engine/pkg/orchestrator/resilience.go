package orchestrator

// Shutdown-resilience glue (feat/shutdown-resilience).
//
// Everything that adapts the connection to Iran's filtering regime lives in
// pkg/resilience; this file is the only orchestrator code that knows about it.
// orchestrator.go only carries small hooks, each marked "resilience hook".

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/diagnostics"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/resilience"
)

// detectionFreshness is how long a pre-connect detection is reused by Connect.
const detectionFreshness = 3 * time.Minute

// resilienceState is embedded (zero value usable) in Orchestrator.
type resilienceState struct {
	mu          sync.Mutex
	detector    *resilience.Detector // nil until auto mode starts or a test injects one
	last        resilience.Result
	cache       *resilience.CleanIPCache
	lastScan    *resilience.ScanReport
	scanning    bool
	supervisor  *resilience.Supervisor
	want        bool
	lastReq     ConnectRequest
	override    resilience.Mode
	netCounter  int
	scanConfig  *resilience.ScanConfig // test injection
	stalledNode map[string]time.Time
	dnsttAnyOS  bool // tests only: dnstt is shipped for Windows
}

// FilteringStatus is returned by the engine API for diagnostics screens.
type FilteringStatus struct {
	Detection   resilience.Result            `json:"detection"`
	Supervisor  *resilience.SupervisorStatus `json:"supervisor,omitempty"`
	CleanIPs    []resilience.CleanIP         `json:"clean_ips,omitempty"`
	CleanIPsAt  int64                        `json:"clean_ips_scanned_at,omitempty"`
	Scanning    bool                         `json:"scanning"`
	NetworkKey  string                       `json:"network_key"`
	DNSTunnel   bool                         `json:"dns_tunnel_configured"`
	AutoEnabled bool                         `json:"auto_enabled"`
}

func (o *Orchestrator) isMobile() bool {
	return runtime.GOOS == "android" || o.cfg.AndroidLibDir != ""
}

func (o *Orchestrator) resCache() *resilience.CleanIPCache {
	o.res.mu.Lock()
	defer o.res.mu.Unlock()
	if o.res.cache == nil {
		o.res.cache = resilience.NewCleanIPCache(o.cfg.CacheDir)
	}
	return o.res.cache
}

// detectorLocked builds the live detector, reusing the diagnostics prober for
// the UDP, DNS-poisoning and domestic checks so there is one implementation.
func (o *Orchestrator) ensureDetector() *resilience.Detector {
	o.res.mu.Lock()
	defer o.res.mu.Unlock()
	if o.res.detector == nil {
		lp := resilience.NewLiveProbes()
		prober := o.prober
		if prober != nil {
			lp.UDPDelegate = prober.TestUDPReachable
			lp.PoisonDelegate = prober.CheckDNSPoisoned
			lp.DomesticDelegate = prober.TestIranDirect
		}
		o.res.detector = resilience.NewDetector(lp)
	}
	return o.res.detector
}

// DetectFilteringMode runs detection now. While connected the probes would
// travel through the tunnel, so the last pre-connect result is returned.
func (o *Orchestrator) DetectFilteringMode(ctx context.Context) resilience.Result {
	if o.Snapshot().State == model.StateConnected {
		o.res.mu.Lock()
		r := o.res.last
		o.res.mu.Unlock()
		return r
	}
	r := o.ensureDetector().Detect(ctx)
	o.res.mu.Lock()
	o.res.last = r
	sup := o.res.supervisor
	o.res.mu.Unlock()
	if sup != nil {
		sup.NotifyDetected(r)
	}
	return r
}

// effectiveResult applies the supervisor escalation override to the last detection.
func (o *Orchestrator) effectiveResult() resilience.Result {
	o.res.mu.Lock()
	r := o.res.last
	ov := o.res.override
	sup := o.res.supervisor
	o.res.mu.Unlock()
	if sup != nil && sup.Override() != "" {
		ov = sup.Override()
	}
	if ov != "" && ov.Severity() > r.Mode.Severity() {
		r.Mode = ov
		if ov == resilience.ModeWhitelist || ov == resilience.ModeHeavyDPI {
			r.UDPBlocked = true
		}
	}
	return r
}

// NetworkKey identifies the current underlying network (ignores our own TUN).
func (o *Orchestrator) NetworkKey() string {
	o.res.mu.Lock()
	counter := o.res.netCounter
	o.res.mu.Unlock()
	return networkFingerprint(o.isMobile(), counter)
}

func networkFingerprint(mobile bool, counter int) string {
	parts := []string{}
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(ifc.Name)
		if name == "mlz0" || strings.HasPrefix(name, "tun") || strings.HasPrefix(name, "wintun") {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil || ipn.IP.IsLinkLocalUnicast() {
				continue
			}
			ip4 := ipn.IP.To4()
			if ip4[0] == 172 && ip4[1] == 19 { // our TUN range
				continue
			}
			// /24 keeps the key stable across DHCP renewals on the same LAN.
			parts = append(parts, fmt.Sprintf("%s=%d.%d.%d", name, ip4[0], ip4[1], ip4[2]))
		}
	}
	sort.Strings(parts)
	if mobile {
		// Android interface addresses are hidden behind the VPN; the platform
		// callback counter is the reliable change signal there.
		parts = append(parts, fmt.Sprintf("cb=%d", counter))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:6])
}

// NotifyNetworkChanged is called by Android's ConnectivityManager callback,
// the desktop interface watcher, or the IPC endpoint. It re-detects the
// filtering mode (resilience) and, wave 1.1.0, re-checks the live tunnel
// for auto-reconnect. It returns true when a reconnect check was scheduled.
func (o *Orchestrator) NotifyNetworkChanged() bool {
	o.res.mu.Lock()
	o.res.netCounter++
	sup := o.res.supervisor
	o.res.mu.Unlock()
	if sup != nil {
		sup.NotifyNetworkChanged()
	}
	return o.maybeAutoReconnect()
}

// RunCleanIPScan scans Cloudflare edges for the current network and caches the
// ranked result. Skipped while connected (results would describe the tunnel).
func (o *Orchestrator) RunCleanIPScan(ctx context.Context) (resilience.ScanReport, error) {
	if o.Snapshot().State == model.StateConnected {
		return resilience.ScanReport{}, errors.New("clean-ip scan runs only while disconnected or during automatic failover")
	}
	return o.scanCleanIPs(ctx)
}

func (o *Orchestrator) scanCleanIPs(ctx context.Context) (resilience.ScanReport, error) {
	o.res.mu.Lock()
	if o.res.scanning {
		o.res.mu.Unlock()
		return resilience.ScanReport{}, errors.New("scan already running")
	}
	o.res.scanning = true
	injected := o.res.scanConfig
	o.res.mu.Unlock()
	defer func() {
		o.res.mu.Lock()
		o.res.scanning = false
		o.res.mu.Unlock()
	}()

	cfg := resilience.DesktopScanConfig()
	if o.isMobile() {
		cfg = resilience.MobileScanConfig()
	}
	if injected != nil {
		cfg = *injected
	}
	nodes, _ := o.fetcher.CachedNodes()
	if sni := resilience.ScanSNIFromNodes(nodes); sni != "" && cfg.SNI == "" {
		cfg.SNI = sni
	}
	rep := resilience.Scan(ctx, cfg)
	key := o.NetworkKey()
	if len(rep.Results) > 0 {
		_ = o.resCache().Put(key, rep)
	}
	o.res.mu.Lock()
	o.res.lastScan = &rep
	o.res.mu.Unlock()
	if len(rep.Results) == 0 {
		return rep, errors.New("no clean Cloudflare IP answered on this network")
	}
	return rep, nil
}

// FilteringStatus reports detection, supervisor and clean-IP state.
func (o *Orchestrator) FilteringStatus() FilteringStatus {
	key := o.NetworkKey()
	ips, at, _ := o.resCache().Get(key)
	o.res.mu.Lock()
	st := FilteringStatus{
		Detection:   o.res.last,
		Scanning:    o.res.scanning,
		NetworkKey:  key,
		AutoEnabled: o.res.supervisor != nil,
	}
	sup := o.res.supervisor
	o.res.mu.Unlock()
	if sup != nil {
		s := sup.Status()
		st.Supervisor = &s
	}
	if len(ips) > 10 {
		ips = ips[:10]
	}
	st.CleanIPs = ips
	if !at.IsZero() {
		st.CleanIPsAt = at.Unix()
	}
	ds, _ := resilience.LoadDNSTunnelSettings(o.cfg.CacheDir)
	st.DNSTunnel = ds.Enabled && ds.Validate() == nil
	return st
}

// SetDNSTunnelSettings stores the user's dnstt resolver domain and pubkey.
func (o *Orchestrator) SetDNSTunnelSettings(s resilience.DNSTunnelSettings) error {
	return resilience.SaveDNSTunnelSettings(o.cfg.CacheDir, s)
}

// --- Connect hooks -------------------------------------------------------

// resiliencePrepareNodes (resilience hook in Connect) records the user's
// intent, refreshes a stale detection while disconnected, removes recently
// stalled nodes and adds clean-IP clones of CDN-fronted servers.
func (o *Orchestrator) resiliencePrepareNodes(ctx context.Context, req ConnectRequest, nodes []model.Node) []model.Node {
	o.res.mu.Lock()
	o.res.want = true
	o.res.lastReq = req
	auto := o.res.detector != nil || o.res.supervisor != nil
	last := o.res.last
	stalled := make(map[string]bool, len(o.res.stalledNode))
	for id, until := range o.res.stalledNode {
		if time.Now().Before(until) {
			stalled[id] = true
		}
	}
	o.res.mu.Unlock()
	o.mu.RLock()
	tunnelUp := o.activeNode != nil // previous session still running: probes would use it
	o.mu.RUnlock()

	if auto && !tunnelUp && (last.DetectedAt.IsZero() || time.Since(last.DetectedAt) > detectionFreshness) {
		dctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		o.DetectFilteringMode(dctx)
		cancel()
	}
	r := o.effectiveResult()

	if len(stalled) > 0 {
		kept := make([]model.Node, 0, len(nodes))
		for _, n := range nodes {
			if !stalled[n.ID] {
				kept = append(kept, n)
			}
		}
		if len(kept) > 0 {
			nodes = kept
		}
	}

	key := o.NetworkKey()
	clean, _, fresh := o.resCache().Get(key)
	// Whitelist mode with nothing cached: a short synchronous scan is the only
	// way the first connect can succeed.
	if auto && !fresh && r.Mode == resilience.ModeWhitelist {
		cfg := resilience.MobileScanConfig()
		cfg.Deadline = 15 * time.Second
		o.res.mu.Lock()
		if o.res.scanConfig == nil {
			o.res.scanConfig = &cfg
			o.res.mu.Unlock()
			if rep, err := o.scanCleanIPs(ctx); err == nil {
				clean = rep.Results
			}
			o.res.mu.Lock()
			o.res.scanConfig = nil
		}
		o.res.mu.Unlock()
	}
	if len(clean) > 0 && (r.Mode.NeedsCleanIPs() || fresh) {
		nodes = resilience.SubstituteCleanIPs(nodes, clean, resilience.SubstituteOptions{})
	}
	return resilience.ApplyAntiDPIHints(nodes, r)
}

// resilienceOrderRanked (resilience hook in Connect) applies the mode-aware
// transport order on top of the existing ranking. With no detection result
// (tests, first launch before auto mode) the ranking is left untouched.
func (o *Orchestrator) resilienceOrderRanked(ranked []probe.ProbeResult) []probe.ProbeResult {
	r := o.effectiveResult()
	if r.Mode == resilience.ModeUnknown || r.Mode == "" {
		return ranked
	}
	return resilience.OrderForMode(ranked, r, func(p probe.ProbeResult) model.Node { return p.Node })
}

// resilienceLastResort (resilience hook in Connect) tries the DNS tunnel after
// every ranked candidate failed. Windows only: dnstt ships as a sidecar binary.
func (o *Orchestrator) resilienceLastResort(ctx context.Context, req ConnectRequest) *probe.ProbeResult {
	for _, n := range o.dnsTunnelCandidates() {
		delay, err := o.tryCandidate(ctx, n, req, 20*time.Second)
		if err != nil {
			o.stopCores()
			continue
		}
		return &probe.ProbeResult{Node: n, RealDelayMS: delay}
	}
	return nil
}

func (o *Orchestrator) dnsTunnelCandidates() []model.Node {
	o.res.mu.Lock()
	anyOS := o.res.dnsttAnyOS
	o.res.mu.Unlock()
	if o.isMobile() || (runtime.GOOS != "windows" && !anyOS) {
		return nil
	}
	settings, _ := resilience.LoadDNSTunnelSettings(o.cfg.CacheDir)
	feed, _ := o.fetcher.CachedNodes()
	return resilience.DNSTunnelCandidates(settings, feed)
}

// resilienceHasLastResort reports whether a DNS tunnel can still be tried.
func (o *Orchestrator) resilienceHasLastResort() bool { return len(o.dnsTunnelCandidates()) > 0 }

// tryCandidate starts cores for node and runs the same end-to-end health check
// Connect uses. DNS tunnels are slow, so the caller passes a larger timeout.
func (o *Orchestrator) tryCandidate(ctx context.Context, node model.Node, req ConnectRequest, timeout time.Duration) (int, error) {
	if err := o.startCoresForNode(ctx, node, req); err != nil {
		return 0, err
	}
	if o.cfg.DisableHealthCheck || o.cfg.ClashAPIPort <= 0 {
		return 0, nil
	}
	if err := o.waitClashReady(ctx); err != nil {
		return 0, err
	}
	return o.tunnelDelay(ctx, timeout)
}

func (o *Orchestrator) tunnelDelay(ctx context.Context, timeout time.Duration) (int, error) {
	o.mu.RLock()
	secret := o.clashSecret
	o.mu.RUnlock()
	pctx, cancel := context.WithTimeout(ctx, timeout+2*time.Second)
	defer cancel()
	client := cores.NewClashClient(fmt.Sprintf("http://127.0.0.1:%d", o.cfg.ClashAPIPort), secret)
	delay, err := client.TestDelay(pctx, "proxy-out", probe.DefaultProbeURL, timeout)
	if err != nil {
		delay, err = client.TestDelay(pctx, "proxy-out", probe.FallbackProbeURL, timeout)
	}
	return delay, err
}

// resilienceFailureMessage (resilience hook) replaces the generic failure text
// with the intranet-only explanation when that is the detected regime.
func (o *Orchestrator) resilienceFailureMessage(msg string) string {
	if o.effectiveResult().Mode == resilience.ModeIntranet {
		return resilience.IntranetMessageFA
	}
	return msg
}

// resilienceOnUserDisconnect (resilience hook in Disconnect) stops automatic reconnects.
func (o *Orchestrator) resilienceOnUserDisconnect() {
	o.res.mu.Lock()
	o.res.want = false
	o.res.mu.Unlock()
}

// --- Diagnostics hooks ---------------------------------------------------

// resilienceAppendDiagnostics (resilience hook in diagnose) adds the
// filtering-mode step. Detection runs only while disconnected.
func (o *Orchestrator) resilienceAppendDiagnostics(ctx context.Context, report *model.DiagnosticsReport, rt diagnostics.RuntimeContext) {
	var r resilience.Result
	if rt.Connected {
		r = o.effectiveResult()
	} else {
		dctx, cancel := context.WithTimeout(ctx, 7*time.Second)
		r = o.DetectFilteringMode(dctx)
		cancel()
	}
	// Wave 3.1.1: the filtering verdict must agree with the UDP check in
	// the same report; a stale "open network" result is reconciled.
	for _, st := range report.Steps {
		if st.ID == "dpi" && st.Status == "failed" {
			r = r.WithUDPBlocked()
		}
	}
	report.Steps = append(report.Steps, filteringStep(r, rt.Connected))
}

func filteringStep(r resilience.Result, connected bool) model.DiagnosticStep {
	st := model.DiagnosticStep{
		ID: "filtering_mode", TitleFA: "تشخیص نوع فیلترینگ/قطعی: " + r.TitleFA,
		Status: "info", Severity: "info", DetailFA: r.AdviceFA,
	}
	switch r.Mode {
	case resilience.ModeOpen:
		st.Status, st.Severity = "ok", "ok"
	case resilience.ModeUDPBlocked:
		st.Status, st.Severity = "failed", "warning"
	case resilience.ModeWhitelist:
		st.Status, st.Severity = "failed", "warning"
		st.CanAutoFix, st.FixLabelFA = true, "اسکن خودکار IP تمیز Cloudflare"
	case resilience.ModeHeavyDPI:
		st.CanAutoFix, st.FixLabelFA = true, "اسکن خودکار IP تمیز Cloudflare"
	case resilience.ModeIntranet:
		st.Status, st.Severity = "failed", "critical"
	}
	if connected && !r.DetectedAt.IsZero() {
		st.DetailFA += " (سنجش پیش از اتصال: " + r.DetectedAt.Format("15:04") + ")"
	}
	return st
}

// resilienceHeal (resilience hook in AutoHealDiagnostics) refreshes clean IPs
// when the mode needs them. Optional: the supervisor does this on its own.
func (o *Orchestrator) resilienceHeal(ctx context.Context, report *model.DiagnosticsReport, rt diagnostics.RuntimeContext) {
	r := o.effectiveResult()
	if !r.Mode.NeedsCleanIPs() || rt.Connected {
		return
	}
	rep, err := o.scanCleanIPs(ctx)
	for i := range report.Steps {
		if report.Steps[i].ID != "filtering_mode" {
			continue
		}
		if err != nil {
			report.Steps[i].DetailFA += " اسکن IP تمیز نتیجه‌ای نداد: " + err.Error()
		} else {
			report.Steps[i].Status = "fixed"
			report.Steps[i].AutoApplied = true
			report.Steps[i].DetailFA = fmt.Sprintf("%d IP تمیز Cloudflare پیدا و جایگزین آدرس سرورهای CDN شد (بهترین: %s:%d، %dms).",
				len(rep.Results), rep.Results[0].IP, rep.Results[0].Port, rep.Results[0].LatencyMS)
		}
	}
}

// --- Supervisor host -----------------------------------------------------

// runResilienceSupervisor (resilience hook in StartBackgroundSync) enables
// fully automatic mode: detection at startup and on network change, background
// clean-IP scans, stall failover and climb-back.
func (o *Orchestrator) runResilienceSupervisor(ctx context.Context) {
	o.ensureDetector()
	sup := resilience.NewSupervisor(orchHost{o}, resilience.DefaultSupervisorConfig(o.isMobile()))
	o.res.mu.Lock()
	o.res.supervisor = sup
	o.res.mu.Unlock()
	sup.Run(ctx)
}

type orchHost struct{ o *Orchestrator }

func (h orchHost) Connected() bool { return h.o.Snapshot().State == model.StateConnected }

func (h orchHost) WantsConnection() bool {
	h.o.res.mu.Lock()
	defer h.o.res.mu.Unlock()
	return h.o.res.want
}

func (h orchHost) HealthCheck(ctx context.Context) error {
	o := h.o
	if o.cfg.DisableHealthCheck || o.cfg.ClashAPIPort <= 0 {
		return nil
	}
	_, err := o.tunnelDelay(ctx, 6*time.Second)
	return err
}

func (h orchHost) Detect(ctx context.Context) resilience.Result { return h.o.DetectFilteringMode(ctx) }

func (h orchHost) Reconnect(ctx context.Context, opt resilience.ReconnectOptions) error {
	o := h.o
	o.res.mu.Lock()
	req := o.res.lastReq
	want := o.res.want
	o.res.override = opt.ModeOverride
	o.res.mu.Unlock()
	if !want {
		return errors.New("user is not connected")
	}
	snap := o.Snapshot()
	if opt.Reason == resilience.ReasonStall && snap.State == model.StateConnected {
		o.mu.RLock()
		active := o.activeNode
		o.mu.RUnlock()
		if active != nil {
			o.res.mu.Lock()
			if o.res.stalledNode == nil {
				o.res.stalledNode = map[string]time.Time{}
			}
			o.res.stalledNode[active.ID] = time.Now().Add(15 * time.Minute)
			o.res.mu.Unlock()
		}
	}
	if opt.Reason != resilience.ReasonClimb {
		// Stop the tunnel so detection and the clean-IP scan see the real network.
		o.stopCores()
		o.mu.Lock()
		o.state = model.StateHealing
		o.mu.Unlock()
		dctx, cancel := context.WithTimeout(ctx, 7*time.Second)
		r := o.DetectFilteringMode(dctx)
		cancel()
		if r.Mode.NeedsCleanIPs() {
			if stale, _ := h.CleanIPsStale(); stale {
				sctx, scancel := context.WithTimeout(ctx, 20*time.Second)
				_, _ = o.scanCleanIPs(sctx)
				scancel()
			}
		}
	} else {
		o.res.mu.Lock()
		o.res.last.DetectedAt = time.Now() // reuse; do not probe through the live tunnel
		o.res.mu.Unlock()
	}
	if req.TunnelMode == "" {
		req.TunnelMode = model.TunnelModeTUN
	}
	if req.EngineMode == "" {
		req.EngineMode = model.EngineModeAuto
	}
	err := o.Connect(ctx, req)
	o.res.mu.Lock()
	stillWanted := o.res.want
	o.res.mu.Unlock()
	if !stillWanted {
		_ = o.Disconnect()
		return errors.New("user disconnected during automatic reconnect")
	}
	return err
}

func (h orchHost) ActiveClass() resilience.TransportClass {
	h.o.mu.RLock()
	defer h.o.mu.RUnlock()
	if h.o.activeNode == nil || h.o.state != model.StateConnected {
		return ""
	}
	return resilience.ClassOf(*h.o.activeNode)
}

func (h orchHost) CleanIPsStale() (bool, bool) {
	ips, _, fresh := h.o.resCache().Get(h.o.NetworkKey())
	return !fresh, len(ips) > 0
}

func (h orchHost) ScanCleanIPs(ctx context.Context) error {
	_, err := h.o.scanCleanIPs(ctx)
	return err
}

func (h orchHost) NetworkFingerprint() string { return h.o.NetworkKey() }

func (h orchHost) BatterySaver() bool {
	h.o.mu.RLock()
	defer h.o.mu.RUnlock()
	return h.o.batterySaver
}
