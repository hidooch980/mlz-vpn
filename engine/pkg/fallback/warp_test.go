package fallback

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
)

const fakePeerKey = "bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo="

func fakeWARPAPI(t *testing.T, calls *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/reg") {
			http.Error(w, "bad route", http.StatusNotFound)
			return
		}
		if r.Header.Get("CF-Client-Version") == "" {
			http.Error(w, "missing client version", http.StatusBadRequest)
			return
		}
		var req warpRegisterRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if key, err := base64.StdEncoding.DecodeString(req.Key); err != nil || len(key) != 32 {
			http.Error(w, "bad key", http.StatusBadRequest)
			return
		}
		if req.TunnelType != "wireguard" || req.TOS == "" {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"id":"dev-1","token":"tok","config":{"client_id":"pd2h",
			"peers":[{"public_key":"` + fakePeerKey + `","endpoint":{"v4":"162.159.192.1:0","host":"engage.cloudflareclient.com:2408"}}],
			"interface":{"addresses":{"v4":"172.16.0.2","v6":"2606:4700:110:8a38::1"}}}}`))
	}))
}

func TestWARPRegisterParsesAccount(t *testing.T) {
	var calls int32
	srv := fakeWARPAPI(t, &calls)
	defer srv.Close()
	acct, err := WARPRegistrar{APIURL: srv.URL, HTTPClient: srv.Client()}.Register(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if acct.DeviceID != "dev-1" || acct.AddressV4 != "172.16.0.2" || acct.PeerPublicKey != fakePeerKey {
		t.Fatalf("unexpected account: %+v", acct)
	}
	reserved, err := acct.Reserved()
	if err != nil || reserved != [3]byte{0xa5, 0xdd, 0xa1} {
		t.Fatalf("reserved = %v, %v", reserved, err)
	}
	if !acct.valid() {
		t.Fatal("registered account should be valid")
	}
}

func TestWARPRegisterRejectsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	if _, err := (WARPRegistrar{APIURL: srv.URL, HTTPClient: srv.Client()}).Register(context.Background()); err == nil {
		t.Fatal("expected HTTP 429 to fail registration")
	}
}

func TestPrepareWARPRegistersOnceAndCachesEndpoint(t *testing.T) {
	var calls int32
	srv := fakeWARPAPI(t, &calls)
	defer srv.Close()
	dir := t.TempDir()
	reachable := netip.MustParseAddrPort("188.114.97.3:4500")
	var probed []netip.AddrPort
	opts := WARPOptions{
		StateDir:   dir,
		Registrar:  WARPRegistrar{APIURL: srv.URL, HTTPClient: srv.Client()},
		ScanSample: 20,
		Scan:       ScanOptions{Concurrency: 1},
		probe: func(_ context.Context, ep netip.AddrPort, _ time.Duration) (time.Duration, error) {
			probed = append(probed, ep)
			if ep == reachable {
				return 30 * time.Millisecond, nil
			}
			return 0, errors.New("timeout")
		},
	}
	// Make sure the reachable endpoint is among the candidates.
	warpDefaultEndpointsBackup := warpDefaultEndpoints
	warpDefaultEndpoints = append([]netip.AddrPort{reachable}, warpDefaultEndpoints...)
	defer func() { warpDefaultEndpoints = warpDefaultEndpointsBackup }()

	profile, err := PrepareWARP(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Endpoint != reachable || profile.Reserved != [3]byte{0xa5, 0xdd, 0xa1} || profile.MTU != 1280 {
		t.Fatalf("unexpected profile: %+v", profile)
	}
	path := filepath.Join(dir, warpAccountFileName)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("account file mode = %v, want 0600", info.Mode().Perm())
	}
	stored, err := LoadWARPAccount(path)
	if err != nil || stored.LastEndpoint != reachable.String() {
		t.Fatalf("endpoint not cached: %+v %v", stored, err)
	}

	// Second run: no new registration, cached endpoint probed first.
	warpDefaultEndpoints = warpDefaultEndpointsBackup
	probed = nil
	if _, err := PrepareWARP(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("registered %d times, want 1", calls)
	}
	if len(probed) == 0 || probed[0] != reachable {
		t.Fatalf("cached endpoint should be probed first, got %v", probed)
	}
}

func TestPrepareWARPFailsWhenNothingAnswers(t *testing.T) {
	var calls int32
	srv := fakeWARPAPI(t, &calls)
	defer srv.Close()
	_, err := PrepareWARP(context.Background(), WARPOptions{
		StateDir:   t.TempDir(),
		Registrar:  WARPRegistrar{APIURL: srv.URL, HTTPClient: srv.Client()},
		ScanSample: 5,
		probe: func(context.Context, netip.AddrPort, time.Duration) (time.Duration, error) {
			return 0, errors.New("blocked")
		},
	})
	if err == nil {
		t.Fatal("expected an error when no endpoint answers")
	}
}

func TestScanEndpointsSortsByRTTAndStopsEarly(t *testing.T) {
	cands := []netip.AddrPort{
		netip.MustParseAddrPort("162.159.192.1:2408"),
		netip.MustParseAddrPort("162.159.192.2:500"),
		netip.MustParseAddrPort("162.159.192.3:4500"),
		netip.MustParseAddrPort("162.159.192.4:854"),
	}
	rtts := map[netip.AddrPort]time.Duration{cands[0]: 90 * time.Millisecond, cands[2]: 20 * time.Millisecond}
	res := scanEndpoints(context.Background(), cands, ScanOptions{Concurrency: 4}, func(_ context.Context, ep netip.AddrPort, _ time.Duration) (time.Duration, error) {
		if d, ok := rtts[ep]; ok {
			return d, nil
		}
		return 0, errors.New("timeout")
	})
	if len(res) != 2 || res[0].Endpoint != cands[2] || res[1].Endpoint != cands[0] {
		t.Fatalf("unexpected scan order: %+v", res)
	}

	var probes int32
	res = scanEndpoints(context.Background(), cands, ScanOptions{Concurrency: 1, StopAfter: 1}, func(context.Context, netip.AddrPort, time.Duration) (time.Duration, error) {
		atomic.AddInt32(&probes, 1)
		return time.Millisecond, nil
	})
	if len(res) != 1 || probes > 2 {
		t.Fatalf("StopAfter not honored: results=%d probes=%d", len(res), probes)
	}
}

func TestWARPScanCandidates(t *testing.T) {
	c := WARPScanCandidates(rand.New(rand.NewPCG(7, 7)), 50)
	if len(c) != len(warpDefaultEndpoints)+50 {
		t.Fatalf("got %d candidates", len(c))
	}
	for i, ep := range warpDefaultEndpoints {
		if c[i] != ep {
			t.Fatalf("default endpoint %d not first: %v", i, c[i])
		}
	}
	seen := map[netip.AddrPort]bool{}
	for _, ep := range c {
		if seen[ep] {
			t.Fatalf("duplicate candidate %v", ep)
		}
		seen[ep] = true
		inRange := false
		for _, p := range warpPrefixes {
			if p.Contains(ep.Addr()) {
				inRange = true
			}
		}
		if !inRange || ep.Port() == 0 {
			t.Fatalf("candidate outside WARP ranges: %v", ep)
		}
	}
}

func TestWARPProfileBuildsValidSingBoxEndpoint(t *testing.T) {
	acct := WARPAccount{
		PrivateKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), PeerPublicKey: fakePeerKey,
		AddressV4: "172.16.0.2", AddressV6: "2606:4700:110:8a38::1", ClientID: "pd2h",
	}
	p, err := acct.Profile(netip.MustParseAddrPort("162.159.192.1:2408"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cores.BuildSingBoxConfig(cores.SingBoxBuildOptions{WARP: &p}); err != nil {
		t.Fatal(err)
	}
	acct.ClientID = "not base64!"
	if _, err := acct.Profile(netip.MustParseAddrPort("162.159.192.1:2408")); err == nil {
		t.Fatal("invalid client_id accepted")
	}
}
