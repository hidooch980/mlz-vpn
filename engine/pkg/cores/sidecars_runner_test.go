package cores

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestBuildSidecarCommandAllCatalog(t *testing.T) {
	target := model.Node{
		Address: "example.com",
		Port:    443,
		Params: map[string]string{
			"password": "secret",
			"domain":   "t.example.com",
			"pubkey":   "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		},
	}

	for kind := range AllInCatalog() {
		args, err := BuildSidecarCommand(kind, "127.0.0.1:20801", "u", "p", target)
		switch kind {
		case model.CoreNaiveProxy, model.CoreGost, model.CoreBrook:
			if err == nil { t.Fatalf("%s must refuse the legacy argv launcher", kind) }
			continue
		}
		if err != nil { t.Fatalf("BuildSidecarCommand failed for %s: %v", kind, err) }
		if len(args) == 0 { t.Fatalf("expected non-empty args for %s", kind) }
	}
}


func TestWaitForSidecarListenerRequiresReadyEndpoint(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	done := make(chan struct{})
	if err := waitForSidecarListener(context.Background(), ln.Addr().String(), time.Second, done, func() error { return nil }); err != nil {
		t.Fatalf("listener should be ready: %v", err)
	}
}

func TestWaitForSidecarListenerFailsOnTimeout(t *testing.T) {
	done := make(chan struct{})
	err := waitForSidecarListener(context.Background(), "127.0.0.1:1", 20*time.Millisecond, done, func() error { return nil })
	if err == nil {
		t.Fatal("expected readiness timeout")
	}
}

func TestWaitForSidecarListenerFailsWhenProcessExits(t *testing.T) {
	done := make(chan struct{})
	close(done)
	err := waitForSidecarListener(context.Background(), "127.0.0.1:1", time.Second, done, func() error { return errors.New("exit status 1") })
	if err == nil {
		t.Fatal("expected early process-exit error")
	}
}

func TestBuildDNSTTCommandRejectsInvalidNodeParameters(t *testing.T) {
	base := model.Node{Params: map[string]string{
		"domain": "t.example.com",
		"pubkey": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		"resolver_type": "udp",
		"resolver": "1.1.1.1:53",
	}}
	cases := []struct {
		name string
		edit func(map[string]string)
	}{
		{"short public key", func(p map[string]string) { p["pubkey"] = "abc123" }},
		{"invalid public key hex", func(p map[string]string) { p["pubkey"] = strings.Repeat("z", 64) }},
		{"malformed domain", func(p map[string]string) { p["domain"] = "bad..example.com" }},
		{"missing UDP resolver", func(p map[string]string) { p["resolver"] = "" }},
		{"invalid UDP port", func(p map[string]string) { p["resolver"] = "1.1.1.1:70000" }},
		{"unknown resolver type", func(p map[string]string) { p["resolver_type"] = "tcp" }},
		{"insecure DoH", func(p map[string]string) { p["resolver_type"] = "doh"; p["resolver"] = "http://dns.example/query" }},
		{"DoH credentials", func(p map[string]string) { p["resolver_type"] = "doh"; p["resolver"] = "https://u:p@dns.example/query" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := base
			node.Params = make(map[string]string, len(base.Params))
			for k, v := range base.Params { node.Params[k] = v }
			tc.edit(node.Params)
			if _, err := buildDNSTTArgs("127.0.0.1:20801", node); err == nil {
				t.Fatal("expected invalid DNSTT node to be rejected")
			}
		})
	}
}

func TestBuildDNSTTCommandBuildsExplicitTransports(t *testing.T) {
	for _, tc := range []struct {
		kind, resolver, want string
	}{
		{"udp", "1.1.1.1:53", "-udp"},
		{"dot", "dns.example:853", "-dot"},
		{"doh", "https://dns.example/dns-query", "-doh"},
	} {
		node := model.Node{Params: map[string]string{
			"domain": "t.example.com",
			"pubkey": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			"resolver_type": tc.kind,
			"resolver": tc.resolver,
		}}
		args, err := buildDNSTTArgs("127.0.0.1:20801", node)
		if err != nil { t.Fatalf("%s: %v", tc.kind, err) }
		if len(args) < 2 || args[0] != tc.want { t.Fatalf("%s args = %v", tc.kind, args) }
	}
}


func TestProtectedSecretFilePermissionsAndCleanup(t *testing.T) {
	dir := t.TempDir()
	path, cleanup, err := createProtectedSecretFile(dir,"test",[]byte("sensitive"))
	if err != nil { t.Fatal(err) }
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "sensitive" { t.Fatalf("secret config read failed: %v",err) }
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil { t.Fatal(err) }
		if info.Mode().Perm() != 0o600 { t.Fatalf("secret file mode = %o, want 600",info.Mode().Perm()) }
		info, err = os.Stat(filepath.Dir(path))
		if err != nil { t.Fatal(err) }
		if info.Mode().Perm() != 0o700 { t.Fatalf("secret directory mode = %o, want 700",info.Mode().Perm()) }
	}
	cleanup()
	if _, err := os.Stat(path); !os.IsNotExist(err) { t.Fatalf("secret config was not removed: %v",err) }
}

