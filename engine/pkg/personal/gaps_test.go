package personal

// Competitor-gap wave locks: pasted Clash YAML / sing-box JSON configs
// are accepted as personal servers with the same insecure-TLS filtering
// as URI configs, and credentials never reach the public view.

import (
	"context"
	"strings"
	"testing"
)

const personalClash = `
proxies:
  - name: My SS
    type: ss
    server: ss.example.com
    port: 8388
    cipher: aes-256-gcm
    password: topsecret
  - name: Insecure
    type: trojan
    server: bad.example.com
    port: 443
    password: pw
    skip-cert-verify: true
`

const personalSingBox = `{"outbounds":[
  {"type":"trojan","tag":"My Trojan","server":"tr.example.com","server_port":443,
   "password":"topsecret","tls":{"enabled":true,"server_name":"tr.example.com"}}
]}`

func TestAddStructuredConfigPaste(t *testing.T) {
	for name, raw := range map[string]string{"clash": personalClash, "singbox": personalSingBox} {
		s := NewStore("")
		pub, err := s.Add(context.Background(), "", KindConfig, raw)
		if err != nil {
			t.Fatalf("%s paste: %v", name, err)
		}
		if pub.NodeCount != 1 {
			t.Fatalf("%s: want 1 node (insecure dropped), got %d", name, pub.NodeCount)
		}
		if strings.Contains(pub.Detail, "topsecret") || strings.Contains(pub.Name, "topsecret") {
			t.Fatalf("%s: credential leaked into public view: %+v", name, pub)
		}
		nodes := s.Nodes()
		if len(nodes) != 1 || !nodes[0].Personal {
			t.Fatalf("%s: personal node missing: %+v", name, nodes)
		}
	}
}

func TestAddStructuredConfigAllInsecureRejected(t *testing.T) {
	s := NewStore("")
	raw := "proxies:\n  - {name: X, type: trojan, server: bad.example.com, port: 443, password: pw, skip-cert-verify: true}\n"
	if _, err := s.Add(context.Background(), "", KindConfig, raw); err == nil {
		t.Fatal("all-insecure structured config must be rejected")
	}
	if s.Count() != 0 {
		t.Fatal("rejected config must not be stored")
	}
}
