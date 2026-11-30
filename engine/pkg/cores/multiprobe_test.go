package cores

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

const testUUID = "11111111-1111-1111-1111-111111111111"

func multiProbeNodes() []model.Node {
	return []model.Node{
		{Protocol: "vless", Address: "r.example.com", Port: 443, Params: map[string]string{
			"uuid": testUUID, "security": "reality", "pbk": "un_9X4oh5ODWIcXl_jiuUaox4XOJE7oZpSPWGb46tRI", "sid": "07a6", "sni": "www.apple.com", "type": "tcp", "flow": "xtls-rprx-vision"}},
		{Protocol: "trojan", Address: "t.example.com", Port: 443, Params: map[string]string{"password": "pw", "type": "ws", "path": "/ws", "host": "cdn.example.com"}},
		{Protocol: "hysteria2", Address: "h.example.com", Port: 443, Params: map[string]string{"password": "pw", "sni": "h.example.com"}},
		{Protocol: "vless", Address: "x.example.com", Port: 443, Engine: model.CoreXray, Params: map[string]string{"uuid": testUUID, "security": "tls", "type": "xhttp", "path": "/x"}},
	}
}

func TestBuildSingBoxMultiInboundConfig(t *testing.T) {
	nodes := multiProbeNodes()
	ports := []int{21001, 21002, 21003, 21004}
	data, ok, err := BuildSingBoxMultiInboundConfig(nodes, ports)
	if err != nil {
		t.Fatal(err)
	}
	if !ok[0] || !ok[1] || !ok[2] || ok[3] {
		t.Fatalf("XHTTP must be skipped by sing-box, others kept: %v", ok)
	}
	var cfg struct {
		Inbounds []map[string]any `json:"inbounds"`
		Route    struct {
			Rules []map[string]any `json:"rules"`
			Final string           `json:"final"`
		} `json:"route"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Inbounds) != 3 || len(cfg.Route.Rules) != 3 || cfg.Route.Final != "block" {
		t.Fatalf("want 3 inbounds/rules and a block final, got %d/%d/%q", len(cfg.Inbounds), len(cfg.Route.Rules), cfg.Route.Final)
	}
	if bin := os.Getenv("SINGBOX_BIN"); bin != "" {
		path := filepath.Join(t.TempDir(), "multi.json")
		_ = os.WriteFile(path, data, 0o600)
		if out, err := exec.Command(bin, "check", "-c", path).CombinedOutput(); err != nil {
			t.Fatalf("sing-box check: %v\n%s", err, out)
		}
	}
}

func TestBuildXrayMultiInboundConfig(t *testing.T) {
	nodes := multiProbeNodes()
	ports := []int{21011, 21012, 21013, 21014}
	data, ok, err := BuildXrayMultiInboundConfig(nodes, ports)
	if err != nil {
		t.Fatal(err)
	}
	if !ok[3] || ok[2] {
		t.Fatalf("Xray must take XHTTP and skip hysteria2: %v", ok)
	}
	if bin := os.Getenv("XRAY_BIN"); bin != "" {
		path := filepath.Join(t.TempDir(), "multi.json")
		_ = os.WriteFile(path, data, 0o600)
		if out, err := exec.Command(bin, "run", "-test", "-c", path).CombinedOutput(); err != nil {
			t.Fatalf("xray -test: %v\n%s", err, out)
		}
	}
}
