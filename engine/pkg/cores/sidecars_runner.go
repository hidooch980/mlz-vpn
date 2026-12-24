package cores

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// BuildSidecarCommand builds CLI flags for launching modular Tier 1-3 sidecars
// bound to a local loopback SOCKS5 endpoint for chaining under sing-box.
func BuildSidecarCommand(kind model.CoreKind, listenAddr, user, pass string, target model.Node) ([]string, error) {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return nil, fmt.Errorf("invalid listen addr %q: %w", listenAddr, err)
	}

	switch kind {
	case model.CoreByeDPI:
		// ByeDPI (ciadpi): rootless TCP/TLS DPI desync SOCKS5 proxy. The
		// strategy comes from the byedpi:// node or byedpi_* params.
		return byeDPIArgs(host, port, target.Params), nil
	case model.CoreSpoofDPI:
		return []string{"--addr", host, "--port", port, "--enable-doh"}, nil
	case model.CoreNaiveProxy:
		if target.Address == "" {
			return nil, fmt.Errorf("naiveproxy requires target node address")
		}
		// The upstream credentials are the node's, not the local SOCKS
		// credentials (user/pass above authenticate sing-box -> sidecar).
		scheme := "https"
		if truthy(target.Params["quic"]) {
			scheme = "quic"
		}
		upstream := fmt.Sprintf("%s://%s:%s@%s:%d", scheme,
			target.Params["username"], target.Params["password"], target.Address, target.Port)
		return []string{"--listen=socks://" + listenAddr, "--proxy=" + upstream}, nil
	case model.CoreArti:
		return []string{"proxy", "--socks-port", listenAddr}, nil
	case model.CorePsiphon:
		return []string{"-listenInterface", host, "-socksProxyPort", port}, nil
	case model.CoreBrook:
		if target.Address == "" {
			return nil, fmt.Errorf("brook requires target server")
		}
		return []string{"client", "--socks5", listenAddr, "--server", net.JoinHostPort(target.Address, fmt.Sprint(target.Port)), "--password", target.Params["password"]}, nil
	case model.CoreGost:
		args := []string{"-L", fmt.Sprintf("socks5://%s:%s@%s", user, pass, listenAddr)}
		if target.Address != "" {
			args = append(args, "-F", fmt.Sprintf("relay+tls://%s:%d", target.Address, target.Port))
		}
		return args, nil
	case model.CoreWSTunnel:
		if target.Address == "" {
			return nil, fmt.Errorf("wstunnel requires remote wss host")
		}
		return []string{"client", "-L", "socks5://" + listenAddr, fmt.Sprintf("wss://%s:%d", target.Address, target.Port)}, nil
	case model.CoreChisel:
		if target.Address == "" {
			return nil, fmt.Errorf("chisel requires remote server")
		}
		return []string{"client", fmt.Sprintf("https://%s:%d", target.Address, target.Port), fmt.Sprintf("%s:socks", listenAddr)}, nil
	case model.CoreDNSTT:
		return buildDNSTTArgs(listenAddr, target) // dnstt.go (feat/shutdown-resilience)
	case model.CoreMieru:
		return []string{"apply", "socks5", listenAddr}, nil
	case model.CoreJuicity:
		return []string{"run", "-l", listenAddr}, nil
	case model.CoreLyrebird:
		return []string{"-addr", listenAddr}, nil
	case model.CoreCloak:
		return []string{"-l", host, "-p", port}, nil
	case model.CoreTrojanGo:
		return []string{"-client", "-local-addr", host, "-local-port", port}, nil
	case model.CoreLantern:
		return []string{"-addr", listenAddr}, nil
	case model.CoreKcptun:
		if target.Address == "" {
			return nil, fmt.Errorf("kcptun requires target server")
		}
		return []string{"-l", listenAddr, "-r", net.JoinHostPort(target.Address, fmt.Sprint(target.Port)), "-mode", "fast2"}, nil
	case model.CoreGoodbyeDPI:
		return []string{"-9", "--dns-addr", "1.1.1.1", "--dns-port", "853"}, nil
	case model.CoreZapret:
		return []string{"--dpi-desync=fake,split2", "--dpi-desync-ttl=5"}, nil
	case model.CoreUDP2Raw:
		if target.Address == "" {
			return nil, fmt.Errorf("udp2raw requires target server")
		}
		return []string{"-c", "-l", listenAddr, "-r", net.JoinHostPort(target.Address, fmt.Sprint(target.Port)), "--raw-mode", "faketcp"}, nil
	case model.CoreAmneziaWG:
		// AmneziaWG is a TUN interface protocol, not a SOCKS proxy: the
		// generated .conf (BuildAmneziaWGConfig) needs the amneziawg-go /
		// awg-quick adapter. Refuse rather than fake a SOCKS endpoint.
		if _, err := BuildAmneziaWGConfig(target); err != nil {
			return nil, err
		}
		return nil, adapterReadyErr("AmneziaWG نیازمند باینری amneziawg-go و آداپتر TUN است؛ مبهم‌سازی هندشیک بدون آن اجرا نمی‌شود")
	case model.CoreUsque, model.CoreMASQUE:
		// Real usque CLI (v5.0.0): usque -c <config> socks -b <ip> -p <port>.
		// usque speaks only Cloudflare WARP MASQUE; a generic MASQUE node
		// without a usque config is honestly adapter-ready.
		cfgPath := strings.TrimSpace(target.Params["config_path"])
		if cfgPath == "" {
			return nil, adapterReadyErr("MASQUE فقط با کانفیگ ثبت‌شدهٔ usque (WARP) اجرا می‌شود")
		}
		return []string{"-c", cfgPath, "socks", "-b", host, "-p", port}, nil
	case model.CoreSlipstream:
		return slipstreamArgs(host, port, target)
	case model.CoreConjure:
		return conjureArgs(listenAddr, target)
	case model.CoreWebTunnel, model.CoreSnowflake:
		return nil, adapterReadyErr("این پل از مسیر Tor/lyrebird اجرا می‌شود و به‌تنهایی SOCKS نمی‌سازد؛ نیازمند پل سالم و باینری lyrebird است")
	default:
		return nil, fmt.Errorf("no CLI adapter defined for sidecar %s", kind)
	}
}

