package cores

import (
	"encoding/base64"
	"fmt"
	"net/netip"
)

// WARPPeerPublicKey is Cloudflare's published WARP WireGuard peer key. The
// registration response normally carries it; this is only the fallback.
const WARPPeerPublicKey = "bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo="

// WARPProfile is everything sing-box needs to reach Cloudflare WARP through
// its native WireGuard endpoint. It is derived from a locally stored free WARP
// registration and the endpoint picked by the reachability scanner.
type WARPProfile struct {
	PrivateKey    string
	PeerPublicKey string
	AddressV4     string
	AddressV6     string
	Reserved      [3]byte
	Endpoint      netip.AddrPort
	MTU           int
}

// Validate rejects profiles that would produce a config sing-box refuses or a
// tunnel that can never handshake.
func (p WARPProfile) Validate() error {
	if !validWireGuardKey(p.PrivateKey) {
		return fmt.Errorf("warp profile has an invalid private key")
	}
	if !validWireGuardKey(p.PeerPublicKey) {
		return fmt.Errorf("warp profile has an invalid peer public key")
	}
	if p.AddressV4 == "" && p.AddressV6 == "" {
		return fmt.Errorf("warp profile has no interface address")
	}
	if p.AddressV4 != "" {
		if a, err := netip.ParseAddr(p.AddressV4); err != nil || !a.Is4() {
			return fmt.Errorf("warp profile has an invalid IPv4 address %q", p.AddressV4)
		}
	}
	if p.AddressV6 != "" {
		if a, err := netip.ParseAddr(p.AddressV6); err != nil || !a.Is6() {
			return fmt.Errorf("warp profile has an invalid IPv6 address %q", p.AddressV6)
		}
	}
	if !p.Endpoint.IsValid() || p.Endpoint.Port() == 0 {
		return fmt.Errorf("warp profile has no reachable endpoint")
	}
	return nil
}

func validWireGuardKey(k string) bool {
	raw, err := base64.StdEncoding.DecodeString(k)
	return err == nil && len(raw) == 32
}

// buildWARPEndpoint renders a sing-box 1.11+ WireGuard endpoint. The legacy
// "wireguard" outbound was removed in sing-box 1.13, so WARP must be an
// endpoint; endpoints share the outbound tag namespace, which lets the route
// "final", DNS detours and the Clash API health check keep using proxy-out.
func buildWARPEndpoint(tag string, p WARPProfile) (map[string]any, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	mtu := p.MTU
	if mtu <= 0 {
		// 1280 survives the PPPoE/LTE encapsulation common on Iranian ISPs.
		mtu = 1280
	}
	addresses := make([]string, 0, 2)
	if p.AddressV4 != "" {
		addresses = append(addresses, p.AddressV4+"/32")
	}
	if p.AddressV6 != "" {
		addresses = append(addresses, p.AddressV6+"/128")
	}
	peer := map[string]any{
		"address":                       p.Endpoint.Addr().String(),
		"port":                          p.Endpoint.Port(),
		"public_key":                    p.PeerPublicKey,
		"allowed_ips":                   []string{"0.0.0.0/0", "::/0"},
		"persistent_keepalive_interval": 25,
	}
	if p.Reserved != [3]byte{} {
		peer["reserved"] = []int{int(p.Reserved[0]), int(p.Reserved[1]), int(p.Reserved[2])}
	}
	return map[string]any{
		"type":        "wireguard",
		"tag":         tag,
		"system":      false,
		"mtu":         mtu,
		"address":     addresses,
		"private_key": p.PrivateKey,
		"peers":       []map[string]any{peer},
	}, nil
}
