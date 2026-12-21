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
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subtest"
)

func TestTestedResultsBecomeSignedRegionTaggedFeed(t *testing.T) {
	n1, _ := parser.ParseURI("vless://11111111-1111-1111-1111-111111111111@de.example.com:443?security=reality&pbk=AbC_x&sni=www.apple.com#%40SomeChannel%20ad")
	n2, _ := parser.ParseURI("trojan://pw@nl.example.com:443?sni=nl.example.com#whatever")
	selected := []subtest.Result{
		{Node: n1, Country: "DE", Transport: "reality", Score: 0.93, OK: true},
		{Node: n2, Country: "NL", Transport: "tcp-tls", Score: 0.31, OK: true},
	}
	nodes := FeedNodesFromResults(selected, false)
	if nodes[0].Region != "DE" || nodes[0].Name != "🇩🇪 DE-01 reality" || nodes[0].Weight != 0.93 {
		t.Fatalf("unexpected node 0: %+v", nodes[0])
	}
	if nodes[1].Weight != 0.5 {
		t.Fatalf("weight must be clamped to >= 0.5, got %v", nodes[1].Weight)
	}
	if len(nodes[0].Tags) != 2 {
		t.Fatalf("a healthy feed must not carry the degraded tag: %v", nodes[0].Tags)
	}
	reparsed, err := parser.ParseURI(nodes[0].RawURI)
	if err != nil || reparsed.Name != "🇩🇪 DE-01 reality" || reparsed.Params["pbk"] != "AbC_x" {
		t.Fatalf("renamed URI must keep config and drop the channel ad: %+v %v", reparsed, err)
	}

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	payload := BuildAndSignFeed(nodes, priv, time.Now())
	if payload.Nodes[0].Region != "DE" || len(payload.Nodes[0].Tags) != 2 || payload.Nodes[0].Tags[1] != "reality" {
		t.Fatalf("feed node lost region/tags: %+v", payload.Nodes[0])
	}
	if err := subscription.VerifyFeedSignature(base64.StdEncoding.EncodeToString(pub), &payload); err != nil {
		t.Fatalf("signature: %v", err)
	}
}

// A thin run is published honestly: every node that passed carries the
// "degraded" tag so the client can tell the user, and nothing that failed
// the test is re-signed.
func TestDegradedRunIsTagged(t *testing.T) {
	n, _ := parser.ParseURI("trojan://pw@nl.example.com:443?sni=nl.example.com#x")
	nodes := FeedNodesFromResults([]subtest.Result{{Node: n, Country: "NL", Transport: "tcp-tls", Score: 0.8, OK: true}}, true)
	if len(nodes) != 1 || !strings.Contains(strings.Join(nodes[0].Tags, ","), DegradedTag) {
		t.Fatalf("degraded nodes must be tagged: %v", nodes[0].Tags)
	}
}

// The feed serializes RawURI, so advertising must be gone from the link
// itself, not only from the parsed Params.
func TestPublishedURIHasNoAdvertising(t *testing.T) {
	n, _ := parser.ParseURI("vless://11111111-1111-1111-1111-111111111111@de.example.com:443?security=tls&type=ws&host=cdn.example.com&path=/?Telegram---PLANB_NET#%40ad")
	nodes := FeedNodesFromResults([]subtest.Result{{Node: n, Country: "DE", Transport: "ws-tls", Score: 0.9, OK: true}}, false)
	raw := strings.ToLower(nodes[0].RawURI)
	if strings.Contains(raw, "telegram") || strings.Contains(raw, "planb") {
		t.Fatalf("published URI still advertises: %s", nodes[0].RawURI)
	}
	re, err := parser.ParseURI(nodes[0].RawURI)
	if err != nil {
		t.Fatal(err)
	}
	if re.Params["path"] != "/" || re.Params["host"] != "cdn.example.com" || re.Params["uuid"] != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("sanitizing must keep the working config: %+v", re.Params)
	}
}
