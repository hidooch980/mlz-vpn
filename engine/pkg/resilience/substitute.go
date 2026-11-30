package resilience

import (
	"fmt"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// SubstituteOptions bounds how many clean-IP clones are generated, so the
// Real Delay prober never has to test hundreds of synthetic nodes.
type SubstituteOptions struct {
	PerNode  int // clean IPs per CDN node (default 3)
	MaxNodes int // CDN nodes expanded (default 6)
}

// SubstituteCleanIPs returns nodes plus clean-IP clones of every CDN-fronted
// node. Each clone dials the clean edge IP while keeping the original domain
// as TLS SNI and HTTP Host, which is what lets a CDN route the request to the
// real origin. Originals are kept (OrderForMode ranks clones first).
func SubstituteCleanIPs(nodes []model.Node, clean []CleanIP, opt SubstituteOptions) []model.Node {
	if len(clean) == 0 {
		return nodes
	}
	if opt.PerNode <= 0 {
		opt.PerNode = 3
	}
	if opt.MaxNodes <= 0 {
		opt.MaxNodes = 6
	}
	out := make([]model.Node, 0, len(nodes)+opt.PerNode*opt.MaxNodes)
	expanded := 0
	for _, n := range nodes {
		out = append(out, n)
		if expanded >= opt.MaxNodes || hasTag(n, TagCleanIP) || !IsCDNFronted(n) || !IsCloudflareHTTPSPort(n.Port) {
			continue
		}
		expanded++
		used := map[string]bool{}
		picks := pickForPort(clean, n.Port, opt.PerNode)
		for i, c := range picks {
			if used[c.IP] || c.IP == n.Address {
				continue
			}
			used[c.IP] = true
			out = append(out, cloneWithEdge(n, c, i+1))
		}
	}
	return out
}

// pickForPort prefers IPs measured on the node's own port, then any port
// (Cloudflare edges answer on all its TLS ports).
func pickForPort(clean []CleanIP, port, k int) []CleanIP {
	out := make([]CleanIP, 0, k)
	seen := map[string]bool{}
	for _, pass := range []bool{true, false} {
		for _, c := range clean {
			if len(out) >= k {
				return out
			}
			if seen[c.IP] || (pass && c.Port != port) {
				continue
			}
			seen[c.IP] = true
			out = append(out, c)
		}
	}
	return out
}

func cloneWithEdge(n model.Node, c CleanIP, idx int) model.Node {
	front := n.Address
	params := make(map[string]string, len(n.Params)+3)
	for k, v := range n.Params {
		params[k] = v
	}
	sni := firstNonEmptyStr(params["sni"], params["server_name"], params["host"], front)
	host := firstNonEmptyStr(params["host"], sni)
	params["sni"] = sni
	params["host"] = host
	params["clean_ip_of"] = front
	clone := n
	clone.Params = params
	clone.Address = c.IP
	clone.ID = fmt.Sprintf("%s@cf%d", n.ID, idx)
	clone.Name = fmt.Sprintf("%s • IP تمیز %d", n.Name, idx)
	clone.RawURI = ""
	clone.Tags = append(append([]string{}, n.Tags...), TagCleanIP, TagCDN)
	return clone
}

func firstNonEmptyStr(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// ScanSNIFromNodes returns the SNI of the first CDN-fronted node so scans test
// the same name the tunnel will use (whitelists are often per-SNI).
func ScanSNIFromNodes(nodes []model.Node) string {
	for _, n := range nodes {
		if IsCDNFronted(n) && !hasTag(n, TagCleanIP) {
			if s := firstNonEmptyStr(n.Params["sni"], n.Params["host"]); s != "" {
				return s
			}
			if n.Address != "" && !isIPLiteral(n.Address) {
				return n.Address
			}
		}
	}
	return ""
}

// ApplyAntiDPIHints turns on sing-box TLS ClientHello/record fragmentation for
// non-Reality TLS nodes when SNI filtering is active. Params are copied so the
// fetcher's cached nodes are never mutated.
func ApplyAntiDPIHints(nodes []model.Node, r Result) []model.Node {
	if r.Mode != ModeHeavyDPI && r.Mode != ModeWhitelist && !r.SNIFiltering {
		return nodes
	}
	out := make([]model.Node, len(nodes))
	for i, n := range nodes {
		out[i] = n
		if n.Engine != "" && n.Engine != model.CoreSingBox {
			continue
		}
		switch ClassOf(n) {
		case ClassTLS, ClassCDN, ClassCDNClean:
		default:
			continue
		}
		params := make(map[string]string, len(n.Params)+2)
		for k, v := range n.Params {
			params[k] = v
		}
		if params["tls_fragment"] == "" {
			params["tls_fragment"] = "1"
		}
		if params["tls_record_fragment"] == "" {
			params["tls_record_fragment"] = "1"
		}
		out[i].Params = params
	}
	return out
}