func TestNaiveProxyConfigKeepsCredentialsOutOfArgs(t *testing.T) {
	target := model.Node{Address:"proxy.example", Port:443, Params:map[string]string{"username":"alice","password":"p@ss:word"}}
	config, err := buildNaiveProxyConfig("127.0.0.1:20801", target)
	if err != nil { t.Fatal(err) }
	var parsed struct { Proxy string `json:"proxy"` }
	if err := json.Unmarshal(config, &parsed); err != nil { t.Fatal(err) }
	proxyURL, err := url.Parse(parsed.Proxy)
	if err != nil { t.Fatal(err) }
	password, ok := proxyURL.User.Password()
	if !ok || password != "p@ss:word" { t.Fatal("NaiveProxy JSON did not preserve the escaped upstream password") }
	if _, err := BuildSidecarCommand(model.CoreNaiveProxy,"127.0.0.1:20801","","",target); err == nil {
		t.Fatal("legacy command builder must not return credential-bearing argv")
	}
}

func TestNaiveProxyRejectsPartialCredentials(t *testing.T) {
	_, err := buildNaiveProxyConfig("127.0.0.1:20801", model.Node{
		Address:"proxy.example", Port:443, Params:map[string]string{"username":"alice"},
	})
	if err == nil { t.Fatal("partial upstream credentials must be rejected") }
}

func TestNaiveProxyConfigDoesNotInventCredentials(t *testing.T) {
	config, err := buildNaiveProxyConfig("127.0.0.1:20801", model.Node{Address:"proxy.example",Port:443})
	if err != nil { t.Fatal(err) }
	if strings.Contains(string(config), "@") { t.Fatalf("unexpected auth in config: %s", config) }
}

func TestGOSTConfigKeepsCredentialsOutOfArgs(t *testing.T) {
	config, err := buildGostConfig("127.0.0.1:20801","random-user","random-secret",model.Node{Address:"relay.example",Port:443})
	if err != nil { t.Fatal(err) }
	if !strings.Contains(string(config), "random-secret") { t.Fatal("GOST stdin config must contain the local SOCKS secret") }
	if _, err := BuildSidecarCommand(model.CoreGost,"127.0.0.1:20801","random-user","random-secret",model.Node{}); err == nil {
		t.Fatal("legacy command builder must not expose GOST credentials in argv")
	}
}

func TestBrookCommandBuilderFailsClosed(t *testing.T) {
	args, err := BuildSidecarCommand(model.CoreBrook,"127.0.0.1:20801","","",model.Node{Address:"brook.example",Port:443,Params:map[string]string{"password":"secret"}})
	if err == nil || len(args) != 0 { t.Fatal("Brook must be blocked until a safe secret-input API is verified") }
}

