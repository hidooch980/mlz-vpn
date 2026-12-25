package orchestrator

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// coreLiveness is implemented by desktop runners that can report whether the
// TUN-owning sing-box process is still alive.
type coreLiveness interface {
	SingBoxRunning() bool
}

// killSwitchPollInterval and killSwitchMisses control how fast an unexpected
// sing-box exit is detected (2 consecutive misses ≈ 2s). Vars for tests.
var (
	killSwitchPollInterval = time.Second
	killSwitchMisses       = 2
)

const lockdownMessageFA = "اتصال به‌طور غیرمنتظره قطع شد و «قطع‌کن اضطراری» (Kill Switch) فعال است: تا زمانی که دوباره وصل شوید یا «قطع اتصال» را بزنید، اینترنت (به‌جز شبکهٔ محلی) مسدود می‌ماند تا IP واقعی شما نشت نکند."

const lockdownFailedMessageFA = "اتصال به‌طور غیرمنتظره قطع شد و فعال‌سازی «قطع‌کن اضطراری» ناموفق بود؛ ترافیک ممکن است بدون VPN عبور کند. دوباره وصل شوید."

// killSwitchSupported reports whether the desktop kill switch can run for the
// current session. Android relies on the system "Always-on VPN / Block
// connections without VPN" setting instead.
func (o *Orchestrator) killSwitchSupported() bool {
	if runtime.GOOS == "android" || o.cfg.AndroidLibDir != "" {
		return false
	}
	_, ok := o.runner.(coreLiveness)
	return ok
}

// armKillSwitch starts the core watchdog after a successful TUN connect when
// the kill switch is enabled. Callers must not hold o.mu or o.ksMu.
func (o *Orchestrator) armKillSwitch() {
	o.ksMu.Lock()
	defer o.ksMu.Unlock()
	o.disarmKillSwitchLocked()

	o.mu.RLock()
	enabled := o.killSwitch && o.tunnelMode == model.TunnelModeTUN && o.state == model.StateConnected
	o.mu.RUnlock()
	if !enabled || !o.killSwitchSupported() {
		return
	}
	live := o.runner.(coreLiveness)
	ctx, cancel := context.WithCancel(context.Background())
	o.killSwitchCancel = cancel
	go o.watchCore(ctx, live, killSwitchPollInterval, killSwitchMisses)
}

// disarmKillSwitchLocked stops the watchdog. Caller holds o.ksMu.
func (o *Orchestrator) disarmKillSwitchLocked() {
	if o.killSwitchCancel != nil {
		o.killSwitchCancel()
		o.killSwitchCancel = nil
	}
}

// releaseLockdownLocked stops the watchdog and, if the lockdown core is
// running, stops it. Caller holds o.ksMu.
func (o *Orchestrator) releaseLockdownLocked() {
	o.disarmKillSwitchLocked()
	o.mu.Lock()
	active := o.lockdownActive
	o.lockdownActive = false
	o.mu.Unlock()
	if active && o.runner != nil {
		_ = o.runner.StopSingBox()
	}
}

// coreWatchdog is the pure core-death detection logic: lockdown engages
// only after maxMisses consecutive dead observations, and any live
// observation resets the count, so one flaky poll never locks the user
// out. Extracted so the self-test can verify the exact logic watchCore
// runs, without touching the user's connection.
type coreWatchdog struct {
	misses    int
	maxMisses int
}

// observe folds one liveness sample; it returns true when the core is
// considered dead and lockdown must engage.
func (w *coreWatchdog) observe(alive bool) bool {
	if alive {
		w.misses = 0
		return false
	}
	w.misses++
	return w.misses >= w.maxMisses
}

func (o *Orchestrator) watchCore(ctx context.Context, live coreLiveness, interval time.Duration, maxMisses int) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	watchdog := coreWatchdog{maxMisses: maxMisses}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if watchdog.observe(live.SingBoxRunning()) {
				o.engageLockdown(ctx)
				return
			}
		}
	}
}

// KillSwitchSelfTestResult is the provable kill-switch check (wave
// 2.4.0). OK means the block-all config generation and the core-death
// detection logic both verified; Supported says whether lockdown can
// actually engage on this platform/session. The two are separate so an
// unsupported platform is reported honestly instead of as a pass.
type KillSwitchSelfTestResult struct {
	OK        bool   `json:"ok"`
	Supported bool   `json:"supported"`
	DetailFA  string `json:"detail_fa"`
}

// KillSwitchSelfTest verifies the kill switch without disconnecting the
// user: it generates the block-all lockdown config and checks its
// invariants (dual-stack TUN with strict_route, private/LAN direct,
// unconditional reject, no proxy outbound to leak through), and it runs
// the core-death watchdog logic over simulated liveness sequences. It
// never starts or stops a core, so a passing test proves the mechanism
// is armed correctly — not that a real lockdown has happened.
func (o *Orchestrator) KillSwitchSelfTest() KillSwitchSelfTestResult {
	supported := o.killSwitchSupported()
	cfgOK, cfgDetail := verifyLockdownConfig()
	logicOK := verifyCoreWatchdog()
	ok := cfgOK && logicOK
	var detail string
	switch {
	case !cfgOK:
		detail = "خودآزمایی قطع‌کن اضطراری ناموفق بود: " + cfgDetail
	case !logicOK:
		detail = "خودآزمایی قطع‌کن اضطراری ناموفق بود: منطق تشخیص مرگ هسته درست کار نکرد."
	case !supported && (runtime.GOOS == "android" || o.cfg.AndroidLibDir != ""):
		detail = "کانفیگ block-all و منطق تشخیص مرگ هسته راستی‌آزمایی شد، اما روی اندروید قطع‌کن اضطراری داخلی SHAH پشتیبانی نمی‌شود؛ از تنظیم سیستمی «Always-on VPN / Block connections without VPN» استفاده کنید. اینترنت شما در این آزمون قطع نشد."
	case !supported:
		detail = "کانفیگ block-all و منطق تشخیص مرگ هسته راستی‌آزمایی شد، اما این نشست امکان پایش زندهٔ هسته را ندارد و lockdown واقعی روی آن پشتیبانی نمی‌شود. اینترنت شما در این آزمون قطع نشد."
	default:
		detail = "خودآزمایی قطع‌کن اضطراری موفق بود: کانفیگ block-all (TUN با strict_route، فقط شبکهٔ محلی آزاد، بقیه reject) و تشخیص مرگ هسته پس از دو مشاهدهٔ پیاپی راستی‌آزمایی شد. اینترنت شما در این آزمون قطع نشد؛ lockdown واقعی هنگام مرگ هسته در حالت TUN با قطع‌کن روشن فعال می‌شود."
	}
	return KillSwitchSelfTestResult{OK: ok, Supported: supported, DetailFA: detail}
}

