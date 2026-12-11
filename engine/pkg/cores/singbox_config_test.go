package cores

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestBuildSingBoxConfigUsesAuthenticatedSSHOverlaySOCKS(t *testing.T) {
	data, err := BuildSingBoxConfig(SingBoxBuildOptions{
		TunnelMode: model.TunnelModeProxy,
		UpstreamSocks: "127.0.0.1:23456",
		UpstreamUser: "ephemeral-user",
		UpstreamPassword: "ephemeral-pass",
	})
	if err != nil { t.Fatal(err) }
	var cfg struct { Outbounds []map[string]any `json:"outbounds"` }
	if err := json.Unmarshal(data, &cfg); err != nil { t.Fatal(err) }
	if len(cfg.Outbounds) == 0 { t.Fatal("missing upstream outbound") }
	ob := cfg.Outbounds[0]
	if ob["type"] != "socks" || ob["server"] != "127.0.0.1" || ob["server_port"] != float64(23456) ||
		ob["username"] != "ephemeral-user" || ob["password"] != "ephemeral-pass" {
		t.Fatalf("sing-box did not receive the authenticated SSH SOCKS endpoint: %#v", ob)
	}
}

func TestBuildSingBoxConfigProtocols(t *testing.T) {
	tests := []struct {
		name string
		node model.Node
		tun  bool
	}{
		{
			name: "vless-reality-grpc",
			node: model.Node{Address: "de.example.com", Port: 443, Protocol: "vless", Params: map[string]string{
				"uuid": "11111111-1111-1111-1111-111111111111", "security": "reality", "sni": "www.microsoft.com",
				"pbk": "jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0", "sid": "0123", "fp": "chrome",
				"type": "grpc", "servicename": "grpcsvc", "flow": "xtls-rprx-vision",
			}},
		},
		{
			name: "vless-ws-tls",
			node: model.Node{Address: "de.example.com", Port: 443, Protocol: "vless", Params: map[string]string{
				"uuid": "11111111-1111-1111-1111-111111111111", "security": "tls", "sni": "cdn.example.com",
				"type": "ws", "path": "/ws", "host": "cdn.example.com", "alpn": "h2,http/1.1",
			}},
		},
		{
			name: "vmess-ws",
			node: model.Node{Address: "de.example.com", Port: 443, Protocol: "vmess", Params: map[string]string{
				"uuid": "11111111-1111-1111-1111-111111111111", "security": "auto", "alterid": "0",
				"tls": "tls", "sni": "cdn.example.com", "type": "ws", "path": "/vm", "host": "cdn.example.com",
			}},
		},
		{
			name: "trojan-ws",
			node: model.Node{Address: "de.example.com", Port: 443, Protocol: "trojan", Params: map[string]string{
				"password": "p@ss:word", "sni": "de.example.com", "type": "ws", "path": "/tr",
			}},
		},
		{
			name: "shadowsocks",
			node: model.Node{Address: "de.example.com", Port: 8388, Protocol: "shadowsocks", Params: map[string]string{
				"method": "aes-256-gcm", "password": "secret",
			}},
		},
		{
			name: "hysteria2",
			node: model.Node{Address: "de.example.com", Port: 443, Protocol: "hysteria2", Params: map[string]string{
				"password": "secret", "sni": "de.example.com", "insecure": "1", "obfs": "salamander", "obfs-password": "obfs",
			}},
		},
		{
			name: "tuic",
			node: model.Node{Address: "de.example.com", Port: 443, Protocol: "tuic", Params: map[string]string{
				"uuid": "11111111-1111-1111-1111-111111111111", "password": "secret", "sni": "de.example.com",
				"congestion_control": "bbr", "udp_relay_mode": "native",
			}},
		},
		{
			name: "tun",
			tun:  true,
			node: model.Node{Address: "de.example.com", Port: 443, Protocol: "vless", Params: map[string]string{
				"uuid": "11111111-1111-1111-1111-111111111111", "security": "tls", "sni": "de.example.com",
			}},
		},
	}

	bin := os.Getenv("SINGBOX_BIN")
	dir := t.TempDir()
	for i := range tests {
		tc := tests[i]
		t.Run(tc.name, func(t *testing.T) {
			opts := SingBoxBuildOptions{
				TunnelMode:     model.TunnelModeProxy,
				LocalMixedPort: 10809,
				ClashAPIPort:   19090,
				ClashSecret:    "test",
				PrimaryNode:    tc.node,
				AutoInterface:  true,
			}
			if tc.tun {
				opts.TunnelMode = model.TunnelModeTUN
			}
			data, err := BuildSingBoxConfig(opts)
			if err != nil {
				t.Fatalf("build: %v", err)
			}
			var parsed map[string]any
			if err := json.Unmarshal(data, &parsed); err != nil {
				t.Fatalf("json: %v", err)
			}
			if bin == "" {
				return
			}
			path := filepath.Join(dir, tc.name+".json")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, "check", "-c", path)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("sing-box check failed: %v\n%s\n%s", err, out, data)
			}
		})
	}
}