func TestPinnedSSHHostKeyCallback(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil { t.Fatal(err) }
	pin := ssh.FingerprintSHA256(signer.PublicKey())
	cb, err := pinnedSSHHostKeyCallback(pin)
	if err != nil { t.Fatal(err) }
	if err := cb("host", nil, signer.PublicKey()); err != nil { t.Fatalf("matching pin rejected: %v", err) }
	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	otherSigner, err := ssh.NewSignerFromKey(otherPriv)
	if err != nil { t.Fatal(err) }
	if err := cb("host", nil, otherSigner.PublicKey()); err == nil { t.Fatal("mismatched host key accepted") }
	keyCallback, err := pinnedSSHHostKeyCallback(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	if err != nil { t.Fatalf("authorized_keys pin parse failed: %v", err) }
	if err := keyCallback("host", nil, signer.PublicKey()); err != nil { t.Fatalf("authorized_keys pin rejected: %v", err) }
	if _, err := pinnedSSHHostKeyCallback(string(ssh.MarshalAuthorizedKey(signer.PublicKey())) + string(ssh.MarshalAuthorizedKey(otherSigner.PublicKey()))); err == nil {
		t.Fatal("multiple authorized_keys entries accepted as one pin")
	}
	if _, err := pinnedSSHHostKeyCallback(""); err == nil { t.Fatal("empty host-key pin accepted") }
}

func TestSSHOverlayRequiresPinnedHostKeyBeforeDial(t *testing.T) {
	_, err := startSSHOverlay(context.Background(), "127.0.0.1:1", map[string]string{
		"ssh_host":"example.test", "ssh_user":"alice",
	}, SSHCredentials{})
	if err == nil || !strings.Contains(err.Error(), "host-key pin") {
		t.Fatalf("expected mandatory host-key pin rejection, got %v", err)
	}
}

func TestSSHOverlayRejectsUnauthenticatedSOCKSClient(t *testing.T) {
	server, client := net.Pipe()
	overlay := &SSHOverlay{username:"expected-user",password:"expected-pass"}
	done := make(chan struct{})
	go func(){ overlay.handleSOCKS(server); close(done) }()
	if _, err := client.Write([]byte{5,1,0}); err != nil { t.Fatal(err) }
	var reply [2]byte
	if _, err := client.Read(reply[:]); err != nil { t.Fatal(err) }
	if reply != [2]byte{5,0xff} { t.Fatalf("no-auth SOCKS negotiation accepted: %v",reply) }
	_ = client.Close()
	select { case <-done: case <-time.After(time.Second): t.Fatal("SOCKS handler did not close") }
}

func TestSSHOverlayStopClosesActiveSOCKSClients(t *testing.T) {
	ln, err := net.Listen("tcp","127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	overlay := &SSHOverlay{listener:ln,done:make(chan struct{}),conns:make(map[net.Conn]struct{})}
	go overlay.serve()
	conn, err := net.Dial("tcp",ln.Addr().String())
	if err != nil { t.Fatal(err) }
	defer conn.Close()
	if _, err := conn.Write([]byte{5}); err != nil { t.Fatal(err) }
	deadline := time.Now().Add(time.Second)
	for {
		overlay.handlerMu.Lock(); active := len(overlay.conns); overlay.handlerMu.Unlock()
		if active > 0 { break }
		if time.Now().After(deadline) { t.Fatal("SOCKS connection was not accepted") }
		time.Sleep(10*time.Millisecond)
	}
	overlay.Stop()
	select { case <-overlay.done: case <-time.After(time.Second): t.Fatal("SSH overlay accept loop did not stop") }
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	var b [1]byte
	if _, err := conn.Read(b[:]); err == nil { t.Fatal("active SOCKS client was not closed on Stop") }
}

func TestSidecarHelperProcess(t *testing.T) {
	if os.Getenv("MLZ_SIDECAR_HELPER") != "1" { return }
	if os.Getenv("MLZ_SIDECAR_HELPER_WAIT") == "1" { select {} }
}

func startTestSidecar(t *testing.T, wait bool, cleanup func() error) *ProcessSidecar {
	t.Helper()
	args := []string{"-test.run=^TestSidecarHelperProcess$"}
	cmd := exec.Command(os.Args[0], args...)
	env := append(os.Environ(), "MLZ_SIDECAR_HELPER=1")
	if wait { env = append(env, "MLZ_SIDECAR_HELPER_WAIT=1") }
	cmd.Env = env
	if err := cmd.Start(); err != nil { t.Fatal(err) }
	p := &ProcessSidecar{kind:model.CoreNaiveProxy,cmd:cmd,done:make(chan struct{}),cleanup:cleanup}
	go func() {
		err := cmd.Wait()
		p.waitMu.Lock(); p.waitErr=err; p.waitMu.Unlock()
		_ = p.cleanupSecret()
		close(p.done)
	}()
	return p
}

func TestProcessSidecarStopWaitsAndCleansSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(),"naive-secret.json")
	if err := os.WriteFile(path,[]byte("secret"),0o600); err != nil { t.Fatal(err) }
	p := startTestSidecar(t,true,func() error { return os.Remove(path) })
	if err := p.Stop(); err != nil { t.Fatalf("Stop: %v",err) }
	if _, err := os.Stat(path); !os.IsNotExist(err) { t.Fatalf("secret config remains after Stop: %v",err) }
	select { case <-p.done: case <-time.After(time.Second): t.Fatal("Stop returned before process exit") }
}

func TestProcessSidecarReportsSecretCleanupFailure(t *testing.T) {
	p := &ProcessSidecar{cleanup:func() error { return errors.New("access denied") }}
	if err := p.Stop(); err == nil || !strings.Contains(err.Error(),"access denied") {
		t.Fatalf("cleanup failure must be returned, got %v",err)
	}
}

func TestProcessSidecarSpontaneousExitCleansSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(),"naive-secret.json")
	if err := os.WriteFile(path,[]byte("secret"),0o600); err != nil { t.Fatal(err) }
	p := startTestSidecar(t,false,func() error { return os.Remove(path) })
	select { case <-p.done: case <-time.After(5*time.Second): t.Fatal("helper process did not exit") }
	if _, err := os.Stat(path); !os.IsNotExist(err) { t.Fatalf("secret config remains after spontaneous exit: %v",err) }
}

