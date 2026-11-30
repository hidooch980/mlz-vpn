package mobile

// gomobile bindings for shutdown resilience (feat/shutdown-resilience). All of
// it runs automatically inside the engine; these are optional diagnostics.

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/diagnostics"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/resilience"
)

func notifyResilienceNetworkChanged() {
	mu.Lock()
	o := orch
	mu.Unlock()
	if o != nil {
		o.NotifyNetworkChanged()
	}
}

// appendOfflineFilteringStep adds the filtering-mode step when diagnostics run
// before the VPN service (and therefore the orchestrator) exists.
func appendOfflineFilteringStep(ctx context.Context, report *model.DiagnosticsReport) {
	live := diagnostics.NewLiveProber()
	lp := resilience.NewLiveProbes()
	lp.UDPDelegate = live.TestUDPReachable
	lp.PoisonDelegate = live.CheckDNSPoisoned
	lp.DomesticDelegate = live.TestIranDirect
	r := resilience.NewDetector(lp).Detect(ctx)
	report.Steps = append(report.Steps, model.DiagnosticStep{
		ID: "filtering_mode", TitleFA: "تشخیص نوع فیلترینگ/قطعی: " + r.TitleFA,
		Status: "info", Severity: "info", DetailFA: r.AdviceFA,
	})
	diagnostics.Recalculate(report)
}

// FilteringStatus returns detection, supervisor and clean-IP state as JSON.
func FilteringStatus() string {
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return `{"error":"engine not initialized"}`
	}
	b, _ := json.Marshal(o.FilteringStatus())
	return string(b)
}

// DetectFilteringMode runs filtering-mode detection now and returns JSON.
func DetectFilteringMode() string {
	mu.Lock()
	o := orch
	mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var r resilience.Result
	if o == nil {
		r = resilience.NewDetector(nil).Detect(ctx)
	} else {
		r = o.DetectFilteringMode(ctx)
	}
	b, _ := json.Marshal(r)
	return string(b)
}

// RunCleanIPScan runs a bounded (mobile-sized) Cloudflare clean-IP scan.
func RunCleanIPScan() string {
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return `{"error":"engine not initialized"}`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	rep, err := o.RunCleanIPScan(ctx)
	out := map[string]any{"report": rep}
	if err != nil {
		out["error"] = err.Error()
	}
	b, _ := json.Marshal(out)
	return string(b)
}