// StartProcessSidecar resolves an installed Tier 2/3 sidecar binary and launches it on loopback.
func (m *Manager) StartProcessSidecar(ctx context.Context, kind model.CoreKind, target model.Node) (SidecarInstance, error) {
	binPath, err := m.ResolveBinaryPath(kind)
	if err != nil {
		// Protocols whose config/args are complete but whose binary is
		// not shipped in this build fail honestly as adapter-ready,
		// never as a fabricated connection.
		switch kind {
		case model.CoreConjure, model.CoreSlipstream, model.CoreAmneziaWG:
			return nil, fmt.Errorf("%w: باینری %s در این نسخه نیست (%v)", ErrAdapterReady, kind, err)
		}
		return nil, err
	}
	if binPath == "" {
		return nil, fmt.Errorf("sidecar %s is embedded Go; use Go in-process adapter", kind)
	}

	if (kind == model.CoreMASQUE || kind == model.CoreUsque) && target.Params["config_path"] == "" {
		// Wave 3.0.0: usque registers its own free WARP MASQUE device
		// once into the private cache; no invented MASQUE config.
		dir := m.cacheDir
		if dir == "" {
			dir = os.TempDir()
		}
		cfgPath := filepath.Join(dir, "usque", "config.json")
		if err := EnsureUsqueConfig(ctx, binPath, cfgPath); err != nil {
			return nil, err
		}
		params := make(map[string]string, len(target.Params)+1)
		for k, v := range target.Params {
			params[k] = v
		}
		params["config_path"] = cfgPath
		target.Params = params
	}

	listenAddr, err := AllocateLoopbackPort()
	if err != nil {
		return nil, err
	}
	user := RandomCredential()
	pass := RandomCredential()

	args, err := BuildSidecarCommand(kind, listenAddr, user, pass, target)
	if err != nil {
		return nil, err
	}

	// Deliberately NOT CommandContext(ctx): ctx is the connect request,
	// and the sidecar must outlive it (wave 2.8.0 bug: sidecar died when
	// the IPC connect call returned while UI showed connected).
	_ = ctx
	cmd := exec.Command(binPath, args...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start sidecar %s (%s): %w", kind, strings.Join(args, " "), err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	// Wait for the loopback listener; a sidecar that never listens (or
	// exits) is an error, never a fake success.
	listening := false
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			return nil, fmt.Errorf("sidecar %s exited before listening: %v", kind, err)
		default:
		}
		conn, dialErr := net.DialTimeout("tcp", listenAddr, 150*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			listening = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !listening {
		_ = cmd.Process.Kill()
		<-done
		return nil, fmt.Errorf("sidecar %s did not open %s in time", kind, listenAddr)
	}

	inst := &ProcessSidecar{
		kind:  kind,
		socks: listenAddr,
		user:  user,
		pass:  pass,
		cmd:   cmd,
		done:  done,
	}
	if kind == model.CoreDNSTT {
		// dnstt forwards raw TCP to the server-side SOCKS proxy: use its credentials.
		inst.user, inst.pass = dnsttSocksCredentials(target)
	}

	m.mu.Lock()
	if prev, ok := m.active[kind]; ok {
		_ = prev.Stop()
	}
	m.active[kind] = inst
	m.mu.Unlock()
	return inst, nil
}
