package resilience

import (
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

const key64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestDNSTunnelSettingsValidateAndPersist(t *testing.T) {
	bad := []DNSTunnelSettings{
		{Enabled: true, PubKey: key64},
		{Enabled: true, Domain: "t.example.com", PubKey: "abc"},
		{Enabled: true, Domain: "t.example.com", PubKey: key64, ResolverType: "doh", Resolver: "dns.google"},
		{Enabled: true, Domain: "t.example.com", PubKey: key64, ResolverType: "tcp"},
	}
	for _, s := range bad {
		if s.Validate() == nil {
			t.Fatalf("expected invalid: %+v", s)
		}
	}
	dir := t.TempDir()
	if err := SaveDNSTunnelSettings(dir, bad[0]); err == nil {
		t.Fatal("invalid enabled settings must not be saved")
	}
	good := DNSTunnelSettings{Enabled: true, Domain: "t.example.com", PubKey: key64, ResolverType: "udp", Resolver: "10.202.10.10:53"}
	if err := SaveDNSTunnelSettings(dir, good); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDNSTunnelSettings(dir)
	if err != nil || got != good {
		t.Fatalf("roundtrip: %+v %v", got, err)
	}
	empty, err := LoadDNSTunnelSettings(t.TempDir())
	if err != nil || empty.Enabled {
		t.Fatal("missing file means disabled, not an error")
	}
}

func TestDNSTunnelCandidates(t *testing.T) {
	feed := []model.Node{{ID: "feed-dnstt", Engine: model.CoreDNSTT, Params: map[string]string{"domain": "f.example.com", "pubkey": key64}},
		{ID: "other", Engine: model.CoreSingBox}}
	// No user settings: only signed-feed nodes. SHAH ships no server defaults.
	if c := DNSTunnelCandidates(DNSTunnelSettings{}, feed); len(c) != 1 || c[0].ID != "feed-dnstt" {
		t.Fatalf("got %v", c)
	}
	s := DNSTunnelSettings{Enabled: true, Domain: "t.example.com", PubKey: key64}
	c := DNSTunnelCandidates(s, nil)
	if len(c) != len(DefaultDNSTTResolvers) {
		t.Fatalf("expected one candidate per default resolver, got %d", len(c))
	}
	if c[0].Params["resolver"] != "178.22.122.100:53" || c[0].Params["resolver_type"] != "udp" || ClassOf(c[0]) != ClassDNSTunnel {
		t.Fatalf("first candidate should use the domestic UDP resolver: %+v", c[0])
	}
	s.Resolver = "192.168.1.1:53"
	if c := DNSTunnelCandidates(s, nil); len(c) != 1 || c[0].Params["resolver"] != "192.168.1.1:53" {
		t.Fatalf("explicit resolver: %v", c)
	}
}
