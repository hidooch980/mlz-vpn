// Package probe implements true end-to-end Real Delay testing (HTTP 204 over active proxy),
// bounded concurrent worker pools, smart server scoring, and clickable IP health verification.
package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/parser"
)

const (
	MaxProbeConcurrency = 6
	DefaultProbeURL     = "https://www.gstatic.com/generate_204"
	FallbackProbeURL    = "https://cp.cloudflare.com/generate_204"
	ProbeTimeout        = 4 * time.Second
)

// NodeDialer measures real end-to-end latency through a candidate proxy node.
type NodeDialer interface {
	ProbeGenerate204(ctx context.Context, node model.Node, probeURL string) (realDelayMS int, err error)
}

// DirectDialer measures HTTP 204 latency directly (used for diagnostics and tests).
type DirectDialer struct{}

func (DirectDialer) ProbeGenerate204(ctx context.Context, _ model.Node, probeURL string) (int, error) {
	if probeURL == "" {
		probeURL = DefaultProbeURL
	}
	client := &http.Client{Timeout: ProbeTimeout}
	// Warmup request absorbs TLS/DNS setup; second request measures steady RTT.
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
		if err != nil {
			return 0, err
		}
		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
			return 0, fmt.Errorf("unexpected status %d", resp.StatusCode)
		}
		if attempt == 1 {
			return int(time.Since(start).Milliseconds()), nil
		}
	}
	return 0, nil
}

// ProbeResult captures a measured node's real delay and computed smart score.
type ProbeResult struct {
	Node        model.Node
	RealDelayMS int
	SuccessRate float64
	FinalScore  float64
	Err         error
	// Quality is the measured throughput/stability sample (wave 1.1.0);
	// zero means unmeasured and scores neutrally in Prioritize.
	Quality QualitySample
	// TestedAt is when this node's delay was last measured (health report).
	TestedAt time.Time
}

// RankNodes tests candidate nodes using a bounded worker pool (<= 6 concurrent probes)
// and orders reachable nodes with Prioritize (no history, neutral network
// conditions). The orchestrator calls ProbeNodes and Prioritize directly so it
// can feed in connection history and measured network conditions.
func RankNodes(ctx context.Context, nodes []model.Node, mode model.EngineMode, country model.CountryPreference, dialer NodeDialer) []ProbeResult {
	return PreferVerifiedTLS(Prioritize(ProbeNodes(ctx, nodes, mode, country, dialer), PriorityInput{
		Mode:        mode,
		AutoCountry: country.Auto || country.Code == "",
	}))
}

// ProbeNodes measures every candidate (after mode/country filtering) with a
// bounded worker pool and returns all results in candidate order, including
// failures (Err != nil), so callers can learn from what did not answer.
func ProbeNodes(ctx context.Context, nodes []model.Node, mode model.EngineMode, country model.CountryPreference, dialer NodeDialer) []ProbeResult {
	candidates := filterCandidates(nodes, mode, country)
	if len(candidates) == 0 {
		return nil
	}

	sem := make(chan struct{}, MaxProbeConcurrency)
	results := make([]ProbeResult, len(candidates))
	var wg sync.WaitGroup

	for i, n := range candidates {
		wg.Add(1)
		go func(idx int, node model.Node) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = ProbeResult{Node: node, Err: ctx.Err()}
				return
			}

			probeCtx, cancel := context.WithTimeout(ctx, ProbeTimeout)
			defer cancel()

			ms, err := dialer.ProbeGenerate204(probeCtx, node, DefaultProbeURL)
			if err != nil {
				ms, err = dialer.ProbeGenerate204(probeCtx, node, FallbackProbeURL)
			}
			if err == nil && ms <= 0 {
				err = errors.New("no delay measured")
			}
			if err != nil {
				results[idx] = ProbeResult{Node: node, Err: err, TestedAt: time.Now()}
				return
			}
			node.RealDelay = ms
			results[idx] = ProbeResult{Node: node, RealDelayMS: ms, SuccessRate: 1.0, TestedAt: time.Now()}
		}(i, n)
	}
	wg.Wait()
	return results
}

// PreferVerifiedTLS drops healthy nodes that disable TLS certificate
// verification whenever at least one verified node is healthy. Insecure nodes
// are only returned (still sorted by score) as a last resort when nothing
// else is reachable.
func PreferVerifiedTLS(sorted []ProbeResult) []ProbeResult {
	secure := make([]ProbeResult, 0, len(sorted))
	for _, r := range sorted {
		if !parser.IsInsecureTLS(r.Node) {
			secure = append(secure, r)
		}
	}
	if len(secure) > 0 {
		return secure
	}
	return sorted
}

