package resilience

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// DNSTunnelSettingsFile stores the user's own dnstt server details. MLZ ships
// no default server and no keys: only the user (or a signed feed node) can
// supply a tunnel domain and the server's public key.
const DNSTunnelSettingsFile = "dns-tunnel.v1.json"

// DNSTTResolver is one recursive resolver path for dnstt queries.
type DNSTTResolver struct{ Type, Addr string }

// DefaultDNSTTResolvers are public recursive resolvers tried in order when the
// user did not pick one. They are resolvers, not tunnel servers: the tunnel
// server, domain and key always come from the user or the signed feed.
var DefaultDNSTTResolvers = []DNSTTResolver{
	{Type: "udp", Addr: "178.22.122.100:53"}, // Shecan (domestic)
	{Type: "udp", Addr: "8.8.8.8:53"},
	{Type: "doh", Addr: "https://dns.google/dns-query"},
}

// DNSTunnelSettings configures the dnstt last-resort transport (Windows).
type DNSTunnelSettings struct {
	Enabled bool `json:"enabled"`
	// Domain is the tunnel zone delegated to the dnstt server, e.g. t.example.com.
	Domain string `json:"domain"`
	// PubKey is the dnstt server public key (64 hex characters).
	PubKey string `json:"pubkey"`
	// ResolverType is udp | dot | doh. During shutdowns the ISP's own UDP
	// resolver is usually the only one left, so udp is the recommended value.
	ResolverType string `json:"resolver_type"`
	// Resolver is host:port for udp/dot or a URL for doh. Empty with udp means
	// "use the system resolver" (resolved by the engine at connect time).
	Resolver string `json:"resolver"`
	// Optional credentials for the SOCKS5 proxy the dnstt server forwards to.
	SocksUser string `json:"socks_user,omitempty"`
	SocksPass string `json:"socks_pass,omitempty"`
}

// Validate checks the settings without touching the network.
func (s DNSTunnelSettings) Validate() error {
	domain := strings.TrimSuffix(strings.TrimSpace(s.Domain), ".")
	if !validDNSTunnelDomain(domain) {
		return errors.New("dns tunnel domain must be a valid ASCII/punycode DNS name")
	}
	key := strings.TrimSpace(s.PubKey)
	if len(key) != 64 {
		return errors.New("dns tunnel pubkey must be 64 hex characters")
	}
	if _, err := hex.DecodeString(key); err != nil {
		return errors.New("dns tunnel pubkey must be hex")
	}

	rt := strings.ToLower(strings.TrimSpace(s.ResolverType))
	if rt == "" {
		rt = "udp"
	}
	switch rt {
	case "udp", "dot":
		if rt == "dot" && strings.TrimSpace(s.Resolver) == "" {
			return errors.New("dot resolver address is required")
		}
		if resolver := strings.TrimSpace(s.Resolver); resolver != "" {
			if err := validateResolverAddr(resolver); err != nil {
				return fmt.Errorf("%s resolver: %w", rt, err)
			}
		}
	case "doh":
		u, err := url.Parse(strings.TrimSpace(s.Resolver))
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return errors.New("doh resolver must be a valid https URL without credentials or fragment")
		}
		if port := u.Port(); port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 {
				return errors.New("doh resolver has an invalid port")
			}
		}
	default:
		return errors.New("resolver_type must be udp, dot or doh")
	}
	if (s.SocksUser == "") != (s.SocksPass == "") {
		return errors.New("socks username and password must be supplied together")
	}
	return nil
}

func validDNSTunnelDomain(domain string) bool {
	if domain == "" || len(domain) > 253 {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z') && !(ch >= 'A' && ch <= 'Z') &&
				!(ch >= '0' && ch <= '9') && ch != '-' {
				return false
			}
		}
	}
	return true
}

func validateResolverAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || strings.TrimSpace(host) == "" {
		return errors.New("must be a host:port address")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	return nil
}

// Node converts settings into a dnstt sidecar node.
func (s DNSTunnelSettings) Node() model.Node {
	rt := strings.ToLower(defaultStr(s.ResolverType, "udp"))
	return model.Node{
		ID:       "user-dnstt",
		Name:     "تونل DNS (آخرین راه)",
		Engine:   model.CoreDNSTT,
		Protocol: "dnstt",
		Address:  strings.TrimSpace(s.Domain),
		Port:     53,
		Region:   "XX",
		Tags:     []string{TagDNSTunnel},
		Params: map[string]string{
			"domain":        strings.TrimSpace(s.Domain),
			"pubkey":        strings.ToLower(strings.TrimSpace(s.PubKey)),
			"resolver_type": rt,
			"resolver":      strings.TrimSpace(s.Resolver),
			"socks_user":    s.SocksUser,
			"socks_pass":    s.SocksPass,
		},
	}
}

func defaultStr(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}

// LoadDNSTunnelSettings reads settings from dir; a missing file is not an error.
func LoadDNSTunnelSettings(dir string) (DNSTunnelSettings, error) {
	var s DNSTunnelSettings
	if dir == "" {
		return s, nil
	}
	b, err := os.ReadFile(filepath.Join(dir, DNSTunnelSettingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(b, &s)
	return s, err
}

// SaveDNSTunnelSettings validates (when enabled) and writes settings with 0600 permissions.
func SaveDNSTunnelSettings(dir string, s DNSTunnelSettings) error {
	if s.Enabled {
		if err := s.Validate(); err != nil {
			return err
		}
	}
	if dir == "" {
		return errors.New("no cache dir")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, DNSTunnelSettingsFile)
	// WriteFile's perm argument is ignored when the file already exists.
	// Tighten permissions on every save because the file may contain SOCKS secrets.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(b); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

// DNSTunnelCandidates returns user-configured and feed-provided dnstt nodes.
func DNSTunnelCandidates(s DNSTunnelSettings, feed []model.Node) []model.Node {
	out := make([]model.Node, 0, 4)
	if s.Enabled && s.Validate() == nil {
		rt := strings.ToLower(defaultStr(s.ResolverType, "udp"))
		if rt == "udp" && strings.TrimSpace(s.Resolver) == "" {
			// No resolver given: try a domestic recursive resolver first (most
			// likely to keep working in a shutdown), then foreign ones.
			for i, r := range DefaultDNSTTResolvers {
				c := s
				c.ResolverType, c.Resolver = r.Type, r.Addr
				n := c.Node()
				n.ID = fmt.Sprintf("user-dnstt-%d", i+1)
				out = append(out, n)
			}
		} else {
			out = append(out, s.Node())
		}
	}
	for _, n := range feed {
		if n.Engine != model.CoreDNSTT || n.Params == nil {
			continue
		}
		// Feed nodes are untrusted input until every field used by the
		// sidecar command has passed the same validation as user settings.
		rt := strings.ToLower(strings.TrimSpace(n.Params["resolver_type"]))
		if rt == "" {
			rt = "doh" // legacy feed-node default used by the sidecar adapter
		}
		resolver := strings.TrimSpace(n.Params["resolver"])
		if rt == "doh" && resolver == "" {
			resolver = "https://dns.google/dns-query"
		}
		candidate := DNSTunnelSettings{
			Enabled: true,
			Domain: n.Params["domain"],
			PubKey: n.Params["pubkey"],
			ResolverType: rt,
			Resolver: resolver,
			SocksUser: n.Params["socks_user"],
			SocksPass: n.Params["socks_pass"],
		}
		if candidate.Validate() != nil {
			continue
		}
		out = append(out, n)
	}
	return out
}
