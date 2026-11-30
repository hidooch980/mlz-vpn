package fallback

import (
	"context"
	"encoding/binary"
	"math/rand/v2"
	"net"
	"net/netip"
	"sort"
	"sync"
	"time"
)

// Cloudflare WARP anycast prefixes and the UDP ports its edge accepts for
// WireGuard. Iranian operators routinely block the default 2408 port or a few
// /24s, so the scanner samples across all of them.
var (
	warpPrefixes = []netip.Prefix{
		netip.MustParsePrefix("162.159.192.0/24"),
		netip.MustParsePrefix("162.159.193.0/24"),
		netip.MustParsePrefix("162.159.195.0/24"),
		netip.MustParsePrefix("162.159.204.0/24"),
		netip.MustParsePrefix("188.114.96.0/24"),
		netip.MustParsePrefix("188.114.97.0/24"),
		netip.MustParsePrefix("188.114.98.0/24"),
		netip.MustParsePrefix("188.114.99.0/24"),
	}
	warpPorts = []uint16{
		2408, 500, 1701, 4500, 854, 859, 864, 878, 880, 890, 891, 894, 903, 908,
		928, 934, 939, 942, 943, 945, 946, 955, 968, 987, 988, 1002, 1010, 1014,
		1018, 1070, 1074, 1180, 1387, 1843, 2371, 2506, 3138, 3476, 3581, 3854,
		4177, 4198, 4233, 5279, 5956, 7103, 7152, 7156, 7281, 7559, 8319, 8742,
		8854, 8886,
	}
	// warpDefaultEndpoints are the addresses engage.cloudflareclient.com
	// resolves to; they are always tried first.
	warpDefaultEndpoints = []netip.AddrPort{
		netip.MustParseAddrPort("162.159.192.1:2408"),
		netip.MustParseAddrPort("162.159.193.10:2408"),
		netip.MustParseAddrPort("188.114.98.224:2408"),
	}
)

// WARPScanCandidates returns the default endpoints followed by sampleSize
// distinct random prefix/port combinations.
func WARPScanCandidates(r *rand.Rand, sampleSize int) []netip.AddrPort {
	out := make([]netip.AddrPort, 0, len(warpDefaultEndpoints)+sampleSize)
	seen := make(map[netip.AddrPort]struct{}, cap(out))
	add := func(ap netip.AddrPort) {
		if _, ok := seen[ap]; ok {
			return
		}
		seen[ap] = struct{}{}
		out = append(out, ap)
	}
	for _, ap := range warpDefaultEndpoints {
		add(ap)
	}
	maxCombos := len(warpPrefixes) * 254 * len(warpPorts)
	if sampleSize > maxCombos {
		sampleSize = maxCombos
	}
	for len(out) < len(warpDefaultEndpoints)+sampleSize {
		prefix := warpPrefixes[r.IntN(len(warpPrefixes))]
		base := prefix.Addr().As4()
		base[3] = byte(1 + r.IntN(254))
		add(netip.AddrPortFrom(netip.AddrFrom4(base), warpPorts[r.IntN(len(warpPorts))]))
	}
	return out
}

// ScanResult is one endpoint that answered the WireGuard handshake.
type ScanResult struct {
	Endpoint netip.AddrPort
	RTT      time.Duration
}

// ScanOptions bounds a WARP endpoint scan.
type ScanOptions struct {
	Timeout     time.Duration // per-probe read deadline
	Concurrency int
	// StopAfter ends the scan early once this many endpoints answered.
	StopAfter int
}

// probeFunc sends one handshake to ep and returns the round-trip time.
type probeFunc func(ctx context.Context, ep netip.AddrPort, timeout time.Duration) (time.Duration, error)

// ScanWARPEndpoints probes candidates concurrently and returns the endpoints
// that completed a WireGuard handshake, fastest first.
func ScanWARPEndpoints(ctx context.Context, id handshakeIdentity, candidates []netip.AddrPort, opts ScanOptions) []ScanResult {
	return scanEndpoints(ctx, candidates, opts, func(ctx context.Context, ep netip.AddrPort, timeout time.Duration) (time.Duration, error) {
		return probeWireGuard(ctx, id, ep, timeout)
	})
}

func scanEndpoints(ctx context.Context, candidates []netip.AddrPort, opts ScanOptions, probe probeFunc) []ScanResult {
	if opts.Timeout <= 0 {
		opts.Timeout = 900 * time.Millisecond
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 24
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu      sync.Mutex
		results []ScanResult
		wg      sync.WaitGroup
	)
	sem := make(chan struct{}, opts.Concurrency)
loop:
	for _, ep := range candidates {
		select {
		case <-ctx.Done():
			break loop
		case sem <- struct{}{}:
		}
		wg.Add(1)
		go func(ep netip.AddrPort) {
			defer wg.Done()
			defer func() { <-sem }()
			rtt, err := probe(ctx, ep, opts.Timeout)
			if err != nil {
				return
			}
			mu.Lock()
			results = append(results, ScanResult{Endpoint: ep, RTT: rtt})
			if opts.StopAfter > 0 && len(results) >= opts.StopAfter {
				cancel()
			}
			mu.Unlock()
		}(ep)
	}
	wg.Wait()
	sort.SliceStable(results, func(i, j int) bool { return results[i].RTT < results[j].RTT })
	return results
}

func probeWireGuard(ctx context.Context, id handshakeIdentity, ep netip.AddrPort, timeout time.Duration) (time.Duration, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp", ep.String())
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	var idx [4]byte
	if _, err := randRead(idx[:]); err != nil {
		return 0, err
	}
	sender := binary.LittleEndian.Uint32(idx[:])
	pkt, err := buildHandshakeInitiation(id, sender, time.Now())
	if err != nil {
		return 0, err
	}
	deadline := time.Now().Add(timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	start := time.Now()
	if _, err := conn.Write(pkt); err != nil {
		return 0, err
	}
	buf := make([]byte, 256)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return 0, err
		}
		if parseHandshakeResponse(buf[:n], sender) == nil {
			return time.Since(start), nil
		}
	}
}
