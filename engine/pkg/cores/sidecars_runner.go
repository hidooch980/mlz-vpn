package cores

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os/exec"
	"strconv"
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
		// ByeDPI (ciadpi): rootless TCP/TLS DPI desync SOCKS5 proxy
		return []string{"--ip", host, "--port", port, "--split", "1", "--disorder", "1+s", "--tlsrec", "1+s"}, nil
	case model.CoreSpoofDPI:
		return []string{"--addr", host, "--port", port, "--enable-doh"}, nil
	case model.CoreNaiveProxy:
		if target.Address == "" || target.Port < 1 || target.Port > 65535 {
			return nil, fmt.Errorf("naiveproxy requires a valid target host and port")
		}
		upstreamURL := url.URL{
			Scheme: "https",
			Host:   net.JoinHostPort(target.Address, strconv.Itoa(target.Port)),
		}
		username := target.Params["username"]
		if username == "" {
			username = target.Params["user"]
		}
		if username != "" || target.Params["password"] != "" {
			upstreamURL.User = url.UserPassword(username, target.Params["password"])
		}
		return []string{"--listen=socks://" + listenAddr, "--proxy=" + upstreamURL.String()}, nil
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
	case model.CoreAmneziaWG, model.CoreUsque:
		return []string{"--socks", listenAddr}, nil
	default:
		return nil, fmt.Errorf("no CLI adapter defined for sidecar %s", kind)
	}
}

// StartProcessSidecar resolves an installed Tier 2/3 sidecar binary and launches it on loopback.
func (m *Manager) StartProcessSidecar(ctx context.Context, kind model.CoreKind, target model.Node) (SidecarInstance, error) {
	// Serialize startup with other starts and StopAll. The child is not in
	// active until readiness succeeds, so shutdown must also wait for this path.
	m.startMu.Lock()
	defer m.startMu.Unlock()
	binPath, err := m.ResolveBinaryPath(kind)
	if err != nil {
		return nil, err
	}
	if binPath == "" {
		return nil, fmt.Errorf("sidecar %s is embedded Go; use Go in-process adapter", kind)
	}

	listenAddr, err := AllocateLoopbackPort()
	if err != nil {
		return nil, err
	}
	// Only adapters that explicitly configure SOCKS authentication receive
	// generated loopback credentials. Other listeners are unauthenticated.
	user, pass := "", ""
	if kind == model.CoreGost {
		user, pass = RandomCredential(), RandomCredential()
	}

	args, err := BuildSidecarCommand(kind, listenAddr, user, pass, target)
	if err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// The sidecar must outlive the short-lived connect/IPC request context.
	// Its lifetime is owned by ProcessSidecar.Stop, not by ctx cancellation.
	cmd := exec.Command(binPath, args...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start sidecar %s: %w", kind, err)
	}

	inst := &ProcessSidecar{
		kind:  kind,
		socks: listenAddr,
		user:  user,
		pass:  pass,
		cmd:   cmd,
		done:  make(chan struct{}),
	}
	switch kind {
	case model.CoreGost:
		// GOST's local SOCKS listener is explicitly configured with these credentials.
		inst.user, inst.pass = user, pass
	case model.CoreDNSTT:
		// dnstt forwards raw TCP to the server-side SOCKS proxy: use its credentials.
		inst.user, inst.pass = dnsttSocksCredentials(target)
	}
	go func() {
		err := cmd.Wait()
		inst.waitMu.Lock()
		inst.waitErr = err
		inst.waitMu.Unlock()
		close(inst.done)

		// Remove only this instance: a newer process of the same kind may
		// already have replaced it in the manager.
		m.mu.Lock()
		if current, ok := m.active[kind]; ok && current == inst {
			delete(m.active, kind)
		}
		m.mu.Unlock()
	}()

	// Do not report a started sidecar as usable until its loopback endpoint
	// accepts connections. A child exit or readiness timeout is a hard failure.
	err = waitForSidecarListener(ctx, listenAddr, 3*time.Second, inst.done, func() error {
		inst.waitMu.Lock()
		defer inst.waitMu.Unlock()
		return inst.waitErr
	})
	if err != nil {
		_ = inst.Stop()
		return nil, fmt.Errorf("sidecar %s readiness failed: %w", kind, err)
	}
	if err := ctx.Err(); err != nil {
		_ = inst.Stop()
		return nil, fmt.Errorf("sidecar %s startup canceled: %w", kind, err)
	}

	m.mu.Lock()
	// The child can exit immediately after opening its listener. Check while
	// holding the same lock used by the wait goroutine's active-map cleanup.
	select {
	case <-inst.done:
		m.mu.Unlock()
		_ = inst.Stop()
		inst.waitMu.Lock()
		processErr := inst.waitErr
		inst.waitMu.Unlock()
		return nil, fmt.Errorf("sidecar %s exited during startup: %v", kind, processErr)
	default:
	}
	if prev, ok := m.active[kind]; ok {
		_ = prev.Stop()
	}
	m.active[kind] = inst
	m.mu.Unlock()
	return inst, nil
}

// waitForSidecarListener waits until the process is alive and its loopback
// endpoint accepts TCP connections. It is intentionally transport-agnostic;
// protocol-level handshakes remain the adapter's responsibility.
func waitForSidecarListener(ctx context.Context, addr string, timeout time.Duration, done <-chan struct{}, processErr func() error) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(75 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return fmt.Errorf("process exited before readiness: %v", processErr())
		case <-deadline.C:
			return fmt.Errorf("loopback endpoint %s did not become ready within %s", addr, timeout)
		case <-ticker.C:
			conn, err := net.DialTimeout("tcp", addr, 150*time.Millisecond)
			if err != nil {
				continue
			}
			_ = conn.Close()
			select {
			case <-done:
				return fmt.Errorf("process exited during readiness: %v", processErr())
			default:
				return nil
			}
		}
	}
}
}
