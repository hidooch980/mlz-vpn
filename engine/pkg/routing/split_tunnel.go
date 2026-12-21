package routing

// Wave 1.3.0 per-app split tunneling.
//
// Safe default: mode "off" — every app uses the tunnel exactly as before.
// "bypass" sends only the selected apps direct; "only" sends only the
// selected apps through the tunnel and everything else direct. Desktop
// matches sing-box process_name, Android matches package_name in the
// generated config and (in Kotlin) VpnService allowed/disallowed
// applications, so the choice is enforced at both layers.
//
// Validation is fail-closed: an app identifier that could smuggle a path,
// wildcard or rule fragment into the generated config is rejected with a
// Persian message instead of being silently dropped or passed through.

import (
	"fmt"
	"regexp"
	"strings"
)

// SplitTunnelMode is the user's per-app routing choice.
type SplitTunnelMode string

const (
	SplitOff    SplitTunnelMode = "off"
	SplitBypass SplitTunnelMode = "bypass" // selected apps go direct
	SplitOnly   SplitTunnelMode = "only"   // only selected apps use the tunnel
)

// MaxSplitApps caps the selection so a corrupt settings file cannot bloat
// the generated sing-box config.
const MaxSplitApps = 100

// SplitTunnelConfig is persisted by the engine and echoed to the UI. Apps
// holds process names on desktop ("chrome.exe") and package names on
// Android ("org.telegram.messenger").
type SplitTunnelConfig struct {
	Mode SplitTunnelMode `json:"mode"`
	Apps []string        `json:"apps,omitempty"`
}

// DefaultSplitTunnel is the safe default: split tunneling off.
func DefaultSplitTunnel() SplitTunnelConfig {
	return SplitTunnelConfig{Mode: SplitOff}
}

// Active reports whether any per-app rule should be generated. A mode with
// no selected apps is inert (never "only nothing through the tunnel",
// which would silently disable the VPN).
func (c SplitTunnelConfig) Active() bool {
	return (c.Mode == SplitBypass || c.Mode == SplitOnly) && len(c.Apps) > 0
}

var androidPackageRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

// selfApps must never be split: bypassing the engine/app itself would leak
// or loop the tunnel's own traffic.
var selfApps = map[string]bool{
	"mlz-engine.exe": true,
	"mlz-engine":     true,
	"mlz vpn.exe":    true,
	"mlzvpn.exe":     true,
	"com.mlzvpn.app": true,
	"sing-box.exe":   true,
	"sing-box":       true,
}

// ValidateAppID checks one process/package identifier.
func ValidateAppID(app string, android bool) error {
	app = strings.TrimSpace(app)
	if app == "" {
		return fmt.Errorf("نام برنامه خالی است")
	}
	if len(app) > 128 {
		return fmt.Errorf("نام برنامه بیش از حد طولانی است")
	}
	if selfApps[strings.ToLower(app)] {
		return fmt.Errorf("برنامهٔ MLZ VPN خودش نمی‌تواند در فهرست تقسیم تونل باشد")
	}
	if android {
		if !androidPackageRe.MatchString(app) {
			return fmt.Errorf("نام پکیج اندروید نامعتبر است: %s", app)
		}
		return nil
	}
	// Desktop process name: plain file name only. Path separators,
	// wildcards and shell/rule metacharacters are rejected fail-closed.
	if strings.ContainsAny(app, `/\:*?"<>|`+"`$;") || strings.Contains(app, "..") {
		return fmt.Errorf("نام پردازه نامعتبر است: %s", app)
	}
	for _, r := range app {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("نام پردازه نامعتبر است")
		}
	}
	return nil
}

// Normalize validates and canonicalises a config: unknown modes and
// invalid app IDs are errors (fail-closed), duplicates collapse
// case-insensitively, order is preserved. Mode off keeps the selection so
// re-enabling restores it, but generates no rules.
func (c SplitTunnelConfig) Normalize(android bool) (SplitTunnelConfig, error) {
	mode := SplitTunnelMode(strings.ToLower(strings.TrimSpace(string(c.Mode))))
	if mode == "" {
		mode = SplitOff
	}
	switch mode {
	case SplitOff, SplitBypass, SplitOnly:
	default:
		return SplitTunnelConfig{}, fmt.Errorf("حالت تقسیم تونل نامعتبر است: %s", c.Mode)
	}
	if len(c.Apps) > MaxSplitApps {
		return SplitTunnelConfig{}, fmt.Errorf("حداکثر %d برنامه می‌تواند انتخاب شود", MaxSplitApps)
	}
	seen := map[string]bool{}
	apps := make([]string, 0, len(c.Apps))
	for _, raw := range c.Apps {
		app := strings.TrimSpace(raw)
		if err := ValidateAppID(app, android); err != nil {
			return SplitTunnelConfig{}, err
		}
		key := strings.ToLower(app)
		if seen[key] {
			continue
		}
		seen[key] = true
		apps = append(apps, app)
	}
	return SplitTunnelConfig{Mode: mode, Apps: apps}, nil
}

// SplitRules returns the route rules to insert before (pre) and after
// (post) the Iran-direct rules, plus the route final outbound.
//
//   - bypass: selected apps direct (pre, so they win over the proxy
//     final); everything else keeps the tunnel final.
//   - only: selected apps proxy (post, so Iranian/banking domains of a
//     selected app still go direct); the final flips to direct.
func SplitRules(c SplitTunnelConfig, proxyTag string, android bool) (pre, post []RouteRule, final string) {
	final = proxyTag
	if !c.Active() {
		return nil, nil, final
	}
	rule := RouteRule{}
	if android {
		rule.PackageName = append([]string(nil), c.Apps...)
	} else {
		rule.ProcessName = append([]string(nil), c.Apps...)
	}
	switch c.Mode {
	case SplitBypass:
		rule.Outbound = "direct"
		return []RouteRule{rule}, nil, proxyTag
	case SplitOnly:
		rule.Outbound = proxyTag
		return nil, []RouteRule{rule}, "direct"
	}
	return nil, nil, final
}

// SplitDNSRule keeps DNS consistent with the split choice: a bypassed
// app resolves direct (its traffic is outside the tunnel by the user's
// choice), and in only-mode every non-selected app resolves direct
// instead of leaking its lookups into the tunnel. Selected apps in
// only-mode keep the encrypted in-tunnel resolvers.
func SplitDNSRule(c SplitTunnelConfig, android bool) (DNSRule, bool) {
	if !c.Active() {
		return DNSRule{}, false
	}
	rule := DNSRule{Server: "dns-iran-direct"}
	if android {
		rule.PackageName = append([]string(nil), c.Apps...)
	} else {
		rule.ProcessName = append([]string(nil), c.Apps...)
	}
	if c.Mode == SplitOnly {
		rule.Invert = true
	}
	return rule, true
}
