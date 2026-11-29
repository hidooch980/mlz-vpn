package cores

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func testWARPProfile() WARPProfile {
	return WARPProfile{
		PrivateKey:    base64.StdEncoding.EncodeToString(make([]byte, 32)),
		PeerPublicKey: WARPPeerPublicKey,
		AddressV4:     "172.16.0.2",
		AddressV6:     "2606:4700:110:8a38::1",
		Reserved:      [3]byte{0xa5, 0xdd, 0xa1},
		Endpoint:      netip.MustParseAddrPort("162.159.192.1:2408"),
	}
}

func singBoxCheck(t *testing.T, name string, data []byte) {
	t.Helper()
	bin := os.Getenv("SINGBOX_BIN")
	if bin == "" {
		return
	}
	path := filepath.Join(t.TempDir(), name+".json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, "check", "-c", path).CombinedOutput(); err != nil {
		t.Fatalf("sing-box check failed: %v\n%s\n%s", err, out, data)
	}
}

func TestBuildSingBoxConfigWARPEndpoint(t *testing.T) {
	for _, tunnel := range []model.TunnelMode{model.TunnelModeProxy, model.TunnelModeTUN} {
		t.Run(string(tunnel), func(t *testing.T) {
			p := testWARPProfile()
			data, err := BuildSingBoxConfig(SingBoxBuildOptions{
				TunnelMode: tunnel, LocalMixedPort: 10809, ClashAPIPort: 19090, ClashSecret: "s",
				AutoInterface: true, WARP: &p,
			})
			if err != nil {
				t.Fatal(err)
			}
			var cfg struct {
				Endpoints []map[string]any `json:"endpoints"`
				Outbounds []map[string]any `json:"outbounds"`
				Route     map[string]any   `json:"route"`
			}
			if err := json.Unmarshal(data, &cfg); err != nil {
				t.Fatal(err)
			}
			if len(cfg.Endpoints) != 1 {
				t.Fatalf("want 1 endpoint, got %d", len(cfg.Endpoints))
			}
			ep := cfg.Endpoints[0]
			if ep["type"] != "wireguard" || ep["tag"] != "proxy-out" || ep["mtu"] != float64(1280) {
				t.Fatalf("unexpected endpoint %v", ep)
			}
			peer := ep["peers"].([]any)[0].(map[string]any)
			if peer["address"] != "162.159.192.1" || peer["port"] != float64(2408) {
				t.Fatalf("unexpected peer %v", peer)
			}
			if r := peer["reserved"].([]any); len(r) != 3 || r[0] != float64(0xa5) {
				t.Fatalf("reserved bytes missing: %v", peer["reserved"])
			}
			for _, ob := range cfg.Outbounds {
				if ob["tag"] == "proxy-out" {
					t.Fatal("proxy-out must be the WARP endpoint, not an outbound")
				}
			}
			if cfg.Route["final"] != "proxy-out" {
				t.Fatalf("route final = %v", cfg.Route["final"])
			}
			singBoxCheck(t, "warp-"+string(tunnel), data)
		})
	}
}

func TestWARPProfileValidate(t *testing.T) {
	bad := []func(*WARPProfile){
		func(p *WARPProfile) { p.PrivateKey = "short" },
		func(p *WARPProfile) { p.PeerPublicKey = "" },
		func(p *WARPProfile) { p.AddressV4, p.AddressV6 = "", "" },
		func(p *WARPProfile) { p.AddressV4 = "2606::1" },
		func(p *WARPProfile) { p.Endpoint = netip.AddrPort{} },
	}
	for i, mutate := range bad {
		p := testWARPProfile()
		mutate(&p)
		if _, err := BuildSingBoxConfig(SingBoxBuildOptions{WARP: &p}); err == nil {
			t.Fatalf("case %d: invalid profile accepted", i)
		}
	}
}

