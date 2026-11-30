package fallback

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
)

// TestHandshakeMatchesSingBox captures the initiation a real sing-box
// WireGuard endpoint sends (with WARP-style reserved bytes) and checks our
// probe follows the same wire conventions: mac1 is computed over zeroed
// reserved bytes and the static key decrypts. Cloudflare drops initiations
// whose mac1 does not verify, so this is what makes the scanner work.
func TestHandshakeMatchesSingBox(t *testing.T) {
	bin := os.Getenv("SINGBOX_BIN")
	if bin == "" {
		t.Skip("SINGBOX_BIN not set")
	}
	curve := ecdh.X25519()
	responder, _ := curve.GenerateKey(rand.Reader)
	initiator, _ := curve.GenerateKey(rand.Reader)
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	mixedPort, err := cores.AllocateLoopbackPortInt()
	if err != nil {
		t.Fatal(err)
	}
	cfg := map[string]any{
		"log":      map[string]any{"level": "error"},
		"inbounds": []any{map[string]any{"type": "mixed", "listen": "127.0.0.1", "listen_port": mixedPort}},
		"endpoints": []any{map[string]any{
			"type": "wireguard", "tag": "wg", "address": []string{"172.16.0.2/32"},
			"private_key": base64.StdEncoding.EncodeToString(initiator.Bytes()),
			"peers": []any{map[string]any{
				"address": "127.0.0.1", "port": pc.LocalAddr().(*net.UDPAddr).Port,
				"public_key":  base64.StdEncoding.EncodeToString(responder.PublicKey().Bytes()),
				"allowed_ips": []string{"0.0.0.0/0"}, "reserved": []int{0xa5, 0xdd, 0xa1},
			}},
		}},
		"route": map[string]any{"final": "wg"},
	}
	data, _ := json.Marshal(cfg)
	path := filepath.Join(t.TempDir(), "wg.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "run", "-c", path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	// Any proxied connection makes sing-box start the WireGuard handshake.
	go func() {
		for i := 0; i < 40; i++ {
			c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(mixedPort)), 200*time.Millisecond)
			if err != nil {
				time.Sleep(100 * time.Millisecond)
				continue
			}
			_, _ = c.Write([]byte{5, 1, 0})
			_, _ = c.Write([]byte{5, 1, 0, 1, 1, 1, 1, 1, 0, 80})
			time.Sleep(3 * time.Second)
			c.Close()
			return
		}
	}()
	_ = pc.SetDeadline(time.Now().Add(8 * time.Second))
	buf := make([]byte, 512)
	n, _, err := pc.ReadFrom(buf)
	if err != nil {
		t.Fatalf("no handshake from sing-box: %v", err)
	}
	theirs := buf[:n]
	if n != wgInitiationSize || theirs[0] != 1 || !bytes.Equal(theirs[1:4], []byte{0xa5, 0xdd, 0xa1}) {
		t.Fatalf("unexpected sing-box initiation header %x", theirs[:8])
	}
	ours, err := buildHandshakeInitiation(handshakeIdentity{
		privateKey: initiator.Bytes(), peerPublicKey: responder.PublicKey().Bytes(), reserved: [3]byte{0xa5, 0xdd, 0xa1},
	}, 1, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mac1Key := wgHash([]byte(wgLabelMAC1), responder.PublicKey().Bytes())
	for name, msg := range map[string][]byte{"sing-box": theirs, "mlz": ours} {
		unreserved := append([]byte(nil), msg[:116]...)
		unreserved[1], unreserved[2], unreserved[3] = 0, 0, 0
		mac1 := wgMAC(mac1Key[:], unreserved)
		if !bytes.Equal(mac1[:], msg[116:132]) {
			t.Fatalf("%s initiation: mac1 is not computed over zeroed reserved bytes", name)
		}
		c := wgHash([]byte(wgConstruction))
		h := wgHash(c[:], []byte(wgIdentifier))
		h = wgHash(h[:], responder.PublicKey().Bytes())
		c = wgKDF1(c[:], msg[8:40])
		h = wgHash(h[:], msg[8:40])
		eKey, err := curve.NewPublicKey(msg[8:40])
		if err != nil {
			t.Fatal(err)
		}
		dh, _ := responder.ECDH(eKey)
		_, k := wgKDF2(c[:], dh)
		if static := wgOpen(t, k, msg[40:88], h[:]); !bytes.Equal(static, initiator.PublicKey().Bytes()) {
			t.Fatalf("%s initiation: static key mismatch", name)
		}
	}
}
