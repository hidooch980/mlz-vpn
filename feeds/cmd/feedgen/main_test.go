package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/parser"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

func TestBuildAndSignFeedRoundtrip(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}

	nodes := parser.ParseSubscriptionText("hysteria2://pw@nl.example.com:443#NL-1\nvless://11111111-1111-1111-1111-111111111111@de.example.com:443?type=xhttp#DE-1")
	payload := BuildAndSignFeed(nodes, priv, time.Now())

	if len(payload.Nodes) != 2 {
		t.Fatalf("expected 2 feed nodes, got %d", len(payload.Nodes))
	}
	if err := subscription.VerifyFeedSignature(base64.StdEncoding.EncodeToString(pub), &payload); err != nil {
		t.Fatalf("VerifyFeedSignature failed on generated feed: %v", err)
	}
}

func TestBuildAndSignFeedFillsRegionFromFlag(t *testing.T) {
	nodes := parser.ParseSubscriptionText("hysteria2://pw@de.example.com:443#%F0%9F%87%A9%F0%9F%87%AA%20DE-1\nhysteria2://pw@x.example.com:443#no-flag")
	payload := BuildAndSignFeed(nodes, nil, time.Now())
	if len(payload.Nodes) != 2 {
		t.Fatalf("expected 2 feed nodes, got %d", len(payload.Nodes))
	}
	if payload.Nodes[0].Region != "DE" || payload.Nodes[1].Region != "" {
		t.Fatalf("unexpected regions: %q, %q", payload.Nodes[0].Region, payload.Nodes[1].Region)
	}
}

func TestAppendUniqueVerifiedNodesDropsInsecureAndCaps(t *testing.T) {
	nodes := parser.ParseSubscriptionText(strings.Join([]string{
		"hysteria2://pw@a.example.com:443?insecure=1#bad",
		"hysteria2://pw@b.example.com:443?insecure=0&sni=b.example.com#ok",
		"hysteria2://pw@b.example.com:443?sni=b.example.com#dup",
		"trojan://pw@c.example.com:443?allowInsecure=1#bad2",
		"vless://11111111-1111-1111-1111-111111111111@d.example.com:443?security=tls&sni=d.example.com#ok2",
		"vless://11111111-1111-1111-1111-111111111111@e.example.com:443?security=tls&sni=e.example.com#over-limit",
	}, "\n"))
	seen := map[string]struct{}{}
	got, dropped := appendUniqueVerifiedNodes(nil, seen, nodes, 2)
	if dropped != 2 {
		t.Fatalf("expected 2 insecure nodes dropped, got %d", dropped)
	}
	if len(got) != 2 || got[0].Address != "b.example.com" || got[1].Address != "d.example.com" {
		t.Fatalf("unexpected kept nodes: %+v", got)
	}
	got, _ = appendUniqueVerifiedNodes(got, seen, nodes, 2)
	if len(got) != 2 {
		t.Fatalf("limit must hold across sources, got %d", len(got))
	}
}
