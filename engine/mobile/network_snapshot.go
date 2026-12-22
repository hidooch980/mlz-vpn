package mobile

import (
	"encoding/json"
	"errors"
	"net"
	"strings"
)

// networkSnapshot is produced by Kotlin from ConnectivityManager and
// NetworkInterface. Go cannot enumerate Android interfaces through netlink:
// SELinux denies route dumps to untrusted apps, which used to abort startup.
// The types live in this untagged file (wave 2.5.0) so validation is unit
// tested on every platform, not only in the Android build.
type networkSnapshot struct {
	Default      string                     `json:"default"`
	DefaultIndex int32                      `json:"default_index"`
	Interfaces   []networkInterfaceSnapshot `json:"interfaces"`
}

type networkInterfaceSnapshot struct {
	Name       string   `json:"name"`
	Index      int32    `json:"index"`
	MTU        int32    `json:"mtu"`
	Flags      int32    `json:"flags"`
	Addresses  []string `json:"addresses"`
	DNSServers []string `json:"dns"`
	Type       int32    `json:"type"`
	Metered    bool     `json:"metered"`
}

func parseNetworkSnapshot(raw string) networkSnapshot {
	var snapshot networkSnapshot
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &snapshot)
	}
	return snapshot
}

// errEmptyNetworkSnapshot is shown to the user as-is (Persian).
var errEmptyNetworkSnapshot = errors.New("اطلاعات شبکهٔ گوشی خوانده نشد؛ اتصال اینترنت (وای‌فای یا داده) را بررسی کنید و دوباره تلاش کنید.")

// validateNetworkSnapshot rejects an empty/unusable snapshot before the
// TUN is handed to libbox (wave 2.5.0). Kotlin returns "{}" when
// ConnectivityManager enumeration fails; feeding that to libbox used to
// fail deep inside sing-box with an opaque English error (or worse, a
// tunnel with no underlying network). A usable snapshot has at least one
// up, non-loopback, non-TUN interface carrying an address.
func validateNetworkSnapshot(raw string) (networkSnapshot, error) {
	if strings.TrimSpace(raw) == "" {
		return networkSnapshot{}, errEmptyNetworkSnapshot
	}
	var snapshot networkSnapshot
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return networkSnapshot{}, errEmptyNetworkSnapshot
	}
	for _, iface := range snapshot.Interfaces {
		name := strings.TrimSpace(iface.Name)
		if name == "" || strings.HasPrefix(name, "tun") || strings.HasPrefix(name, "ipsec") {
			continue
		}
		if iface.Flags&int32(net.FlagUp) == 0 || iface.Flags&int32(net.FlagLoopback) != 0 {
			continue
		}
		if len(iface.Addresses) == 0 {
			continue
		}
		return snapshot, nil
	}
	return networkSnapshot{}, errEmptyNetworkSnapshot
}
