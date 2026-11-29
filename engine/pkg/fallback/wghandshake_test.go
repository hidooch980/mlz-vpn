package fallback

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/binary"
	"testing"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
)

func wgOpen(t *testing.T, key [32]byte, ciphertext, ad []byte) []byte {
	t.Helper()
	aead, _ := chacha20poly1305.New(key[:])
	out, err := aead.Open(nil, make([]byte, chacha20poly1305.NonceSize), ciphertext, ad)
	if err != nil {
		t.Fatalf("aead open: %v", err)
	}
	return out
}

// TestHandshakeInitiationDecryptsAsResponder plays the WireGuard responder:
// if the initiation is built correctly, the responder recovers the
// initiator's static key and a fresh TAI64N timestamp, and mac1 verifies.
func TestHandshakeInitiationDecryptsAsResponder(t *testing.T) {
	curve := ecdh.X25519()
	responder, _ := curve.GenerateKey(rand.Reader)
	initiator, _ := curve.GenerateKey(rand.Reader)
	id := handshakeIdentity{
		privateKey:    initiator.Bytes(),
		peerPublicKey: responder.PublicKey().Bytes(),
		reserved:      [3]byte{0xa5, 0xdd, 0xa1},
	}
	now := time.Unix(1_800_000_000, 123)
	msg, err := buildHandshakeInitiation(id, 0xdeadbeef, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(msg) != wgInitiationSize || msg[0] != 1 {
		t.Fatalf("bad header: len=%d type=%d", len(msg), msg[0])
	}
	if !bytes.Equal(msg[1:4], id.reserved[:]) {
		t.Fatalf("reserved bytes not carried: %x", msg[1:4])
	}
	if got := binary.LittleEndian.Uint32(msg[4:8]); got != 0xdeadbeef {
		t.Fatalf("sender index = %x", got)
	}

	// Responder side of Noise_IKpsk2.
	c := wgHash([]byte(wgConstruction))
	h := wgHash(c[:], []byte(wgIdentifier))
	h = wgHash(h[:], responder.PublicKey().Bytes())
	ePub := msg[8:40]
	c = wgKDF1(c[:], ePub)
	h = wgHash(h[:], ePub)
	eKey, err := curve.NewPublicKey(ePub)
	if err != nil {
		t.Fatal(err)
	}
	dh1, _ := responder.ECDH(eKey)
	c, k := wgKDF2(c[:], dh1)
	static := wgOpen(t, k, msg[40:88], h[:])
	if !bytes.Equal(static, initiator.PublicKey().Bytes()) {
		t.Fatal("responder recovered the wrong initiator static key")
	}
	h = wgHash(h[:], msg[40:88])
	sKey, _ := curve.NewPublicKey(static)
	dh2, _ := responder.ECDH(sKey)
	_, k = wgKDF2(c[:], dh2)
	ts := wgOpen(t, k, msg[88:116], h[:])
	if !bytes.Equal(ts, tai64n(now)) {
		t.Fatalf("timestamp mismatch: %x", ts)
	}

	mac1Key := wgHash([]byte(wgLabelMAC1), responder.PublicKey().Bytes())
	unreserved := append([]byte(nil), msg[:116]...)
	unreserved[1], unreserved[2], unreserved[3] = 0, 0, 0
	mac1 := wgMAC(mac1Key[:], unreserved)
	if !bytes.Equal(mac1[:], msg[116:132]) {
		t.Fatal("mac1 does not verify")
	}
}

func TestTAI64NMatchesWireGuardEpoch(t *testing.T) {
	got := tai64n(time.Unix(0, 0))
	want := []byte{0x40, 0, 0, 0, 0, 0, 0, 0x0a, 0, 0, 0, 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("tai64n(0) = %x, want %x", got, want)
	}
}

func TestParseHandshakeResponse(t *testing.T) {
	pkt := make([]byte, wgResponseSize)
	pkt[0] = 2
	binary.LittleEndian.PutUint32(pkt[8:12], 42)
	if err := parseHandshakeResponse(pkt, 42); err != nil {
		t.Fatalf("valid response rejected: %v", err)
	}
	if parseHandshakeResponse(pkt, 43) == nil {
		t.Fatal("response for another sender accepted")
	}
	if parseHandshakeResponse(pkt[:40], 42) == nil {
		t.Fatal("short packet accepted")
	}
	pkt[0] = 3
	if parseHandshakeResponse(pkt, 42) == nil {
		t.Fatal("cookie reply accepted as handshake response")
	}
}
