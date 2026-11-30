package resilience

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CloudflareIPv4Ranges is Cloudflare's published IPv4 list
// (https://www.cloudflare.com/ips-v4/, checked 2026-11-30).
var CloudflareIPv4Ranges = []string{
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22",
	"141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20",
	"197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
}

// CloudflareHTTPSPorts are the TLS ports Cloudflare proxies for any zone.
var CloudflareHTTPSPorts = []int{443, 2053, 2083, 2087, 2096, 8443}

var cfPrefixes = func() []netip.Prefix {
	out := make([]netip.Prefix, 0, len(CloudflareIPv4Ranges))
	for _, s := range CloudflareIPv4Ranges {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// InCloudflareRanges reports whether ip is inside Cloudflare's published IPv4 ranges.
func InCloudflareRanges(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip.To4())
	if !ok {
		return false
	}
	for _, p := range cfPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// IsCloudflareHTTPSPort reports whether port is one Cloudflare proxies over TLS.
func IsCloudflareHTTPSPort(port int) bool {
	for _, p := range CloudflareHTTPSPorts {
		if p == port {
			return true
		}
	}
	return false
}

// EdgeProbe performs one TLS+HTTP attempt against ip:port and returns latency.
type EdgeProbe func(ctx context.Context, ip string, port int, sni, host string) (time.Duration, error)

// ScanConfig bounds a clean-IP scan. Zero values pick conservative defaults.
type ScanConfig struct {
	SampleSize    int           // IPs sampled from the ranges (first pass on 443)
	AltPortTop    int           // best N IPs re-tested on alternate ports
	AltPorts      int           // alternate ports tried per top IP
	Attempts      int           // attempts per ip:port (success rate)
	Concurrency   int           // max in-flight probes
	RatePerSecond float64       // global probe start rate
	ProbeTimeout  time.Duration // per attempt
	Deadline      time.Duration // whole scan
	SNI           string        // TLS SNI (use the user's CDN domain when known)
	Host          string        // HTTP Host header
	Seed          int64         // 0 = time-based
	Probe         EdgeProbe     // nil = LiveEdgeProbe
}

// DesktopScanConfig is the default for Windows.
func DesktopScanConfig() ScanConfig {
	return ScanConfig{SampleSize: 160, AltPortTop: 8, AltPorts: 3, Attempts: 2, Concurrency: 16, RatePerSecond: 25,
		ProbeTimeout: 2500 * time.Millisecond, Deadline: 45 * time.Second}
}

// MobileScanConfig keeps Android scans small: ~70 probes, ~60 KB of traffic.
func MobileScanConfig() ScanConfig {
	return ScanConfig{SampleSize: 48, AltPortTop: 4, AltPorts: 2, Attempts: 1, Concurrency: 6, RatePerSecond: 8,
		ProbeTimeout: 2500 * time.Millisecond, Deadline: 25 * time.Second}
}

func (c *ScanConfig) defaults() {
	d := DesktopScanConfig()
	if c.SampleSize <= 0 {
		c.SampleSize = d.SampleSize
	}
	if c.Attempts <= 0 {
		c.Attempts = 1
	}
	if c.Concurrency <= 0 {
		c.Concurrency = d.Concurrency
	}
	if c.RatePerSecond <= 0 {
		c.RatePerSecond = d.RatePerSecond
	}
	if c.ProbeTimeout <= 0 {
		c.ProbeTimeout = d.ProbeTimeout
	}
	if c.Deadline <= 0 {
		c.Deadline = d.Deadline
	}
	if c.SNI == "" {
		c.SNI = "speed.cloudflare.com"
	}
	if c.Host == "" {
		c.Host = c.SNI
	}
	if c.Probe == nil {
		c.Probe = LiveEdgeProbe
	}
}

// CleanIP is one scanned edge with its measured quality.
type CleanIP struct {
	IP          string  `json:"ip"`
	Port        int     `json:"port"`
	Successes   int     `json:"successes"`
	Attempts    int     `json:"attempts"`
	SuccessRate float64 `json:"success_rate"`
	LatencyMS   int     `json:"latency_ms"` // median of successful attempts
}

// ScanReport summarizes a scan.
type ScanReport struct {
	StartedAt  time.Time `json:"started_at"`
	DurationMS int64     `json:"duration_ms"`
	Probed     int       `json:"probed"`
	Results    []CleanIP `json:"results"` // ranked, successes only
	SNI        string    `json:"sni"`
}

// SampleCloudflareIPs draws n distinct IPv4 addresses weighted by range size.
func SampleCloudflareIPs(n int, rng *rand.Rand) []string {
	sizes := make([]uint64, len(cfPrefixes))
	var total uint64
	for i, p := range cfPrefixes {
		sizes[i] = 1 << (32 - p.Bits())
		total += sizes[i]
	}
	seen := make(map[string]bool, n)
	out := make([]string, 0, n)
	for tries := 0; len(out) < n && tries < n*20; tries++ {
		r := uint64(rng.Int63n(int64(total)))
		idx := 0
		for r >= sizes[idx] {
			r -= sizes[idx]
			idx++
		}
		base := cfPrefixes[idx].Masked().Addr().As4()
		v := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
		v += uint32(r)
		last := byte(v)
		if last == 0 || last == 255 {
			continue
		}
		ip := netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), last}).String()
		if !seen[ip] {
			seen[ip] = true
			out = append(out, ip)
		}
	}
	return out
}

