package cores

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os/exec"
	"strconv"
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
		// ByeDPI (ciadpi): rootless TCP/TLS DPI desync SOCKS5 proxy
		return []string{"--ip", host, "--port", port, "--split", "1", "--disorder", "1+s", "--tlsrec", "1+s"}, nil
	case model.CoreSpoofDPI:
		return []string{"--addr", host, "--port", port, "--enable-doh"}, nil
	case model.CoreNaiveProxy:
		return nil, fmt.Errorf("NaiveProxy requires a protected JSON config file; use StartProcessSidecar")
	case model.CoreArti:
		return []string{"proxy", "--socks-port", listenAddr}, nil
	case model.CorePsiphon:
		return []string{"-listenInterface", host, "-socksProxyPort", port}, nil
	case model.CoreBrook:
		return nil, fmt.Errorf("Brook adapter blocked: the reviewed upstream CLI accepts its secret with -p and no verified stdin or protected secret-file interface is configured")
	case model.CoreGost:
		return nil, fmt.Errorf("GOST requires a JSON config over stdin; use the protected launcher, never CLI URLs containing credentials")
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

func buildNaiveProxyConfig(listenAddr string, target model.Node) ([]byte, error) {
	if target.Address == "" || target.Port < 1 || target.Port > 65535 {
		return nil, fmt.Errorf("naiveproxy requires a valid target host and port")
	}
	upstream := url.URL{Scheme: "https", Host: net.JoinHostPort(target.Address, strconv.Itoa(target.Port))}
	username := target.Params["username"]
	if username == "" { username = target.Params["user"] }
	password := target.Params["password"]
	if (username == "") != (password == "") {
		return nil, fmt.Errorf("naiveproxy username and password must be supplied together")
	}
	if username != "" {
		upstream.User = url.UserPassword(username, password)
	}
	return json.Marshal(map[string]any{
		"listen": "socks://" + listenAddr,
		"proxy": upstream.String(),
	})
}

