package orchestrator

import (
	"context"
	"runtime"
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

func (o *Orchestrator) watchCore(ctx context.Context, live coreLiveness, interval time.Duration, maxMisses int) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	misses := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if live.SingBoxRunning() {
				misses = 0
				continue
			}
			misses++
			if misses >= maxMisses {
				o.engageLockdown(ctx)
				return
			}
		}
	}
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
