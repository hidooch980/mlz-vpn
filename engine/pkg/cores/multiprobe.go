package cores

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// BuildSingBoxMultiInboundConfig builds a throwaway sing-box config that maps
// every node to its own loopback SOCKS/HTTP (mixed) inbound on ports[i], routed
// to that node's outbound. A tester can then drive real HTTP traffic through
// each node independently and in parallel from a single core process.
//
// ok[i] reports whether node i could be expressed as a sing-box outbound;
// nodes that cannot (for example XHTTP, which needs Xray-core) get no inbound.
func BuildSingBoxMultiInboundConfig(nodes []model.Node, ports []int) ([]byte, []bool, error) {
	if len(nodes) != len(ports) {
		return nil, nil, fmt.Errorf("nodes and ports length mismatch")
	}
	ok := make([]bool, len(nodes))
	inbounds := make([]map[string]any, 0, len(nodes))
	outbounds := make([]map[string]any, 0, len(nodes)+1)
	rules := make([]map[string]any, 0, len(nodes))
	for i, node := range nodes {
		outTag := fmt.Sprintf("out-%d", i)
		obs, err := buildSingBoxNodeOutbounds(outTag, node)
		if err != nil {
			continue
		}
		for _, ob := range obs {
			delete(ob, "domain_resolver")
		}
		inTag := fmt.Sprintf("in-%d", i)
		inbounds = append(inbounds, map[string]any{
			"type":        "mixed",
			"tag":         inTag,
			"listen":      "127.0.0.1",
			"listen_port": ports[i],
		})
		outbounds = append(outbounds, obs...)
		rules = append(rules, map[string]any{"inbound": []string{inTag}, "outbound": outTag})
		ok[i] = true
	}
	if len(inbounds) == 0 {
		return nil, ok, fmt.Errorf("no sing-box compatible nodes")
	}
	// Unmatched traffic is rejected so a misrouted probe can never succeed
	// over the tester's own direct connection.
	outbounds = append(outbounds, map[string]any{"type": "block", "tag": "block"})
	cfg := map[string]any{
		"log": map[string]any{"level": "panic"},
		"dns": map[string]any{
			"servers": []map[string]any{{"type": "local", "tag": "dns-local"}},
			"final":   "dns-local",
		},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"route": map[string]any{
			"rules":                   rules,
			"final":                   "block",
			"default_domain_resolver": "dns-local",
		},
	}
	data, err := json.Marshal(cfg)
	return data, ok, err
}

// BuildXrayMultiInboundConfig is the Xray-core counterpart of
// BuildSingBoxMultiInboundConfig, used for transports sing-box lacks (XHTTP).
// Each node gets an unauthenticated loopback SOCKS inbound on ports[i].
func BuildXrayMultiInboundConfig(nodes []model.Node, ports []int) ([]byte, []bool, error) {
	if len(nodes) != len(ports) {
		return nil, nil, fmt.Errorf("nodes and ports length mismatch")
	}
	ok := make([]bool, len(nodes))
	inbounds := make([]map[string]any, 0, len(nodes))
	outbounds := make([]map[string]any, 0, len(nodes)+1)
	rules := make([]map[string]any, 0, len(nodes))
	for i, node := range nodes {
		settings, err := buildXrayOutboundSettings(node)
		if err != nil {
			continue
		}
		stream, err := buildXrayStreamSettings(node.Params, node.Protocol)
		if err != nil {
			continue
		}
		inTag := fmt.Sprintf("in-%d", i)
		outTag := fmt.Sprintf("out-%d", i)
		inbounds = append(inbounds, map[string]any{
			"tag":      inTag,
			"listen":   "127.0.0.1",
			"port":     ports[i],
			"protocol": "socks",
			"settings": map[string]any{"auth": "noauth", "udp": false},
		})
		outbounds = append(outbounds, map[string]any{
			"tag":            outTag,
			"protocol":       strings.ToLower(node.Protocol),
			"settings":       settings,
			"streamSettings": stream,
		})
		rules = append(rules, map[string]any{"type": "field", "inboundTag": []string{inTag}, "outboundTag": outTag})
		ok[i] = true
	}
	if len(inbounds) == 0 {
		return nil, ok, fmt.Errorf("no xray compatible nodes")
	}
	outbounds = append(outbounds, map[string]any{"tag": "block", "protocol": "blackhole"})
	rules = append(rules, map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": "block"})
	cfg := map[string]any{
		"log":       map[string]any{"loglevel": "none"},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"routing":   map[string]any{"domainStrategy": "AsIs", "rules": rules},
	}
	data, err := json.Marshal(cfg)
	return data, ok, err
}
