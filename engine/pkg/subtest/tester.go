package subtest

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
)

// Config tunes the end-to-end tester. Zero values take the defaults below.
type Config struct {
	SingBoxBin string
	XrayBin    string
	// Budget is the hard per-server wall clock for the whole test (connect,
	// generate_204 attempts, exit-IP lookup and throughput download).
	Budget time.Duration
	// Concurrency is the number of servers tested at the same time.
	Concurrency int
	// BatchSize is how many servers share one temporary core process.
	BatchSize int
	// Attempts generate_204 requests are made per server, each over a fresh
	// tunnel connection; MinSuccess of them must pass.
	Attempts      int
	MinSuccess    int
	ProbeURL      string
	TraceURLs     []string
	DownloadURL   string
	PreDialTimout time.Duration
	TmpDir        string
}

// Defaults for Config.
const (
	DefaultConcurrency = 192
	DefaultBatchSize   = 48
	DefaultAttempts    = 3
	DefaultMinSuccess  = 2
	DefaultDownloadURL = "https://speed.cloudflare.com/__down?bytes=262144"
)

// DefaultTraceURLs return "ip=" and "loc=" for the caller's exit IP.
var DefaultTraceURLs = []string{
	"https://www.cloudflare.com/cdn-cgi/trace",
	"https://1.1.1.1/cdn-cgi/trace",
}

func (c Config) withDefaults() Config {
	if c.Budget <= 0 {
		c.Budget = probe.ServerTestBudget
	}
	if c.Concurrency <= 0 {
		c.Concurrency = DefaultConcurrency
	}
	if c.BatchSize <= 0 {
		c.BatchSize = DefaultBatchSize
	}
	// Wave 2.5.0 research filter: a published node must pass 2-3 real
	// HTTPS rounds through the tunnel (generate_204 over a fresh
	// connection each time), never a single lucky probe. Clamp any
	// caller configuration into that band.
	if c.Attempts < 2 {
		c.Attempts = DefaultAttempts
	}
	if c.Attempts > 3 {
		c.Attempts = 3
	}
	if c.MinSuccess < 2 || c.MinSuccess > c.Attempts {
		c.MinSuccess = min(DefaultMinSuccess, c.Attempts)
	}
	if c.ProbeURL == "" {
		c.ProbeURL = probe.DefaultProbeURL
	}
	if len(c.TraceURLs) == 0 {
		c.TraceURLs = DefaultTraceURLs
	}
	if c.DownloadURL == "" {
		c.DownloadURL = DefaultDownloadURL
	}
	if c.PreDialTimout <= 0 {
		c.PreDialTimout = 3 * time.Second
	}
	return c
}

// Result is the measured outcome for one server.
type Result struct {
	Node           model.Node `json:"-"`
	Endpoint       string     `json:"endpoint"`
	Transport      string     `json:"transport"`
	OK             bool       `json:"ok"`
	Successes      int        `json:"successes"`
	Attempts       int        `json:"attempts"`
	DelayMS        int        `json:"delay_ms"`
	ThroughputKBps float64    `json:"throughput_kbps"`
	ExitIP         string     `json:"exit_ip,omitempty"`
	Country        string     `json:"country,omitempty"`
	Score          float64    `json:"score"`
	Stage          string     `json:"stage,omitempty"`
	Err            string     `json:"error,omitempty"`
}

// RunStats summarizes a tester run.
type RunStats struct {
	Tested       int           `json:"tested"`
	PreDialDead  int           `json:"pre_dial_dead"`
	CoreRejected int           `json:"core_rejected"`
	Passed       int           `json:"passed"`
	Elapsed      time.Duration `json:"elapsed_ns"`
}

// Run tests nodes end to end and returns one Result per input node, in the
// input order. Servers that fail within Config.Budget have OK=false.
func Run(ctx context.Context, cfg Config, nodes []model.Node) ([]Result, RunStats) {
	cfg = cfg.withDefaults()
	start := time.Now()
	results := make([]Result, len(nodes))
	for i, n := range nodes {
		results[i] = Result{Node: n, Endpoint: EndpointKey(n), Transport: Transport(n), Attempts: cfg.Attempts}
	}

	// Stage 1: cheap TCP reachability for TCP transports drops dead hosts
	// before any core is started. UDP transports skip straight to stage 2.
	alive := preDial(ctx, cfg, results)

	// Stage 2: real proxy traffic through sing-box (or Xray for XHTTP).
	var sbIdx, xrIdx []int
	for _, i := range alive {
		if results[i].Node.Engine == model.CoreXray {
			xrIdx = append(xrIdx, i)
		} else {
			sbIdx = append(sbIdx, i)
		}
	}
	sem := make(chan struct{}, cfg.Concurrency)
	var wg sync.WaitGroup
	runBatches := func(idx []int, kind string) {
		for lo := 0; lo < len(idx); lo += cfg.BatchSize {
			hi := min(lo+cfg.BatchSize, len(idx))
			batch := idx[lo:hi]
			wg.Add(1)
			go func() {
				defer wg.Done()
				testBatch(ctx, cfg, kind, batch, results, sem)
			}()
		}
	}
	runBatches(sbIdx, "sing-box")
	runBatches(xrIdx, "xray")
	wg.Wait()

	st := RunStats{Tested: len(nodes), Elapsed: time.Since(start)}
	for i := range results {
		switch results[i].Stage {
		case "predial":
			st.PreDialDead++
		case "core":
			st.CoreRejected++
		}
		if results[i].OK {
			results[i].Score = Score(results[i])
			st.Passed++
		}
	}
	return results, st
}