// verifyLockdownConfig generates the lockdown config and checks the
// invariants that make it block-all.
func verifyLockdownConfig() (bool, string) {
	raw, err := cores.BuildSingBoxLockdownConfig(0)
	if err != nil {
		return false, "تولید کانفیگ block-all ناموفق بود."
	}
	var cfg struct {
		Inbounds []struct {
			Type        string   `json:"type"`
			Address     []string `json:"address"`
			AutoRoute   bool     `json:"auto_route"`
			StrictRoute bool     `json:"strict_route"`
		} `json:"inbounds"`
		Outbounds []struct {
			Type string `json:"type"`
			Tag  string `json:"tag"`
		} `json:"outbounds"`
		Route struct {
			Rules []struct {
				IPIsPrivate bool   `json:"ip_is_private"`
				Outbound    string `json:"outbound"`
				Action      string `json:"action"`
			} `json:"rules"`
		} `json:"route"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return false, "کانفیگ block-all خوانا نبود."
	}
	tunOK := false
	for _, in := range cfg.Inbounds {
		if in.Type != "tun" || !in.AutoRoute || !in.StrictRoute {
			continue
		}
		v4, v6 := false, false
		for _, addr := range in.Address {
			if strings.Contains(addr, ":") {
				v6 = true
			} else if strings.Contains(addr, ".") {
				v4 = true
			}
		}
		tunOK = v4 && v6
	}
	if !tunOK {
		return false, "ورودی TUN دوپشته‌ای با strict_route در کانفیگ block-all نیست."
	}
	for _, ob := range cfg.Outbounds {
		if ob.Type != "direct" {
			return false, "در کانفیگ block-all خروجی غیرمستقیم وجود دارد و امکان نشت هست."
		}
	}
	privateDirect, rejectAt := -1, -1
	for i, rule := range cfg.Route.Rules {
		if rule.IPIsPrivate && rule.Outbound == "direct" && privateDirect < 0 {
			privateDirect = i
		}
		if rule.Action == "reject" && rejectAt < 0 {
			rejectAt = i
		}
	}
	if rejectAt < 0 {
		return false, "قانون reject سراسری در کانفیگ block-all نیست."
	}
	if privateDirect < 0 || privateDirect > rejectAt {
		return false, "استثنای شبکهٔ محلی پیش از قانون reject در کانفیگ block-all نیست."
	}
	return true, ""
}

// verifyCoreWatchdog runs the death-detection logic over simulated
// sequences: a single dead sample must not lock down, a live sample
// resets the count, and consecutive dead samples must trigger.
func verifyCoreWatchdog() bool {
	w := coreWatchdog{maxMisses: killSwitchMisses}
	if killSwitchMisses <= 1 {
		return !w.observe(true) && w.observe(false)
	}
	// Alive, one miss, alive again, one miss: never triggers, and the
	// live sample reset the count (otherwise two misses would trigger).
	for _, alive := range []bool{true, false, true, false} {
		if w.observe(alive) {
			return false
		}
	}
	// killSwitchMisses-1 more consecutive misses reach the limit; only
	// the last one may trigger.
	for i := 1; i < killSwitchMisses; i++ {
		triggered := w.observe(false)
		if triggered != (i == killSwitchMisses-1) {
			return false
		}
	}
	return true
}

// engageLockdown replaces the dead TUN core with the block-all lockdown core.
func (o *Orchestrator) engageLockdown(ctx context.Context) {
	o.ksMu.Lock()
	defer o.ksMu.Unlock()
	if ctx.Err() != nil {
		// Disconnect/Connect disarmed the watchdog concurrently.
		return
	}
	o.killSwitchCancel = nil

	o.mu.Lock()
	if o.telemetryCancel != nil {
		o.telemetryCancel()
		o.telemetryCancel = nil
	}
	o.mu.Unlock()

	_ = o.runner.StopXray()
	o.sidecars.StopAll()
	err := error(nil)
	cfg, buildErr := cores.BuildSingBoxLockdownConfig(0)
	if buildErr != nil {
		err = buildErr
	} else {
		err = o.runner.StartSingBox(context.Background(), cfg)
	}

	o.mu.Lock()
	o.state = model.StateError
	o.activeNode = nil
	o.stats.UploadBPS = 0
	o.stats.DownloadBPS = 0
	o.lockdownActive = err == nil
	if err == nil {
		o.errorMsgFA = lockdownMessageFA
	} else {
		o.errorMsgFA = lockdownFailedMessageFA
	}
	o.mu.Unlock()
}
