package orchestrator

import (
	"strings"
	"testing"
)

// Tests must never touch the host desktop's real proxy settings.
func init() {
	applySystemProxyFn = func(int) error { return nil }
	clearSystemProxyFn = func() error { return nil }
}

func TestGnomeApplyAndRestorePlans(t *testing.T) {
	apply := gnomeApplyCommands(10809)
	joined := ""
	for _, c := range apply {
		joined += c.String() + "\n"
	}
	for _, want := range []string{
		"gsettings set org.gnome.system.proxy.http host 127.0.0.1",
		"gsettings set org.gnome.system.proxy.https port 10809",
		"gsettings set org.gnome.system.proxy.socks port 10809",
		"*.ir",
		"gsettings set org.gnome.system.proxy mode manual",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("apply plan missing %q in:\n%s", want, joined)
		}
	}
	// Mode is set last so apps never see a half-written manual proxy.
	if !strings.HasSuffix(strings.TrimSpace(joined),
		"gsettings set org.gnome.system.proxy mode manual") {
		t.Errorf("mode must be applied last:\n%s", joined)
	}

	snap := gnomeSnapshotFromOutputs([]string{
		"'none'\n", "''\n", "0\n", "''\n", "0\n", "''\n", "0\n",
		"['localhost', '127.0.0.0/8', '::1']\n",
	})
	if snap.mode != "none" {
		t.Fatalf("snapshot mode = %q", snap.mode)
	}
	restore := gnomeRestoreCommands(snap)
	if restore[0].String() != "gsettings set org.gnome.system.proxy mode none" {
		t.Errorf("restore must set mode first, got %s", restore[0])
	}
}

func TestMacProxyPlansAndParsing(t *testing.T) {
	services := parseNetworkServices(
		"An asterisk (*) denotes that a network service is disabled.\nWi-Fi\n*Bluetooth PAN\nEthernet\n")
	if len(services) != 2 || services[0] != "Wi-Fi" || services[1] != "Ethernet" {
		t.Fatalf("services = %v", services)
	}
	st := parseMacProxyState("Enabled: Yes\nServer: proxy.example.com\nPort: 8080\nAuthenticated Proxy Enabled: 0\n")
	if !st.enabled || st.server != "proxy.example.com" || st.port != "8080" {
		t.Fatalf("state = %+v", st)
	}
	apply := macApplyCommands("Wi-Fi", 10809)
	joined := ""
	for _, c := range apply {
		joined += c.String() + "\n"
	}
	for _, want := range []string{
		"networksetup -setwebproxy Wi-Fi 127.0.0.1 10809",
		"networksetup -setsecurewebproxystate Wi-Fi on",
		"networksetup -setsocksfirewallproxy Wi-Fi 127.0.0.1 10809",
		"-setproxybypassdomains Wi-Fi",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("mac apply plan missing %q in:\n%s", want, joined)
		}
	}
	restore := macRestoreCommands("Wi-Fi", map[string]macProxyState{
		"-setwebproxy": {enabled: false},
	})
	foundOff := false
	for _, c := range restore {
		if c.String() == "networksetup -setwebproxystate Wi-Fi off" {
			foundOff = true
		}
	}
	if !foundOff {
		t.Errorf("restore must turn previously-off proxy off: %v", restore)
	}
	if err := validateProxyPort(0); err == nil {
		t.Error("port 0 must be rejected")
	}
	if err := validateProxyPort(10809); err != nil {
		t.Errorf("valid port rejected: %v", err)
	}
}
