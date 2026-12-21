package orchestrator

import (
	"fmt"
	"strconv"
	"strings"
)

// Wave 2.0.0: system-proxy plans for Linux (GNOME gsettings) and macOS
// (networksetup). The plans are pure data so they are unit-tested on any
// host; sysproxy_linux.go / sysproxy_darwin.go only execute them and
// snapshot/restore the user's previous settings exactly like Windows.

// Indirection so tests never touch the host's real proxy settings
// (wave 2.0.0 made Linux/macOS apply real; CI runners have no desktop).
var (
	applySystemProxyFn = ApplySystemProxy
	clearSystemProxyFn = ClearSystemProxy
)

type proxyCommand struct {
	name string
	args []string
}

func (c proxyCommand) String() string {
	return c.name + " " + strings.Join(c.args, " ")
}

// gnomeProxySnapshot is the user's pre-existing GNOME proxy configuration.
type gnomeProxySnapshot struct {
	mode       string // none | manual | auto
	httpHost   string
	httpPort   string
	httpsHost  string
	httpsPort  string
	socksHost  string
	socksPort  string
	ignoreHost string
}

func gsettingsGet(schema, key string) proxyCommand {
	return proxyCommand{"gsettings", []string{"get", schema, key}}
}

func gsettingsSet(schema, key, value string) proxyCommand {
	return proxyCommand{"gsettings", []string{"set", schema, key, value}}
}

const (
	gnomeProxySchema      = "org.gnome.system.proxy"
	gnomeProxyHTTPSchema  = "org.gnome.system.proxy.http"
	gnomeProxyHTTPSSchema = "org.gnome.system.proxy.https"
	gnomeProxySOCKSSchema = "org.gnome.system.proxy.socks"
)

// gnomeSnapshotCommands lists the reads needed to restore later.
func gnomeSnapshotCommands() []proxyCommand {
	return []proxyCommand{
		gsettingsGet(gnomeProxySchema, "mode"),
		gsettingsGet(gnomeProxyHTTPSchema, "host"),
		gsettingsGet(gnomeProxyHTTPSchema, "port"),
		gsettingsGet(gnomeProxyHTTPSSchema, "host"),
		gsettingsGet(gnomeProxyHTTPSSchema, "port"),
		gsettingsGet(gnomeProxySOCKSSchema, "host"),
		gsettingsGet(gnomeProxySOCKSSchema, "port"),
		gsettingsGet(gnomeProxySchema, "ignore-hosts"),
	}
}

// parseGsettingsValue strips gsettings' quoting ('manual', ['a', 'b']).
func parseGsettingsValue(out string) string {
	v := strings.TrimSpace(out)
	v = strings.Trim(v, "'")
	return v
}

func gnomeSnapshotFromOutputs(outs []string) gnomeProxySnapshot {
	get := func(i int) string {
		if i < len(outs) {
			return parseGsettingsValue(outs[i])
		}
		return ""
	}
	mode := get(0)
	if mode == "" {
		mode = "none"
	}
	return gnomeProxySnapshot{
		mode: mode, httpHost: get(1), httpPort: get(2),
		httpsHost: get(3), httpsPort: get(4),
		socksHost: get(5), socksPort: get(6), ignoreHost: get(7),
	}
}

// gnomeApplyCommands points GNOME at the local mixed inbound. Iranian and
// local destinations bypass the proxy, mirroring the Windows override.
func gnomeApplyCommands(port int) []proxyCommand {
	p := strconv.Itoa(port)
	return []proxyCommand{
		gsettingsSet(gnomeProxyHTTPSchema, "host", "127.0.0.1"),
		gsettingsSet(gnomeProxyHTTPSchema, "port", p),
		gsettingsSet(gnomeProxyHTTPSSchema, "host", "127.0.0.1"),
		gsettingsSet(gnomeProxyHTTPSSchema, "port", p),
		gsettingsSet(gnomeProxySOCKSSchema, "host", "127.0.0.1"),
		gsettingsSet(gnomeProxySOCKSSchema, "port", p),
		gsettingsSet(gnomeProxySchema, "ignore-hosts",
			"['localhost', '127.0.0.0/8', '10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', '*.ir']"),
		gsettingsSet(gnomeProxySchema, "mode", "manual"),
	}
}