func TestBuildSingBoxProbeConfig(t *testing.T) {
	nodes := []model.Node{
		{ID: "a", Address: "de.example.com", Port: 443, Protocol: "vless", Params: map[string]string{
			"uuid": "11111111-1111-1111-1111-111111111111", "security": "tls", "sni": "de.example.com",
		}},
		{ID: "b", Address: "de.example.com", Port: 8388, Protocol: "shadowsocks", Params: map[string]string{
			"method": "aes-256-gcm", "password": "secret",
		}},
		{ID: "x", Address: "de.example.com", Port: 443, Protocol: "vless", Params: map[string]string{
			"uuid": "11111111-1111-1111-1111-111111111111", "type": "xhttp",
		}},
	}
	data, tags, err := BuildSingBoxProbeConfig(nodes, 10809, 19090, "secret")
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if tags[0] == "" || tags[1] == "" || tags[2] != "" {
		t.Fatalf("unexpected tags: %v", tags)
	}
	bin := os.Getenv("SINGBOX_BIN")
	if bin == "" {
		return
	}
	path := filepath.Join(t.TempDir(), "probe.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, "check", "-c", path).CombinedOutput()
	if err != nil {
		t.Fatalf("probe check failed: %v\n%s\n%s", err, out, data)
	}
}

func TestBuildSingBoxRejectsXHTTP(t *testing.T) {
	_, err := BuildSingBoxConfig(SingBoxBuildOptions{
		TunnelMode: model.TunnelModeProxy,
		PrimaryNode: model.Node{Address: "de.example.com", Port: 443, Protocol: "vless", Params: map[string]string{
			"uuid": "11111111-1111-1111-1111-111111111111", "type": "xhttp", "security": "tls", "sni": "de.example.com",
		}},
	})
	if err == nil {
		t.Fatal("expected xhttp to be rejected by sing-box builder")
	}
}

func tunInbound(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var parsed struct {
		Inbounds []map[string]any `json:"inbounds"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	for _, in := range parsed.Inbounds {
		if in["type"] == "tun" {
			return in
		}
	}
	t.Fatalf("no tun inbound in %s", data)
	return nil
}

func hasIPv6Address(in map[string]any) bool {
	addrs, _ := in["address"].([]any)
	for _, a := range addrs {
		if s, _ := a.(string); strings.Contains(s, ":") {
			return true
		}
	}
	return false
}

// Desktop TUN must capture IPv6 too (dual-stack + strict_route); otherwise
// v6-capable apps bypass the tunnel and leak the real address.
func TestDesktopTunCapturesIPv6WithStrictRoute(t *testing.T) {
	data, err := BuildSingBoxConfig(SingBoxBuildOptions{
		TunnelMode: model.TunnelModeTUN, LocalMixedPort: 10809, ClashAPIPort: 19090, ClashSecret: "s",
		AutoInterface: true,
		PrimaryNode: model.Node{Address: "de.example.com", Port: 443, Protocol: "vless", Params: map[string]string{
			"uuid": "11111111-1111-1111-1111-111111111111", "security": "tls", "sni": "de.example.com",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	in := tunInbound(t, data)
	if !hasIPv6Address(in) || in["auto_route"] != true || in["strict_route"] != true {
		t.Fatalf("desktop tun must be dual-stack with auto_route+strict_route: %v", in)
	}
}

func TestBuildSingBoxLockdownConfig(t *testing.T) {
	data, err := BuildSingBoxLockdownConfig(0)
	if err != nil {
		t.Fatal(err)
	}
	in := tunInbound(t, data)
	if !hasIPv6Address(in) || in["strict_route"] != true {
		t.Fatalf("lockdown tun must be dual-stack strict: %v", in)
	}
	if !strings.Contains(string(data), `"action": "reject"`) {
		t.Fatalf("lockdown must reject non-private traffic: %s", data)
	}
	bin := os.Getenv("SINGBOX_BIN")
	if bin == "" {
		return
	}
	path := filepath.Join(t.TempDir(), "lockdown.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, "check", "-c", path).CombinedOutput(); err != nil {
		t.Fatalf("lockdown check failed: %v\n%s\n%s", err, out, data)
	}
}
