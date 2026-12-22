package orchestrator

// Wave 2.2.0 connection-quality glue: per-operator profiles with on-device
// learning, and the in-app real speed test through the live tunnel.
//
// Operator profiles are starting defaults for each Iranian carrier; the
// per-operator/per-server learning recorded on this device from real
// connect outcomes overrides them as samples accumulate. Nothing learned
// here ever leaves the device.

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/resilience"
)

// operatorInfo resolves the current operator hint to its canonical form
// and starting profile.
func (o *Orchestrator) operatorInfo() (resilience.Operator, resilience.OperatorProfile) {
	op := resilience.NormalizeOperator(o.operatorHint())
	return op, resilience.ProfileForOperator(op.ID)
}

// operatorSnapshotFields feeds the wave 2.2.0 snapshot fields: which
// operator was detected, what its profile does, and which protocol family
// this device has actually learned works here (empty until proven).
func (o *Orchestrator) operatorSnapshotFields() (id, titleFA, profileFA, learnedBestFA string) {
	op, profile := o.operatorInfo()
	id, titleFA, profileFA = op.ID, op.TitleFA, profile.SummaryFA
	if o.wave.learning != nil {
		if family, ok := o.wave.learning.BestFamily(op.ID, o.NetworkKey()); ok {
			learnedBestFA = familyTitleFA(family)
		}
	}
	return id, titleFA, profileFA, learnedBestFA
}

// familyTitleFA renders a protocol family key for the UI.
func familyTitleFA(family string) string {
	switch family {
	case "reality":
		return "Reality"
	case "tls":
		return "TLS"
	case "shadowtls":
		return "ShadowTLS"
	case "anytls":
		return "AnyTLS"
	case "hysteria2":
		return "Hysteria2"
	case "tuic":
		return "TUIC"
	case "shadowsocks":
		return "Shadowsocks"
	case "vmess":
		return "VMess"
	case "trojan":
		return "Trojan"
	case "xhttp":
		return "XHTTP"
	case "wireguard":
		return "WireGuard"
	default:
		return family
	}
}

// waveNodeBonus returns the learned per-server bonus for the candidates on
// this operator/network, keyed by probe.NodeKey for Prioritize.
func (o *Orchestrator) waveNodeBonus(nodes []model.Node) map[string]float64 {
	if o.wave.learning == nil || len(nodes) == 0 {
		return nil
	}
	op, _ := o.operatorInfo()
	key := o.NetworkKey()
	out := make(map[string]float64, len(nodes))
	for _, n := range nodes {
		if bonus := o.wave.learning.NodeBonus(op.ID, key, probe.NodeKey(n)); bonus != 0 {
			out[probe.NodeKey(n)] = bonus
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// SpeedTestReport is the wave 2.2.0 in-app speed test result: the measured
// values plus which server carried them. Unmeasured parts stay flagged
// unmeasured; no number is ever invented.
type SpeedTestReport struct {
	probe.SpeedTestResult
	ServerName string `json:"server_name,omitempty"`
}

// RunSpeedTest measures download/upload/ping/jitter through the live
// tunnel's local mixed proxy and records the real throughput against the
// active server's quality, so later ranking leans on measured speed, not
// only delay. It refuses honestly when not connected: a direct-connection
// number would not describe the tunnel.
func (o *Orchestrator) RunSpeedTest(ctx context.Context) SpeedTestReport {
	o.mu.RLock()
	connected := o.state == model.StateConnected
	port := o.cfg.LocalMixedPort
	var active *model.Node
	if o.activeNode != nil {
		node := *o.activeNode
		active = &node
	}
	o.mu.RUnlock()
	if !connected || active == nil {
		return SpeedTestReport{SpeedTestResult: probe.SpeedTestResult{
			OK:             false,
			MeasuredAtUnix: time.Now().Unix(),
			ErrorFA:        "تست سرعت از مسیر تونل انجام می‌شود؛ اول وصل شوید و بعد تست بگیرید.",
		}}
	}
	proxyURL, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
	if err != nil {
		return SpeedTestReport{SpeedTestResult: probe.SpeedTestResult{
			OK:             false,
			MeasuredAtUnix: time.Now().Unix(),
			ErrorFA:        "پروکسی محلی تونل در دسترس نیست؛ اتصال را بررسی کنید.",
		}, ServerName: active.Name}
	}
	client := &http.Client{Transport: &http.Transport{
		Proxy:               http.ProxyURL(proxyURL),
		DisableKeepAlives:   false,
		MaxIdleConnsPerHost: 4,
	}}
	result := probe.RunSpeedTest(ctx, client, probe.SpeedTestOptions{}, nil)
	report := SpeedTestReport{SpeedTestResult: result, ServerName: active.Name}
	if result.OK {
		o.recordSpeedTestQuality(*active, result)
	}
	return report
}

// recordSpeedTestQuality folds a real speed test into the active server's
// measured quality and the live delay shown in the UI.
func (o *Orchestrator) recordSpeedTestQuality(node model.Node, result probe.SpeedTestResult) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.AnonymousMode() { // wave 2.4.0: live delay only, no health record
		if result.PingMeasured {
			o.stats.RealDelayMS = int(result.PingMS + 0.5)
		}
		return
	}
	if o.lastHealth == nil {
		o.lastHealth = map[string]probe.NodeHealth{}
	}
	key := probe.NodeKey(node)
	health := o.lastHealth[key]
	if result.DownloadMeasured {
		health.Quality.ThroughputMbps = result.DownloadMbps
	}
	if result.PingMeasured {
		health.DelayMS = int(result.PingMS + 0.5)
		health.Quality.JitterMS = result.JitterMS
		o.stats.RealDelayMS = int(result.PingMS + 0.5)
	}
	health.Quality.Successes++
	health.Quality.Attempts++
	health.Quality.TestedAt = time.Unix(result.MeasuredAtUnix, 0)
	health.TestedAt = health.Quality.TestedAt
	o.lastHealth[key] = health
	if result.MeasuredAtUnix > o.lastProbeUnix {
		o.lastProbeUnix = result.MeasuredAtUnix
	}
}
