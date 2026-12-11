package cores

import (
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// buildDNSTTArgs maps a dnstt node to dnstt-client flags:
//
//	dnstt-client (-udp ADDR | -dot ADDR | -doh URL) -pubkey HEX DOMAIN LOCALADDR
//
// resolver_type udp is the shutdown-friendly choice (the ISP recursive
// resolver is often the only path left); doh stays the default for feed nodes
// that only set "doh" (backwards compatible).
func buildDNSTTArgs(listenAddr string, target model.Node) ([]string, error) {
	p := target.Params
	domain := strings.TrimSpace(p["domain"])
	pubkey := strings.TrimSpace(p["pubkey"])
	if domain == "" || pubkey == "" {
		return nil, fmt.Errorf("dnstt requires domain and pubkey")
	}
	if len(pubkey) != 64 {
		return nil, fmt.Errorf("dnstt pubkey must be 64 hexadecimal characters")
	}
	if _, err := hex.DecodeString(pubkey); err != nil {
		return nil, fmt.Errorf("dnstt pubkey must be hexadecimal: %w", err)
	}
	if !validDNSTTDomain(domain) {
		return nil, fmt.Errorf("dnstt domain is invalid")
	}

	resolver := strings.TrimSpace(p["resolver"])
	resolverType := strings.ToLower(strings.TrimSpace(p["resolver_type"]))
	if resolverType == "" {
		resolverType = "doh" // backwards-compatible feed default
	}
	var transport []string
	switch resolverType {
	case "udp", "dot":
		if resolver == "" {
			return nil, fmt.Errorf("dnstt %s mode requires a resolver address", resolverType)
		}
		if err := validDNSTTResolverAddr(resolver); err != nil {
			return nil, fmt.Errorf("dnstt %s resolver: %w", resolverType, err)
		}
		flag := "-udp"
		if resolverType == "dot" {
			flag = "-dot"
		}
		transport = []string{flag, resolver}
	case "doh":
		doh := firstNonEmpty(resolver, p["doh"], "https://dns.google/dns-query")
		u, err := url.Parse(doh)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return nil, fmt.Errorf("dnstt doh resolver must be a valid https URL without credentials or fragment")
		}
		if port := u.Port(); port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 {
				return nil, fmt.Errorf("dnstt doh resolver has an invalid port")
			}
		}
		transport = []string{"-doh", doh}
	default:
		return nil, fmt.Errorf("dnstt resolver_type must be udp, dot or doh")
	}
	args := append(transport, "-pubkey", pubkey)
	if fp := strings.TrimSpace(p["utls"]); fp != "" {
		args = append(args, "-utls", fp)
	}
	return append(args, domain, listenAddr), nil
}

func dnsttSocksCredentials(target model.Node) (string, string) {
	return target.Params["socks_user"], target.Params["socks_pass"]
}


func validDNSTTDomain(domain string) bool {
	domain = strings.TrimSuffix(strings.TrimSpace(domain), ".")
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

func validDNSTTResolverAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || strings.TrimSpace(host) == "" {
		return fmt.Errorf("must be a host:port address")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	return nil
}

// pinnedDNSTTClientSHA256 is the SHA-256 of the dnstt-client.exe built and
// bundled by the release workflow, injected with
//
//	-ldflags "-X github.com/mlz-vpn/mlz-vpn/engine/pkg/cores.pinnedDNSTTClientSHA256=..."
//
// Like the sing-box/Xray digests of the elevated runner, a release build
// refuses to start a bundled sidecar whose digest differs. Dev builds without
// a digest only get the install-directory restriction.
var pinnedDNSTTClientSHA256 string

// bundledSidecarSHA256 maps a bundled sidecar base name to its pinned digest.
func bundledSidecarSHA256(base string) string {
	switch base {
	case "dnstt-client":
		return strings.ToLower(strings.TrimSpace(pinnedDNSTTClientSHA256))
	}
	return ""
}

// verifyBundledSidecar checks a bundled sidecar against its pinned digest.
func verifyBundledSidecar(base, path string) error {
	if want := bundledSidecarSHA256(base); want != "" {
		if err := verifyFileSHA256(path, want); err != nil {
			return fmt.Errorf("refusing to launch bundled sidecar %s: %w", filepath.Base(path), err)
		}
	}
	return nil
}

// bundledSidecarPath finds sidecars shipped by the installer in <exe>/cores.
func bundledSidecarPath(name string) string {
	if name == "" {
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	p := filepath.Join(filepath.Dir(exe), "cores", name)
	if info, err := os.Stat(p); err == nil && !info.IsDir() {
		return p
	}
	return ""
}
