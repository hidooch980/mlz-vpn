package orchestrator

// Wave 2.4.0 shutdown-protocol glue: anonymous (no-log) mode, the
// shutdown-sidecar attempt order for whitelist/intranet regimes, and
// the DNS/IP leak check. The explicit per-mode plan itself lives in
// pkg/resilience (ShutdownPlan); the kill-switch self-test lives in
// killswitch.go.
//
// MLZ VPN is free; nothing here is gated.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"sync/atomic"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/resilience"
)

// wave240State is embedded (zero value usable) in Orchestrator.
type wave240State struct {
	anonymous atomic.Bool
}

// AnonymousMode reports whether the no-log mode is on.
func (o *Orchestrator) AnonymousMode() bool { return o.wave240.anonymous.Load() }

// SetAnonymousMode turns the full no-log mode on or off.
//
// Turning it on stops every record first, then wipes what was recorded
// before: protocol/server learning, per-endpoint connection history,
// the in-memory health report, usage sessions/totals and the persisted
// active-core config. While it is on, connecting and ranking keep
// working from the probe results already in hand and the operator
// profile defaults, but no learning, history or usage record is created
// in memory or on disk. Turning it off resumes recording from empty
// stores (and restarts usage accounting for a live session).
//
// User configuration is not a log and is kept: personal servers, split
// tunnel choice, DNS-tunnel settings and the signed feed cache stay, or
// the app could not connect at all.
func (o *Orchestrator) SetAnonymousMode(enabled bool) {
	if !enabled {
		o.wave240.anonymous.Store(false)
		o.mu.RLock()
		connected := o.state == model.StateConnected
		var active *model.Node
		if o.activeNode != nil {
			node := *o.activeNode
			active = &node
		}
		o.mu.RUnlock()
		if connected {
			// Resume accounting for the live session from now on; the
			// anonymous part of it stays unrecorded.
			o.startUsageSession(active)
		}
		return
	}
	// Stop recording before wiping, so nothing new lands behind the wipe.
	o.wave240.anonymous.Store(true)
	if o.wave.learning != nil {
		o.wave.learning.Clear()
	}
	o.history.Clear()
	if o.user.usage != nil {
		o.user.usage.Clear()
	}
	o.mu.Lock()
	o.lastDelays = nil
	o.lastHealth = nil
	o.lastProbeUnix = 0
	o.stats.UploadTotal = 0
	o.stats.DownloadTotal = 0
	o.lastIPTest = nil
	o.mu.Unlock()
	o.user.mu.Lock()
	o.user.sessionID = ""
	o.user.sessionStart = time.Time{}
	o.user.sessionUp, o.user.sessionDown = 0, 0
	o.user.sessionNode = ""
	o.user.sessionPersonal = false
	o.user.mu.Unlock()
	if o.cfg.CacheDir != "" {
		_ = os.Remove(filepath.Join(o.cfg.CacheDir, "active-singbox.json"))
	}
}

// recordConnectOutcome folds one connect attempt into history+learning
// unless anonymous mode is on.
func (o *Orchestrator) recordConnectOutcome(node model.Node, ok bool, delayMS int) {
	if o.AnonymousMode() {
		return
	}
	o.history.RecordConnect(node, ok, delayMS)
	o.recordWaveLearning(node, ok)
}

// saveHistory persists the endpoint history unless anonymous mode is on.
func (o *Orchestrator) saveHistory() {
	if o.AnonymousMode() {
		return
	}
	_ = o.history.Save()
}

// shutdownSidecarRank ranks the shutdown transports among the untested
// sidecar candidates for a severe mode; ok=false for ordinary sidecars
// (amneziawg/masque/usque) and for modes where the order is unchanged.
//
// Intranet: the DNS tunnel is the only path that can ride a domestic
// resolver, so dnstt/slipstream lead and conjure follows. Whitelist:
// CDN edges still answer, so conjure (refraction) is tried before the
// very slow DNS tunnel.
func shutdownSidecarRank(engine model.CoreKind, mode resilience.Mode) (int, bool) {
	switch mode {
	case resilience.ModeIntranet:
		switch engine {
		case model.CoreDNSTT:
			return 0, true
		case model.CoreSlipstream:
			return 1, true
		case model.CoreConjure:
			return 2, true
		}
	case resilience.ModeWhitelist:
		switch engine {
		case model.CoreConjure:
			return 0, true
		case model.CoreSlipstream:
			return 1, true
		case model.CoreDNSTT:
			return 2, true
		}
	}
	return 0, false
}