// filterCandidates applies the engine-mode filter and the manual country
// preference. Most public feed entries carry no region, so a manual country
// that matches no candidate falls back to every candidate (Auto behaviour)
// instead of leaving zero servers and failing the connection.
func filterCandidates(nodes []model.Node, mode model.EngineMode, country model.CountryPreference) []model.Node {
	byMode := filterByEngineMode(nodes, mode)
	if country.Auto || country.Code == "" {
		return byMode
	}
	byCountry := make([]model.Node, 0, len(byMode))
	unknown := strings.EqualFold(country.Code, UnknownCountryCode)
	for _, n := range byMode {
		if (unknown && FlagEmoji(n.Region) == "") || strings.EqualFold(n.Region, country.Code) {
			byCountry = append(byCountry, n)
		}
	}
	if len(byCountry) == 0 {
		return byMode
	}
	return byCountry
}

func filterByEngineMode(nodes []model.Node, mode model.EngineMode) []model.Node {
	filtered := make([]model.Node, 0, len(nodes))
	for _, n := range nodes {
		if mode == model.EngineModeXrayAntiDPI && n.Engine != model.CoreXray {
			if n.Protocol != "vless" && n.Protocol != "trojan" {
				continue
			}
		}
		filtered = append(filtered, n)
	}
	return filtered
}

// RunIPHealthCheck executes the user-triggered check when clicking the IP rectangle.
func RunIPHealthCheck(ctx context.Context, proxyHTTPPort int) (model.IPTestResult, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	if proxyHTTPPort > 0 {
		proxyURL, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", proxyHTTPPort))
		if err != nil {
			return model.IPTestResult{}, err
		}
		client.Transport = &http.Transport{Proxy: http.ProxyURL(proxyURL)}
	}

	info, fetchDuration, err := fetchPublicIPInfo(ctx, client)
	if err != nil {
		return model.IPTestResult{}, err
	}

	delayMS := int(fetchDuration.Milliseconds())
	iranOK := checkIranDirect(ctx)

	return model.IPTestResult{
		PublicIP:     info.IP,
		CountryCode:  info.Country,
		CountryName:  CountryNameFA(info.Country),
		RealDelayMS:  delayMS,
		DNSProtected: proxyHTTPPort > 0,
		IranDirectOK: iranOK,
		TestedAt:     time.Now().Unix(),
	}, nil
}

func fetchPublicIPInfo(ctx context.Context, client *http.Client) (struct {
	IP      string
	Country string
}, time.Duration, error) {
	type result = struct {
		IP      string
		Country string
	}
	var lastErr error
	// Cloudflare's trace endpoint is reachable from many Iranian ISPs where the
	// JSON geo-IP APIs are blocked. Try it first, keeping the JSON services as a
	// fallback for networks that block Cloudflare.
	for _, endpoint := range []string{
		"https://www.cloudflare.com/cdn-cgi/trace",
		"https://1.1.1.1/cdn-cgi/trace",
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "MLZ-VPN/1.0")
		requestStart := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("IP trace endpoint %s returned HTTP %d", endpoint, resp.StatusCode)
			continue
		}
		var ip, country string
		for _, line := range strings.Split(string(body), "\n") {
			key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
			if !ok {
				continue
			}
			switch key {
			case "ip":
				ip = strings.TrimSpace(value)
			case "loc":
				country = strings.ToUpper(strings.TrimSpace(value))
			}
		}
		if ip != "" {
			return result{IP: ip, Country: country}, time.Since(requestStart), nil
		}
	}

	// Several independent JSON endpoints are tried because ipinfo.io and ipify
	// are intermittently blocked from Iranian ISPs and from some exit nodes.
	endpoints := []string{
		"https://ipwho.is/",
		"https://api.myip.com",
		"https://ipapi.co/json/",
		"https://ipinfo.io/json",
		"https://api.ipify.org?format=json",
		"https://ifconfig.me/all.json",
	}
	for _, endpoint := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "MLZ-VPN/1.0")
		requestStart := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("IP endpoint %s returned HTTP %d", endpoint, resp.StatusCode)
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal(body, &raw); err != nil {
			lastErr = err
			continue
		}
		out := result{}
		for _, key := range []string{"ip", "ip_addr", "query"} {
			if value, ok := raw[key].(string); ok && strings.TrimSpace(value) != "" {
				out.IP = strings.TrimSpace(value)
				break
			}
		}
		for _, key := range []string{"country_code", "cc", "country"} {
			if value, ok := raw[key].(string); ok {
				candidate := strings.ToUpper(strings.TrimSpace(value))
				if len(candidate) == 2 {
					out.Country = candidate
					break
				}
			}
		}
		if out.IP != "" {
			return out, time.Since(requestStart), nil
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no public IP endpoint returned a usable response")
	}
	return result{}, 0, lastErr
}

