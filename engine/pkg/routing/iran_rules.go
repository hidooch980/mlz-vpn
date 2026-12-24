// Package routing generates sing-box Split-DNS and direct-bypass rules
// so Iranian domains (.ir, banks, local services) and LAN traffic stay direct.
package routing

// IranDirectSuffixes lists core domestic suffixes bypassed directly before GeoSite rules.
var IranDirectSuffixes = []string{
	".ir",
	".gov.ir",
	".ac.ir",
	".co.ir",
	".sch.ir",
	".org.ir",
	".net.ir",
	".id.ir",
}

// IranPriorityDomains covers critical domestic banking, payment, and daily platforms
// that may use non-.ir TLDs or domestic CDNs.
var IranPriorityDomains = []string{
	"shaparak.ir",
	"shepa.com",
	"zarinpal.com",
	"snapp.ir",
	"tapsi.ir",
	"digikala.com",
	"divar.ir",
	"aparat.com",
	"filimo.com",
	"telewebion.com",
	"bale.ai",
	"eitaa.com",
	"rubika.ir",
}

// IranDirectDomainSuffixes merges IranDirectSuffixes and IranPriorityDomains
// into one de-duplicated domain_suffix list. Priority domains must be suffix
// matches, not exact domain matches: services such as www.digikala.com,
// api.zarinpal.com or cdn.aparat.com would otherwise miss the direct rule
// whenever the geosite-ir rule-set is unavailable.
func IranDirectDomainSuffixes() []string {
	out := make([]string, 0, len(IranDirectSuffixes)+len(IranPriorityDomains))
	seen := make(map[string]struct{}, cap(out))
	for _, list := range [][]string{IranDirectSuffixes, IranPriorityDomains} {
		for _, d := range list {
			if _, ok := seen[d]; ok {
				continue
			}
			seen[d] = struct{}{}
			out = append(out, d)
		}
	}
	return out
}

// DNSConfig matches the sing-box 1.12+ DNS schema. Servers use the typed
// (type/server/server_port) form; the legacy address-string form was removed
// in sing-box 1.14.
type DNSConfig struct {
	Servers  []DNSServer `json:"servers"`
	Rules    []DNSRule   `json:"rules,omitempty"`
	Final    string      `json:"final,omitempty"`
	Strategy string      `json:"strategy,omitempty"`
}

type DNSServer struct {
	Type       string         `json:"type"`
	Tag        string         `json:"tag"`
	Server     string         `json:"server,omitempty"`
	ServerPort int            `json:"server_port,omitempty"`
	Path       string         `json:"path,omitempty"`
	Detour     string         `json:"detour,omitempty"`
	Insecure   bool           `json:"insecure,omitempty"`
	TLS        map[string]any `json:"tls,omitempty"`
}

// SplitDNSOptions selects which encrypted resolver is final (wave 1.2.0).
// Both DoH and DoQ are always configured inside the tunnel; PreferDoQ only
// changes which one answers by default. Domestic lookups keep using the
// Iranian resolver directly, everything else never leaves the tunnel in
// clear text.
type SplitDNSOptions struct {
	PreferDoQ bool
}

type DNSRule struct {
	// Action is empty for ordinary route-to-server rules; "reject" is the
	// ad/malware block (sing-box 1.11+ DNS rule actions).
	Action       string   `json:"action,omitempty"`
	RuleSet      []string `json:"rule_set,omitempty"`
	DomainSuffix []string `json:"domain_suffix,omitempty"`
	Domain       []string `json:"domain,omitempty"`
	// Wave 1.3.0 split tunneling: per-app DNS matchers (sing-box supports
	// process_name/package_name and invert in DNS rules).
	ProcessName []string `json:"process_name,omitempty"`
	PackageName []string `json:"package_name,omitempty"`
	Invert      bool     `json:"invert,omitempty"`
	Server      string   `json:"server,omitempty"`
}

// RouteRule covers both matchers and sing-box 1.11+ rule actions. Action is
// empty for ordinary route-to-outbound rules.
type RouteRule struct {
	Action       string   `json:"action,omitempty"`
	Protocol     string   `json:"protocol,omitempty"`
	Network      []string `json:"network,omitempty"`
	Port         int      `json:"port,omitempty"`
	IPIsPrivate  bool     `json:"ip_is_private,omitempty"`
	RuleSet      []string `json:"rule_set,omitempty"`
	DomainSuffix []string `json:"domain_suffix,omitempty"`
	Domain       []string `json:"domain,omitempty"`
	// Wave 1.3.0 split tunneling: desktop process / Android package match.
	ProcessName []string `json:"process_name,omitempty"`
	PackageName []string `json:"package_name,omitempty"`
	Invert      bool     `json:"invert,omitempty"`
	Outbound    string   `json:"outbound,omitempty"`
}

// BuildIranSplitDNS returns Split-DNS rules keeping domestic lookups on clean
// Iranian DNS while routing global lookups through encrypted DoH inside the proxy.
func BuildIranSplitDNS(proxyOutboundTag string) DNSConfig {
	return BuildIranSplitDNSOptions(proxyOutboundTag, SplitDNSOptions{})
}

// BuildIranSplitDNSOptions is BuildIranSplitDNS with DoH/DoQ selection.
// The DoQ server (type "quic", RFC 9250) and the DoH server (type "https",
// RFC 8484) both detour through the proxy outbound, so foreign DNS is
// encrypted end to end and cannot leak to the ISP resolver.
func BuildIranSplitDNSOptions(proxyOutboundTag string, opts SplitDNSOptions) DNSConfig {
	final := "dns-remote"
	if opts.PreferDoQ {
		final = "dns-remote-doq"
	}
	return DNSConfig{
		Servers: []DNSServer{
			{
				Type:   "https",
				Tag:    "dns-remote",
				Server: "1.1.1.1",
				Path:   "/dns-query",
				Detour: proxyOutboundTag,
				TLS:    map[string]any{"enabled": true, "server_name": "one.one.one.one"},
			},
			{
				Type:       "quic",
				Tag:        "dns-remote-doq",
				Server:     "1.1.1.1",
				ServerPort: 853,
				Detour:     proxyOutboundTag,
				TLS:        map[string]any{"enabled": true, "server_name": "one.one.one.one"},
			},
			{
				Type:   "udp",
				Tag:    "dns-iran-direct",
				Server: "178.22.122.100",
				Detour: "direct",
			},
		},
		Rules: []DNSRule{
			{
				DomainSuffix: IranDirectDomainSuffixes(),
				Server:       "dns-iran-direct",
			},
			{
				RuleSet: []string{"geosite-ir"},
				Server:  "dns-iran-direct",
			},
		},
		Final:    final,
		Strategy: "prefer_ipv4",
	}
}

// BuildIranRouteRules returns ordered sing-box route rules ensuring private LANs
// and Iranian domains/IPs always exit via direct.
func BuildIranRouteRules(proxyOutboundTag string) []RouteRule {
	return []RouteRule{
		{Action: "sniff"},
		{Action: "hijack-dns", Protocol: "dns"},
		{Action: "hijack-dns", Port: 53},
		{
			IPIsPrivate: true,
			Outbound:    "direct",
		},
		{
			DomainSuffix: IranDirectDomainSuffixes(),
			Outbound:     "direct",
		},
		{
			RuleSet:  []string{"geosite-ir", "geoip-ir"},
			Outbound: "direct",
		},
		{
			Outbound: proxyOutboundTag,
		},
	}
}