func preDial(ctx context.Context, cfg Config, results []Result) []int {
	sem := make(chan struct{}, 512)
	var mu sync.Mutex
	var alive []int
	var wg sync.WaitGroup
	for i := range results {
		if IsUDP(results[i].Transport) {
			alive = append(alive, i)
			continue
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			n := results[i].Node
			d := net.Dialer{Timeout: cfg.PreDialTimout}
			conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(n.Address, strconv.Itoa(n.Port)))
			if err != nil {
				results[i].Stage, results[i].Err = "predial", trimErr(err)
				return
			}
			conn.Close()
			mu.Lock()
			alive = append(alive, i)
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	sort.Ints(alive)
	return alive
}

// testBatch starts one core exposing each node of the batch on its own
// loopback port, then tests every node in parallel. A config the core rejects
// is bisected so a single malformed node cannot sink its neighbours.
func testBatch(ctx context.Context, cfg Config, kind string, batch []int, results []Result, sem chan struct{}) {
	if len(batch) == 0 || ctx.Err() != nil {
		return
	}
	nodes := make([]model.Node, len(batch))
	for j, i := range batch {
		nodes[j] = results[i].Node
	}
	ports, err := freePorts(len(batch))
	if err != nil {
		markAll(results, batch, "core", err)
		return
	}
	var data []byte
	var ok []bool
	if kind == "xray" {
		data, ok, err = cores.BuildXrayMultiInboundConfig(nodes, ports)
	} else {
		data, ok, err = cores.BuildSingBoxMultiInboundConfig(nodes, ports)
	}
	var usable []int
	for j, i := range batch {
		if ok == nil || !ok[j] {
			results[i].Stage, results[i].Err = "core", "not expressible as "+kind+" outbound"
			continue
		}
		usable = append(usable, j)
	}
	if err != nil || len(usable) == 0 {
		return
	}
	proc, err := startCore(ctx, cfg, kind, data)
	if err == nil && !waitPort(ctx, ports[usable[len(usable)-1]], 5*time.Second, proc.exited) {
		proc.stop()
		err = fmt.Errorf("%s exited at startup", kind)
	}
	if err != nil {
		if len(batch) == 1 {
			markAll(results, batch, "core", err)
			return
		}
		mid := len(batch) / 2
		testBatch(ctx, cfg, kind, batch[:mid], results, sem)
		testBatch(ctx, cfg, kind, batch[mid:], results, sem)
		return
	}
	defer proc.stop()

	var wg sync.WaitGroup
	for _, j := range usable {
		i := batch[j]
		port := ports[j]
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			testOne(ctx, cfg, port, &results[i])
		}()
	}
	wg.Wait()
}

// testOne runs the whole per-server test under one hard budget.
func testOne(parent context.Context, cfg Config, port int, r *Result) {
	ctx, cancel := context.WithTimeout(parent, cfg.Budget)
	defer cancel()
	proxyURL, _ := url.Parse("socks5h://127.0.0.1:" + strconv.Itoa(port))
	client := &http.Client{Transport: &http.Transport{
		Proxy:               http.ProxyURL(proxyURL),
		DisableKeepAlives:   true, // every attempt is a fresh tunnel connection
		TLSHandshakeTimeout: cfg.Budget,
	}}

	var delays []int
	var lastErr error
	for a := 0; a < cfg.Attempts; a++ {
		if ctx.Err() != nil {
			break
		}
		// The first attempt also pays for the tunnel and TLS handshakes; later
		// ones get less so geo and throughput still fit in the budget.
		attemptCtx, c := context.WithTimeout(ctx, attemptTimeout(cfg, a))
		ms, err := get204(attemptCtx, client, cfg.ProbeURL)
		c()
		if err != nil {
			lastErr = err
			continue
		}
		delays = append(delays, ms)
	}
	r.Successes = len(delays)
	if r.Successes < cfg.MinSuccess {
		r.Stage = "204"
		if lastErr != nil {
			r.Err = trimErr(lastErr)
		}
		return
	}
	sort.Ints(delays)
	r.DelayMS = delays[len(delays)/2]

	for _, u := range cfg.TraceURLs {
		ip, loc, err := trace(ctx, client, u)
		if err == nil {
			r.ExitIP, r.Country = ip, loc
			break
		}
		lastErr = err
	}
	if r.Country == "" {
		r.Stage, r.Err = "geo", trimErr(lastErr)
		return
	}

	// Throughput is best effort inside what is left of the budget; a server
	// that answers 204 but cannot move data scores low rather than failing.
	r.ThroughputKBps, _ = download(ctx, client, cfg.DownloadURL)
	if ctx.Err() != nil && r.ThroughputKBps == 0 {
		r.Stage, r.Err = "budget", "exceeded test budget"
		return
	}
	r.OK = true
}