// GOST v3 supports -C - to read its JSON/YAML configuration from stdin.
// This keeps local SOCKS credentials out of argv and avoids a secret file.
func buildGostConfig(listenAddr, user, pass string, target model.Node) ([]byte, error) {
	if user == "" || pass == "" { return nil, fmt.Errorf("GOST local SOCKS credentials are required") }
	service := map[string]any{
		"name": "mlz-local-socks",
		"addr": listenAddr,
		"handler": map[string]any{
			"type": "socks5",
			"auth": map[string]string{"username": user, "password": pass},
		},
		"listener": map[string]any{"type": "tcp"},
	}
	cfg := map[string]any{"services": []any{service}}
	if target.Address != "" {
		if target.Port < 1 || target.Port > 65535 { return nil, fmt.Errorf("GOST target port must be 1..65535") }
		service["handler"].(map[string]any)["chain"] = "mlz-chain"
		cfg["chains"] = []any{map[string]any{
			"name": "mlz-chain",
			"hops": []any{map[string]any{
				"name": "mlz-hop",
				"nodes": []any{map[string]any{
					"name": "mlz-upstream",
					"addr": net.JoinHostPort(target.Address, strconv.Itoa(target.Port)),
					"connector": map[string]any{"type": "relay"},
					"dialer": map[string]any{"type": "tls"},
				}},
			}},
		}}
	}
	return json.Marshal(cfg)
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
	if err != nil { return nil, err }
	user, pass := "", ""
	var args []string
	var stdin io.Reader
	var cleanup func() error
	switch kind {
	case model.CoreNaiveProxy:
		config, err := buildNaiveProxyConfig(listenAddr, target)
		if err != nil { return nil, err }
		path, remove, err := createProtectedSecretFile(m.cacheDir, "naiveproxy", config)
		if err != nil { return nil, fmt.Errorf("create protected NaiveProxy config: %w", err) }
		cleanup = remove
		args = []string{path}
	case model.CoreGost:
		user, pass = RandomCredential(), RandomCredential()
		config, err := buildGostConfig(listenAddr, user, pass, target)
		if err != nil { return nil, err }
		args = []string{"-C", "-"}
		stdin = bytes.NewReader(config)
	case model.CoreBrook:
		return nil, fmt.Errorf("Brook is disabled until a non-argv secret input is verified for the pinned upstream build")
	default:
		args, err = BuildSidecarCommand(kind, listenAddr, user, pass, target)
		if err != nil { return nil, err }
	}
	if err := ctx.Err(); err != nil {
		if cleanup != nil {
			if cleanupErr := cleanup(); cleanupErr != nil {
				return nil, fmt.Errorf("%w; protected config cleanup failed: %v", err, cleanupErr)
			}
		}
		return nil, err
	}
	cmd := exec.Command(binPath, args...)
	cmd.Stdin = stdin
	if err := cmd.Start(); err != nil {
		if cleanup != nil {
			if cleanupErr := cleanup(); cleanupErr != nil {
				return nil, fmt.Errorf("start sidecar %s: %w; protected config cleanup failed: %v", kind, err, cleanupErr)
			}
		}
		return nil, fmt.Errorf("start sidecar %s: %w", kind, err)
	}
	inst := &ProcessSidecar{
		kind: kind, socks: listenAddr, user: user, pass: pass,
		cmd: cmd, done: make(chan struct{}), cleanup: cleanup,
	}
	if kind == model.CoreDNSTT && !strings.EqualFold(strings.TrimSpace(target.Params["ssh_overlay"]), "true") {
		// Without SSH, DNSTT forwards raw TCP to the server-side SOCKS proxy.
		inst.user, inst.pass = dnsttSocksCredentials(target)
	}
	go func() {
		err := cmd.Wait()
		inst.waitMu.Lock()
		inst.waitErr = err
		inst.waitMu.Unlock()
		close(inst.done)
		inst.sshMu.Lock()
		inst.processExit = true
		overlay := inst.ssh
		inst.ssh = nil
		inst.sshMu.Unlock()
		if overlay != nil { overlay.Stop() }
		_ = inst.cleanupSecret()
		m.mu.Lock()
		if current, ok := m.active[kind]; ok && current == inst { delete(m.active, kind) }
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
	// NaiveProxy consumes its JSON config at process startup. Remove the
	// credential-bearing file as soon as the local listener is ready.
	if kind == model.CoreNaiveProxy {
		if err := inst.cleanupSecret(); err != nil {
			_ = inst.Stop()
			return nil, fmt.Errorf("remove protected NaiveProxy config after startup: %w", err)
		}
	}

	if kind == model.CoreDNSTT && strings.EqualFold(strings.TrimSpace(target.Params["ssh_overlay"]), "true") {
		m.mu.Lock()
		provider := m.sshCredentials
		m.mu.Unlock()
		if provider == nil {
			_ = inst.Stop()
			return nil, fmt.Errorf("SSH overlay is blocked: platform secure credential provider is not configured")
		}
		credentials, err := provider.ResolveSSHCredentials(ctx, target.ID)
		if err != nil { _ = inst.Stop(); return nil, fmt.Errorf("resolve SSH credentials from secure storage: %w", err) }
		overlay, err := startSSHOverlay(ctx, listenAddr, target.Params, credentials)
		if err != nil { _ = inst.Stop(); return nil, fmt.Errorf("start pinned SSH overlay: %w", err) }
		inst.sshMu.Lock()
		if inst.processExit {
			inst.sshMu.Unlock()
			overlay.Stop()
			_ = inst.Stop()
			return nil, fmt.Errorf("DNSTT process exited during SSH startup")
		}
		inst.ssh = overlay
		inst.socks = overlay.SocksAddress()
		inst.user, inst.pass = overlay.Username(), overlay.Password()
		inst.sshMu.Unlock()
	}
	m.mu.Lock()
	select {
	case <-inst.done:
		m.mu.Unlock()
		_ = inst.Stop()
		inst.waitMu.Lock(); processErr := inst.waitErr; inst.waitMu.Unlock()
		return nil, fmt.Errorf("sidecar %s exited during startup: %v", kind, processErr)
	default:
	}
	if prev, ok := m.active[kind]; ok { _ = prev.Stop() }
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
