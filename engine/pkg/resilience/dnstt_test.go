package resilience

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	feed := []model.Node{
		{ID: "feed-dnstt", Engine: model.CoreDNSTT, Params: map[string]string{"domain": "f.example.com", "pubkey": key64}},
		{ID: "invalid-feed-dnstt", Engine: model.CoreDNSTT, Params: map[string]string{"domain": "bad..example.com", "pubkey": key64}},
		{ID: "other", Engine: model.CoreSingBox},
	}
	// No user settings: only signed-feed nodes. MLZ ships no server defaults.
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

func TestDNSTunnelSettingsRejectMalformedInputs(t *testing.T) {
	base := DNSTunnelSettings{Enabled: true, Domain: "t.example.com", PubKey: key64, ResolverType: "udp", Resolver: "1.1.1.1:53"}
	cases := []struct {
		name string
		edit func(*DNSTunnelSettings)
	}{
		{"empty label", func(s *DNSTunnelSettings) { s.Domain = "t..example.com" }},
		{"leading hyphen", func(s *DNSTunnelSettings) { s.Domain = "-t.example.com" }},
		{"underscore", func(s *DNSTunnelSettings) { s.Domain = "t_bad.example.com" }},
		{"oversized label", func(s *DNSTunnelSettings) { s.Domain = strings.Repeat("a", 64) + ".example.com" }},
		{"invalid UDP port", func(s *DNSTunnelSettings) { s.Resolver = "1.1.1.1:70000" }},
		{"missing UDP port", func(s *DNSTunnelSettings) { s.Resolver = "1.1.1.1" }},
		{"DoH credentials", func(s *DNSTunnelSettings) { s.ResolverType = "doh"; s.Resolver = "https://user:pass@dns.example/dns-query" }},
		{"DoH fragment", func(s *DNSTunnelSettings) { s.ResolverType = "doh"; s.Resolver = "https://dns.example/query#frag" }},
		{"partial SOCKS auth", func(s *DNSTunnelSettings) { s.SocksUser = "user" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := base
			tc.edit(&got)
			if err := got.Validate(); err == nil {
				t.Fatal("expected validation failure")
			}
		})
	}
}

func TestDNSTunnelSettingsAcceptValidResolverForms(t *testing.T) {
	cases := []DNSTunnelSettings{
		{Domain: "t.example.com.", PubKey: key64, ResolverType: "udp", Resolver: "1.1.1.1:53"},
		{Domain: "xn--bcher-kva.example", PubKey: key64, ResolverType: "dot", Resolver: "dns.example:853"},
		{Domain: "t.example.com", PubKey: key64, ResolverType: "doh", Resolver: "https://dns.example/dns-query"},
		{Domain: "t.example.com", PubKey: key64, ResolverType: "udp"},
	}
	for _, s := range cases {
		if err := s.Validate(); err != nil {
			t.Fatalf("valid settings rejected: %+v: %v", s, err)
		}
	}
}

func TestSaveDNSTunnelSettingsTightensExistingFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ACLs are not represented by Go's Unix permission bits; cache-directory ACL must be audited separately")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, DNSTunnelSettingsFile)
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := DNSTunnelSettings{
		Enabled: true, Domain: "t.example.com", PubKey: key64,
		ResolverType: "udp", Resolver: "1.1.1.1:53",
		SocksUser: "alice", SocksPass: "secret",
	}
	if err := SaveDNSTunnelSettings(dir, s); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("settings file permissions = %04o, want 0600", got)
	}
}