func checkIranDirect(ctx context.Context) bool {
	directClient := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://dns.shecan.ir", nil)
	if err != nil {
		return false
	}
	resp, err := directClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < 500
}

// CountryNameFA maps common ISO codes to Persian display names.
func CountryNameFA(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "DE":
		return "آلمان"
	case "NL":
		return "هلند"
	case "FI":
		return "فنلاند"
	case "FR":
		return "فرانسه"
	case "CH":
		return "سوئیس"
	case "GB":
		return "انگلیس"
	case "US":
		return "آمریکا"
	case "TR":
		return "ترکیه"
	case "AE":
		return "امارات"
	case "IR":
		return "ایران"
	case "IT":
		return "ایتالیا"
	case "ES":
		return "اسپانیا"
	case "SE":
		return "سوئد"
	case "NO":
		return "نروژ"
	case "DK":
		return "دانمارک"
	case "AT":
		return "اتریش"
	case "BE":
		return "بلژیک"
	case "PL":
		return "لهستان"
	case "CZ":
		return "چک"
	case "RO":
		return "رومانی"
	case "RU":
		return "روسیه"
	case "UA":
		return "اوکراین"
	case "CA":
		return "کانادا"
	case "AU":
		return "استرالیا"
	case "JP":
		return "ژاپن"
	case "KR":
		return "کره جنوبی"
	case "SG":
		return "سنگاپور"
	case "HK":
		return "هنگ‌کنگ"
	case "IN":
		return "هند"
	case "BR":
		return "برزیل"
	case "ZA":
		return "آفریقای جنوبی"
	case "QA":
		return "قطر"
	case "SA":
		return "عربستان"
	case "IL":
		return "اسرائیل"
	case "CN":
		return "چین"
	case "TW":
		return "تایوان"
	case "MY":
		return "مالزی"
	case "ID":
		return "اندونزی"
	case "TH":
		return "تایلند"
	case "VN":
		return "ویتنام"
	case "PH":
		return "فیلیپین"
	case "NZ":
		return "نیوزیلند"
	case "MX":
		return "مکزیک"
	case "AR":
		return "آرژانتین"
	case "CL":
		return "شیلی"
	case "CO":
		return "کلمبیا"
	case "PE":
		return "پرو"
	case "HU":
		return "مجارستان"
	case "BG":
		return "بلغارستان"
	case "GR":
		return "یونان"
	case "PT":
		return "پرتغال"
	case "IE":
		return "ایرلند"
	case "IS":
		return "ایسلند"
	case "LU":
		return "لوکزامبورگ"
	case "SK":
		return "اسلواکی"
	case "SI":
		return "اسلوونی"
	case "HR":
		return "کرواسی"
	case "RS":
		return "صربستان"
	case "BA":
		return "بوسنی"
	case "MK":
		return "مقدونیه"
	case "AL":
		return "آلبانی"
	case "MD":
		return "مولداوی"
	case "BY":
		return "بلاروس"
	case "KZ":
		return "قزاقستان"
	case "UZ":
		return "ازبکستان"
	case "AZ":
		return "آذربایجان"
	case "AM":
		return "ارمنستان"
	case "GE":
		return "گرجستان"
	case "PK":
		return "پاکستان"
	case "AF":
		return "افغانستان"
	case "IQ":
		return "عراق"
	case "SY":
		return "سوریه"
	case "LB":
		return "لبنان"
	case "JO":
		return "اردن"
	case "EG":
		return "مصر"
	case "MA":
		return "مراکش"
	case "TN":
		return "تونس"
	case "DZ":
		return "الجزایر"
	case "LY":
		return "لیبی"
	case "OM":
		return "عمان"
	case "KW":
		return "کویت"
	case "BH":
		return "بحرین"
	case "YE":
		return "یمن"
	case "SD":
		return "سودان"
	case "ET":
		return "اتیوپی"
	case "KE":
		return "کنیا"
	case "NG":
		return "نیجریه"
	case "GH":
		return "غنا"
	case "CI":
		return "ساحل عاج"
	case "SN":
		return "سنگال"
	case "CM":
		return "کامرون"
	case "UG":
		return "اوگاندا"
	case "TZ":
		return "تانزانیا"
	case "MZ":
		return "موزامبیک"
	case "AO":
		return "آنگولا"
	case "ZM":
		return "زامبیا"
	case "ZW":
		return "زیمبابوه"
	case "BW":
		return "بوتسوانا"
	case "NA":
		return "نامیبیا"
	case "MU":
		return "موریس"
	case "MG":
		return "ماداگاسکار"
	default:
		if code == "" {
			return "نامشخص"
		}
		return strings.ToUpper(code)
	}
}
