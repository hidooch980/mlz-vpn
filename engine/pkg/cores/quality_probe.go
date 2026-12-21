package cores

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
)

// qualityDelaySamples is how many generate_204 probes feed the jitter
// measurement for one node.
const qualityDelaySamples = 3

// ProbeNodeQuality measures real throughput and stability through each node
// (wave 1.1.0): a throwaway sing-box exposes every candidate on its own
// loopback mixed inbound, then each node gets repeated generate_204 probes
// (jitter/success) and one bounded download (throughput) through its own
// inbound. Results are keyed by node ID; nodes sing-box cannot express
// (XHTTP) or that fail every sample are simply absent, which the ranking
// treats as unmeasured/neutral rather than dead.
func (r *DesktopRunner) ProbeNodeQuality(ctx context.Context, nodes []model.Node) (map[string]probe.QualitySample, error) {
	if len(nodes) == 0 {
		return nil, fmt.Errorf("no nodes to probe")
	}
	bin, err := r.resolveCoreBinary("sing-box")
	if err != nil {
		return nil, err
	}
	ports := make([]int, len(nodes))
	for i := range ports {
		port, err := AllocateLoopbackPortInt()
		if err != nil {
			return nil, err
		}
		ports[i] = port
	}
	data, ok, err := BuildSingBoxMultiInboundConfig(nodes, ports)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(r.configDir, 0o755); err != nil {
		return nil, err
	}
	cfgPath := filepath.Join(r.configDir, "quality-probe-sing-box.json")
	if err := os.WriteFile(cfgPath, data, 0o600); err != nil {
		return nil, err
	}
	proc, err := startCoreProcess(ctx, bin, []string{"run", "-c", cfgPath})
	if err != nil {
		return nil, err
	}
	defer proc.stop()
	if err := waitAnyPort(ctx, ports, ok, proc); err != nil {
		return nil, err
	}

	samples := make(map[string]probe.QualitySample)
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, node := range nodes {
		if !ok[i] || node.ID == "" {
			continue
		}
		wg.Add(1)
		go func(node model.Node, port int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			sample, measured := measureNodeQuality(ctx, port)
			if !measured {
				return
			}
			mu.Lock()
			samples[node.ID] = sample
			mu.Unlock()
		}(node, ports[i])
	}
	wg.Wait()
	return samples, nil
}

// measureNodeQuality runs the delay samples and the bounded download through
// one node's loopback inbound. measured=false means nothing answered at all.
func measureNodeQuality(ctx context.Context, port int) (probe.QualitySample, bool) {
	proxyURL, err := url.Parse("http://127.0.0.1:" + strconv.Itoa(port))
	if err != nil {
		return probe.QualitySample{}, false
	}
	transport := &http.Transport{Proxy: http.ProxyURL(proxyURL)}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}

	nodeCtx, cancel := context.WithTimeout(ctx, probe.QualityProbeTimeout)
	defer cancel()

	var delays []int
	for attempt := 0; attempt < qualityDelaySamples; attempt++ {
		if nodeCtx.Err() != nil {
			break
		}
		if ms, err := get204Through(nodeCtx, client, probe.DefaultProbeURL); err == nil {
			delays = append(delays, ms)
		} else if ms, err := get204Through(nodeCtx, client, probe.FallbackProbeURL); err == nil {
			delays = append(delays, ms)
		}
	}
	throughput := 0.0
	if len(delays) > 0 {
		// Best effort: a server that answers 204 but cannot move data keeps
		// its stability sample and scores low on throughput, not dead.
		throughput, _ = probe.MeasureThroughput(nodeCtx, client, "")
	}
	if len(delays) == 0 && throughput == 0 {
		return probe.QualitySample{}, false
	}
	return probe.SampleQuality(delays, qualityDelaySamples, throughput, time.Now()), true
}

func get204Through(ctx context.Context, client *http.Client, probeURL string) (int, error) {
	reqCtx, cancel := context.WithTimeout(ctx, probe.ProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, probeURL, nil)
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
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return max(1, int(time.Since(start).Milliseconds())), nil
}

// waitAnyPort blocks until one of the probe inbounds accepts a connection,
// the core exits, or the deadline passes.
func waitAnyPort(ctx context.Context, ports []int, ok []bool, proc *coreProcess) error {
	deadline := time.NewTimer(4 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-proc.done:
			return fmt.Errorf("quality probe sing-box exited: %s", proc.failure())
		case <-deadline.C:
			return fmt.Errorf("quality probe sing-box did not become ready")
		case <-ticker.C:
			for i, port := range ports {
				if !ok[i] {
					continue
				}
				conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 200*time.Millisecond)
				if err == nil {
					_ = conn.Close()
					return nil
				}
			}
		}
	}
}