func TestBuildSingBoxConfigChainsFallbackSocks(t *testing.T) {
	data, err := BuildSingBoxConfig(SingBoxBuildOptions{
		TunnelMode: model.TunnelModeTUN, LocalMixedPort: 10809, ClashAPIPort: 19090, ClashSecret: "s",
		UpstreamSocks: "127.0.0.1:40001", AutoInterface: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"server_port": 40001`) {
		t.Fatalf("socks upstream missing:\n%s", data)
	}
	singBoxCheck(t, "fallback-socks", data)
}

func TestBuildPsiphonConfig(t *testing.T) {
	data, err := BuildPsiphonConfig(PsiphonOptions{SocksPort: 40123, DataDir: `C:\Users\Ali Rezaei\AppData\Local\mlz-vpn\fallback\psiphon`})
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["LocalSocksProxyPort"] != float64(40123) || cfg["DisableLocalHTTPProxy"] != true {
		t.Fatalf("local proxy settings wrong: %v", cfg)
	}
	if cfg["PropagationChannelId"] == "" || cfg["SponsorId"] == "" || cfg["RemoteServerListSignaturePublicKey"] == "" {
		t.Fatal("psiphon identity fields missing")
	}
	urls := cfg["RemoteServerListURLs"].([]any)
	raw, err := base64.StdEncoding.DecodeString(urls[0].(map[string]any)["URL"].(string))
	if err != nil || !strings.HasPrefix(string(raw), "https://") {
		t.Fatalf("server list URL must be base64 https: %q %v", raw, err)
	}
	if _, err := BuildPsiphonConfig(PsiphonOptions{SocksPort: 0, DataDir: "x"}); err == nil {
		t.Fatal("port 0 accepted")
	}
	if _, err := BuildPsiphonConfig(PsiphonOptions{SocksPort: 1080}); err == nil {
		t.Fatal("empty data dir accepted")
	}
}

func TestBuildTorrc(t *testing.T) {
	torrc, err := BuildTorrc(TorOptions{SocksPort: 40124, DataDir: `C:\Users\Ali Rezaei\tor "data"`, LyrebirdPath: "lyrebird.exe"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"SocksPort 127.0.0.1:40124\n",
		`DataDirectory "C:\\Users\\Ali Rezaei\\tor \"data\""` + "\n",
		"UseBridges 1\n",
		"ClientTransportPlugin snowflake exec lyrebird.exe\n",
		"ClientTransportPlugin obfs4 exec lyrebird.exe\n",
	} {
		if !strings.Contains(torrc, want) {
			t.Fatalf("torrc missing %q:\n%s", want, torrc)
		}
	}
	snow := strings.Index(torrc, "Bridge snowflake")
	obfs := strings.Index(torrc, "Bridge obfs4")
	if snow < 0 || obfs < 0 || snow > obfs {
		t.Fatal("snowflake bridges must come before obfs4")
	}
	if strings.Count(torrc, "\nBridge ") != len(TorSnowflakeBridges)+len(TorObfs4Bridges) {
		t.Fatal("not all built-in bridges were written")
	}
	if _, err := BuildTorrc(TorOptions{SocksPort: 1, DataDir: "d", LyrebirdPath: `C:\Program Files\x\lyrebird.exe`}); err == nil {
		t.Fatal("plugin path with spaces accepted (tor would split it)")
	}
	if _, err := BuildTorrc(TorOptions{SocksPort: 1, DataDir: "d", LyrebirdPath: "l", Obfs4: []string{"obfs4 1.2.3.4:1 X\nControlPort 9051"}}); err == nil {
		t.Fatal("bridge line with newline accepted (config injection)")
	}
}

func TestFallbackBinariesResolveVerifiesHash(t *testing.T) {
	dir := t.TempDir()
	content := []byte("fake tor binary")
	if err := os.WriteFile(filepath.Join(dir, "tor"), content, 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	good := hex.EncodeToString(sum[:])
	bins := FallbackBinaries{Dir: dir}

	if p, err := bins.Resolve(PinnedBinary{File: "tor", SHA256: strings.ToUpper(good)}); err != nil || p != filepath.Join(dir, "tor") {
		t.Fatalf("pinned binary rejected: %v", err)
	}
	cases := map[string]PinnedBinary{
		"no pin":        {File: "tor"},
		"wrong hash":    {File: "tor", SHA256: strings.Repeat("0", 64)},
		"missing file":  {File: "lyrebird", SHA256: good},
		"path escape":   {File: "../tor", SHA256: good},
		"absolute path": {File: filepath.Join(dir, "tor"), SHA256: good},
	}
	for name, pb := range cases {
		if _, err := bins.Resolve(pb); !errors.Is(err, ErrSidecarUnavailable) {
			t.Fatalf("%s: want ErrSidecarUnavailable, got %v", name, err)
		}
	}
	if _, err := (FallbackBinaries{}).Resolve(PinnedBinary{File: "tor", SHA256: good}); err == nil {
		t.Fatal("empty dir must not fall back to PATH or cwd")
	}
}

func TestDefaultFallbackBinariesNeverUsePath(t *testing.T) {
	bins := DefaultFallbackBinaries()
	if bins.Dir == "" || filepath.Base(bins.Dir) != "cores" || !filepath.IsAbs(bins.Dir) {
		t.Fatalf("fallback sidecars must live in <exe dir>/cores, got %q", bins.Dir)
	}
	// Test binaries are built without -ldflags pins: nothing may run.
	for _, pb := range []PinnedBinary{bins.Psiphon, bins.Tor, bins.Lyrebird} {
		if pb.SHA256 != "" {
			t.Fatalf("%s unexpectedly pinned in a test build", pb.File)
		}
		if _, err := bins.Resolve(pb); !errors.Is(err, ErrSidecarUnavailable) {
			t.Fatalf("%s resolved without a pin: %v", pb.File, err)
		}
	}
}

func TestSidecarReadinessMatchers(t *testing.T) {
	if !psiphonReady(`{"data":{"count":1},"noticeType":"Tunnels","timestamp":"2026-11-29T20:00:00Z"}`) {
		t.Fatal("psiphon tunnel notice not recognised")
	}
	for _, line := range []string{
		`{"data":{"count":0},"noticeType":"Tunnels"}`,
		`{"data":{"port":1080},"noticeType":"ListeningSocksProxyPort"}`,
		`Tunnels count 1`,
	} {
		if psiphonReady(line) {
			t.Fatalf("false positive: %s", line)
		}
	}
	if !torReady("Nov 29 20:00:00.000 [notice] Bootstrapped 100% (done): Done") {
		t.Fatal("tor bootstrap not recognised")
	}
	if torReady("[notice] Bootstrapped 10% (conn_done): Connected to a relay") {
		t.Fatal("partial bootstrap treated as ready")
	}
}