// RankCleanIPs drops failures and sorts by success rate, then median latency.
func RankCleanIPs(in []CleanIP) []CleanIP {
	out := make([]CleanIP, 0, len(in))
	for _, c := range in {
		if c.Successes > 0 {
			if c.Attempts > 0 {
				c.SuccessRate = float64(c.Successes) / float64(c.Attempts)
			}
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].SuccessRate != out[j].SuccessRate {
			return out[i].SuccessRate > out[j].SuccessRate
		}
		if out[i].LatencyMS != out[j].LatencyMS {
			return out[i].LatencyMS < out[j].LatencyMS
		}
		return out[i].IP < out[j].IP
	})
	return out
}

// Scan runs a bounded, rate-limited clean-IP scan.
func Scan(ctx context.Context, cfg ScanConfig) ScanReport {
	cfg.defaults()
	seed := cfg.Seed
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	rng := rand.New(rand.NewSource(seed))
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, cfg.Deadline)
	defer cancel()

	interval := time.Duration(float64(time.Second) / cfg.RatePerSecond)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	sem := make(chan struct{}, cfg.Concurrency)
	var probed int
	var pmu sync.Mutex

	run := func(targets []CleanIP) []CleanIP {
		results := make([]CleanIP, len(targets))
		var wg sync.WaitGroup
	loop:
		for i := range targets {
			for a := 0; a < cfg.Attempts; a++ {
				select {
				case <-ctx.Done():
					break loop
				case <-ticker.C:
				}
				select {
				case <-ctx.Done():
					break loop
				case sem <- struct{}{}:
				}
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					defer func() { <-sem }()
					pctx, pcancel := context.WithTimeout(ctx, cfg.ProbeTimeout)
					lat, err := cfg.Probe(pctx, targets[i].IP, targets[i].Port, cfg.SNI, cfg.Host)
					pcancel()
					pmu.Lock()
					probed++
					r := &results[i]
					r.IP, r.Port = targets[i].IP, targets[i].Port
					r.Attempts++
					if err == nil {
						r.Successes++
						// running mean is enough at <=3 samples; stored as ms
						ms := int(lat.Milliseconds())
						if ms <= 0 {
							ms = 1
						}
						if r.LatencyMS == 0 {
							r.LatencyMS = ms
						} else {
							r.LatencyMS = (r.LatencyMS*(r.Successes-1) + ms) / r.Successes
						}
					}
					pmu.Unlock()
				}(i)
			}
		}
		wg.Wait()
		return results
	}

	first := make([]CleanIP, 0, cfg.SampleSize)
	for _, ip := range SampleCloudflareIPs(cfg.SampleSize, rng) {
		first = append(first, CleanIP{IP: ip, Port: 443})
	}
	ranked := RankCleanIPs(run(first))

	if cfg.AltPortTop > 0 && cfg.AltPorts > 0 && ctx.Err() == nil {
		alt := CloudflareHTTPSPorts[1:]
		second := make([]CleanIP, 0, cfg.AltPortTop*cfg.AltPorts)
		for i := 0; i < len(ranked) && i < cfg.AltPortTop; i++ {
			perm := rng.Perm(len(alt))
			for k := 0; k < cfg.AltPorts && k < len(perm); k++ {
				second = append(second, CleanIP{IP: ranked[i].IP, Port: alt[perm[k]]})
			}
		}
		ranked = RankCleanIPs(append(ranked, run(second)...))
	}
	return ScanReport{StartedAt: start, DurationMS: time.Since(start).Milliseconds(), Probed: probed, Results: ranked, SNI: cfg.SNI}
}

// LiveEdgeProbe dials ip:port, completes TLS with sni and sends
// GET /cdn-cgi/trace with Host. Any HTTP response from a Cloudflare edge
// (status line plus "cloudflare" server header or a trace body) counts.
func LiveEdgeProbe(ctx context.Context, ip string, port int, sni, host string) (time.Duration, error) {
	start := time.Now()
	d := &net.Dialer{Timeout: 2 * time.Second}
	raw, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		return 0, err
	}
	defer raw.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	}
	c := tls.Client(raw, &tls.Config{ServerName: sni, InsecureSkipVerify: true, NextProtos: []string{"http/1.1"}}) //nolint:gosec // edge reachability probe, no user data
	if err := c.HandshakeContext(ctx); err != nil {
		return 0, err
	}
	if _, err := fmt.Fprintf(c, "GET /cdn-cgi/trace HTTP/1.1\r\nHost: %s\r\nUser-Agent: Mozilla/5.0\r\nConnection: close\r\n\r\n", host); err != nil {
		return 0, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if !strings.Contains(strings.ToLower(resp.Header.Get("Server")), "cloudflare") && resp.Header.Get("Cf-Ray") == "" {
		return 0, errors.New("response did not come from a Cloudflare edge")
	}
	return time.Since(start), nil
}