func gnomeRestoreCommands(s gnomeProxySnapshot) []proxyCommand {
	ignore := s.ignoreHost
	if ignore == "" {
		ignore = "['localhost', '127.0.0.0/8', '::1']"
	} else if !strings.HasPrefix(ignore, "[") {
		ignore = "[" + ignore + "]"
	}
	return []proxyCommand{
		gsettingsSet(gnomeProxySchema, "mode", s.mode),
		gsettingsSet(gnomeProxyHTTPSchema, "host", s.httpHost),
		gsettingsSet(gnomeProxyHTTPSchema, "port", orZero(s.httpPort)),
		gsettingsSet(gnomeProxyHTTPSSchema, "host", s.httpsHost),
		gsettingsSet(gnomeProxyHTTPSSchema, "port", orZero(s.httpsPort)),
		gsettingsSet(gnomeProxySOCKSSchema, "host", s.socksHost),
		gsettingsSet(gnomeProxySOCKSSchema, "port", orZero(s.socksPort)),
		gsettingsSet(gnomeProxySchema, "ignore-hosts", ignore),
	}
}

func orZero(v string) string {
	if _, err := strconv.Atoi(strings.TrimSpace(v)); err != nil {
		return "0"
	}
	return strings.TrimSpace(v)
}

// ── macOS networksetup ────────────────────────────────────────────────────

// macProxyState is one service's prior proxy setting for one protocol.
type macProxyState struct {
	enabled bool
	server  string
	port    string
}

// parseNetworkServices parses `networksetup -listallnetworkservices`:
// the first line is a legend, disabled services are prefixed with '*'.
func parseNetworkServices(out string) []string {
	var services []string
	for i, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if i == 0 || line == "" || strings.HasPrefix(line, "*") {
			continue
		}
		services = append(services, line)
	}
	return services
}

// parseMacProxyState parses `networksetup -getwebproxy <service>` output.
func parseMacProxyState(out string) macProxyState {
	var st macProxyState
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "Enabled":
			st.enabled = strings.EqualFold(v, "Yes")
		case "Server":
			st.server = v
		case "Port":
			st.port = v
		}
	}
	return st
}

var macProxyKinds = []struct{ set, state string }{
	{"-setwebproxy", "-setwebproxystate"},
	{"-setsecurewebproxy", "-setsecurewebproxystate"},
	{"-setsocksfirewallproxy", "-setsocksfirewallproxystate"},
}

func macApplyCommands(service string, port int) []proxyCommand {
	p := strconv.Itoa(port)
	cmds := make([]proxyCommand, 0, len(macProxyKinds)*2)
	for _, k := range macProxyKinds {
		cmds = append(cmds,
			proxyCommand{"networksetup", []string{k.set, service, "127.0.0.1", p}},
			proxyCommand{"networksetup", []string{k.state, service, "on"}},
		)
	}
	cmds = append(cmds, proxyCommand{"networksetup", []string{
		"-setproxybypassdomains", service,
		"localhost", "127.0.0.1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "*.ir",
	}})
	return cmds
}

// macRestoreCommands restores one protocol of one service. states maps the
// set-flag (e.g. -setwebproxy) to the prior state; bypass domains are left
// as-is because networksetup cannot report "unset" distinctly and the
// bypass list only ever widens direct routing for local/.ir hosts.
func macRestoreCommands(service string, states map[string]macProxyState) []proxyCommand {
	var cmds []proxyCommand
	for _, k := range macProxyKinds {
		st, ok := states[k.set]
		if !ok {
			continue
		}
		if st.server != "" {
			cmds = append(cmds, proxyCommand{"networksetup",
				[]string{k.set, service, st.server, orZero(st.port)}})
		}
		onOff := "off"
		if st.enabled {
			onOff = "on"
		}
		cmds = append(cmds, proxyCommand{"networksetup",
			[]string{k.state, service, onOff}})
	}
	return cmds
}

func validateProxyPort(port int) error {
	if port <= 0 || port > 65535 {
		return fmt.Errorf("invalid local proxy port %d", port)
	}
	return nil
}