// orderShutdownCandidates moves the shutdown sidecars
// (dnstt/slipstream/conjure) ahead of the ordinary untested sidecars in
// whitelist/intranet mode, stable inside each group. Other modes keep
// the incoming order untouched. No candidate is added or dropped: a
// step without its binary/server still fails closed at start time.
func orderShutdownCandidates(candidates []probe.ProbeResult, mode resilience.Mode) []probe.ProbeResult {
	if mode != resilience.ModeWhitelist && mode != resilience.ModeIntranet {
		return candidates
	}
	out := append([]probe.ProbeResult(nil), candidates...)
	sort.SliceStable(out, func(i, j int) bool {
		ri, oki := shutdownSidecarRank(out[i].Node.Engine, mode)
		rj, okj := shutdownSidecarRank(out[j].Node.Engine, mode)
		if oki != okj {
			return oki // shutdown sidecars first
		}
		return ri < rj
	})
	return out
}

// LeakCheckResult is the honest DNS/IP leak report. OK is true only
// when both the exit IP and an encrypted-DNS answer were actually
// measured through the tunnel; anything unmeasured is false with a
// Persian explanation, never a guessed pass.
type LeakCheckResult struct {
	OK            bool   `json:"ok"`
	Connected     bool   `json:"connected"`
	ExitIP        string `json:"exit_ip,omitempty"`
	DNSOK         bool   `json:"dns_ok"`
	DNSDetailFA   string `json:"dns_detail_fa"`
	IPDetailFA    string `json:"ip_detail_fa"`
	CheckedAtUnix int64  `json:"checked_at_unix"`
	ErrorFA       string `json:"error_fa,omitempty"`
}

// Test seams for LeakCheck; nil means the real tunnel measurements.
var (
	leakExitIPFn = probe.RunIPHealthCheck
	leakDNSFn    = checkEncryptedDNSViaProxy
)