func get204(ctx context.Context, client *http.Client, u string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return 0, fmt.Errorf("status %d", resp.StatusCode)
	}
	return max(1, int(time.Since(start).Milliseconds())), nil
}

func trace(ctx context.Context, client *http.Client, u string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("trace status %d", resp.StatusCode)
	}
	return ParseTrace(io.LimitReader(resp.Body, 8192))
}

// ParseTrace extracts ip= and loc= from a Cloudflare /cdn-cgi/trace body.
func ParseTrace(r io.Reader) (string, string, error) {
	var ip, loc string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok {
			continue
		}
		switch k {
		case "ip":
			ip = v
		case "loc":
			loc = strings.ToUpper(v)
		}
	}
	if net.ParseIP(ip) == nil || len(loc) != 2 || loc == "XX" || loc == "T1" {
		return "", "", errors.New("trace without a usable ip/loc")
	}
	return ip, loc, nil
}

func download(ctx context.Context, client *http.Client, u string) (float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<20))
	secs := time.Since(start).Seconds()
	if n == 0 || secs <= 0 {
		return 0, err
	}
	return float64(n) / 1024 / secs, err
}

type coreProc struct {
	cmd  *exec.Cmd
	dir  string
	done chan struct{}
}

func (p *coreProc) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *coreProc) stop() {
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	<-p.done
	_ = os.RemoveAll(p.dir)
}

func startCore(ctx context.Context, cfg Config, kind string, data []byte) (*coreProc, error) {
	bin := cfg.SingBoxBin
	if kind == "xray" {
		bin = cfg.XrayBin
	}
	if bin == "" {
		return nil, fmt.Errorf("%s binary not configured", kind)
	}
	dir, err := os.MkdirTemp(cfg.TmpDir, "subtest-")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	// Validate first so a rejected config is reported (and bisected) instead
	// of racing the tests against a process that is about to exit.
	var check *exec.Cmd
	if kind == "xray" {
		check = exec.CommandContext(ctx, bin, "run", "-test", "-c", path)
	} else {
		check = exec.CommandContext(ctx, bin, "check", "-c", path)
	}
	if out, err := check.CombinedOutput(); err != nil {
		os.RemoveAll(dir)
		return nil, fmt.Errorf("%s rejected config: %s", kind, lastLine(string(out)))
	}
	cmd := exec.Command(bin, "run", "-c", path)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	p := &coreProc{cmd: cmd, dir: dir, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

// Loopback ports for core inbounds come from a fixed range below the usual
// ephemeral range (32768+ on Linux, 49152+ on Windows). Ports picked with
// Listen(":0") live inside the ephemeral range, where thousands of
// concurrent outgoing test connections can grab them before the core binds.
const (
	portRangeLo = 20000
	portRangeHi = 32000
)

var (
	portMu   sync.Mutex
	portNext = portRangeLo
)

func freePorts(n int) ([]int, error) {
	portMu.Lock()
	defer portMu.Unlock()
	ports := make([]int, 0, n)
	for tries := 0; len(ports) < n && tries < portRangeHi-portRangeLo; tries++ {
		p := portNext
		portNext++
		if portNext >= portRangeHi {
			portNext = portRangeLo
		}
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			continue
		}
		l.Close()
		ports = append(ports, p)
	}
	if len(ports) < n {
		return nil, errors.New("no free loopback ports")
	}
	return ports, nil
}

func waitPort(ctx context.Context, port int, timeout time.Duration, exited func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 200*time.Millisecond)
		if err == nil {
			c.Close()
			return true
		}
		if exited() {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func markAll(results []Result, idx []int, stage string, err error) {
	for _, i := range idx {
		results[i].Stage, results[i].Err = stage, trimErr(err)
	}
}

func trimErr(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func attemptTimeout(cfg Config, attempt int) time.Duration {
	if attempt == 0 {
		return cfg.Budget * 2 / 5
	}
	return cfg.Budget / 5
}
