package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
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
	nodes := FeedNodesFromResults(selected)
	if nodes[0].Region != "DE" || nodes[0].Name != "🇩🇪 DE-01 reality" || nodes[0].Weight != 0.93 {
		t.Fatalf("unexpected node 0: %+v", nodes[0])
	}
	if nodes[1].Weight != 0.5 {
		t.Fatalf("weight must be clamped to >= 0.5, got %v", nodes[1].Weight)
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