// LeakCheck measures the exit IP and an encrypted-DNS (DoH) answer
// through the live tunnel's local mixed proxy. It refuses honestly
// while disconnected (a direct measurement would describe the real
// connection, not a leak), and it does not claim more than it measured:
// a DoH answer through the tunnel proves encrypted DNS works on the
// tunnel path; it cannot by itself prove no app bypasses the tunnel.
func (o *Orchestrator) LeakCheck(ctx context.Context) LeakCheckResult {
	res := LeakCheckResult{CheckedAtUnix: time.Now().Unix()}
	o.mu.RLock()
	connected := o.state == model.StateConnected
	port := o.cfg.LocalMixedPort
	o.mu.RUnlock()
	res.Connected = connected
	if !connected {
		res.ErrorFA = "بررسی نشت از مسیر تونل انجام می‌شود؛ اول وصل شوید و بعد بررسی کنید. بدون اتصال، نتیجه‌ای جعل نمی‌شود."
		res.IPDetailFA = "IP خروجی سنجیده نشد چون اتصالی برقرار نیست."
		res.DNSDetailFA = "DNS سنجیده نشد چون اتصالی برقرار نیست."
		return res
	}
	if port <= 0 {
		res.ErrorFA = "پروکسی محلی تونل در دسترس نیست؛ نشت قابل سنجش نیست."
		res.IPDetailFA = "IP خروجی از مسیر تونل قابل سنجش نبود."
		res.DNSDetailFA = "پاسخ DNS رمزنگاری‌شده قابل سنجش نبود."
		return res
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	ipOK := false
	info, err := leakExitIPFn(ctx, port)
	switch {
	case err != nil:
		res.ErrorFA = "سنجش IP خروجی از مسیر تونل ناموفق بود: " + trimConnectionError(err.Error())
		res.IPDetailFA = "IP خروجی از مسیر تونل به دست نیامد؛ سالم بودن خروج تأیید نمی‌شود."
	case net.ParseIP(info.PublicIP) == nil:
		res.ErrorFA = "پاسخ سنجش IP خروجی معتبر نبود."
		res.IPDetailFA = "IP خروجی معتبر از مسیر تونل به دست نیامد؛ سالم بودن خروج تأیید نمی‌شود."
	case info.CountryCode == "IR":
		// An Iranian exit while connected usually means traffic is not
		// leaving the country (leak or a domestic server). Say so
		// instead of calling it clean.
		res.ExitIP = info.PublicIP
		res.IPDetailFA = fmt.Sprintf("IP خروجی تونل %s (ایران) است؛ اگر سرور خارجی انتخاب کرده‌اید، این نشانهٔ نشت یا خروج از داخل کشور است. اگر عمداً سرور داخلی دارید، این هشدار را نادیده بگیرید.", info.PublicIP)
	default:
		res.ExitIP = info.PublicIP
		ipOK = true
		detail := fmt.Sprintf("IP خروجی از مسیر تونل سنجیده شد: %s", info.PublicIP)
		if info.CountryName != "" {
			detail += " (" + info.CountryName + ")"
		}
		res.IPDetailFA = detail + "؛ IP واقعی شما در این سنجش دیده نشد."
	}

	dnsOK, dnsDetail := leakDNSFn(ctx, port)
	res.DNSOK = dnsOK
	res.DNSDetailFA = dnsDetail
	if !dnsOK && res.ErrorFA == "" {
		res.ErrorFA = "پاسخ DNS رمزنگاری‌شده از مسیر تونل دریافت نشد؛ سلامت DNS تأیید نمی‌شود."
	}
	res.OK = ipOK && dnsOK
	return res
}

// checkEncryptedDNSViaProxy sends one DoH query through the tunnel's
// local mixed proxy and reports whether a valid answer came back. Any
// failure is reported as not-OK with the reason; nothing is assumed.
func checkEncryptedDNSViaProxy(ctx context.Context, proxyPort int) (bool, string) {
	proxyURL, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", proxyPort))
	if err != nil {
		return false, "پروکسی محلی تونل معتبر نیست؛ DNS رمزنگاری‌شده سنجیده نشد."
	}
	client := &http.Client{
		Timeout:   8 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL), DisableKeepAlives: true},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://cloudflare-dns.com/dns-query?name=example.com&type=A", nil)
	if err != nil {
		return false, "ساخت پرس‌وجوی DNS رمزنگاری‌شده ناموفق بود؛ سلامت DNS تأیید نمی‌شود."
	}
	req.Header.Set("Accept", "application/dns-json")
	resp, err := client.Do(req)
	if err != nil {
		return false, "پرس‌وجوی DNS رمزنگاری‌شده (DoH) از مسیر تونل پاسخ نداد؛ سلامت DNS تأیید نمی‌شود."
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("سرور DNS رمزنگاری‌شده از مسیر تونل پاسخ HTTP %d داد؛ سلامت DNS تأیید نمی‌شود.", resp.StatusCode)
	}
	var payload struct {
		Status int `json:"Status"`
		Answer []struct {
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&payload); err != nil {
		return false, "پاسخ DNS رمزنگاری‌شده خوانا نبود؛ سلامت DNS تأیید نمی‌شود."
	}
	if payload.Status != 0 || len(payload.Answer) == 0 || payload.Answer[0].Data == "" {
		return false, "پاسخ DNS رمزنگاری‌شده از مسیر تونل رکورد معتبری نداشت؛ سلامت DNS تأیید نمی‌شود."
	}
	return true, "پاسخ DNS رمزنگاری‌شده (DoH) از مسیر تونل دریافت شد؛ پرس‌وجوهای DNS داخل تونل رمزنگاری‌شده‌اند. این سنجش به‌تنهایی ثابت نمی‌کند هیچ برنامه‌ای خارج از تونل DNS نمی‌زند."
}
