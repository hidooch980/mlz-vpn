package fallback

import (
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"hash"
	"time"

	"golang.org/x/crypto/blake2s"
	"golang.org/x/crypto/chacha20poly1305"
)

// WireGuard Noise_IKpsk2 constants (https://www.wireguard.com/protocol/).
const (
	wgConstruction = "Noise_IKpsk2_25519_ChaChaPoly_BLAKE2s"
	wgIdentifier   = "WireGuard v1 zx2c4 Jason@zx2c4.com"
	wgLabelMAC1    = "mac1----"

	wgInitiationSize = 148
	wgResponseSize   = 92
)

// handshakeIdentity is the static key material a WARP handshake probe needs.
type handshakeIdentity struct {
	privateKey    []byte // initiator static private key (32 bytes)
	peerPublicKey []byte // responder static public key (32 bytes)
	reserved      [3]byte
}

func wgHash(parts ...[]byte) [32]byte {
	h, _ := blake2s.New256(nil)
	for _, p := range parts {
		h.Write(p)
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func wgHMAC(key, data []byte) [32]byte {
	m := hmac.New(func() hash.Hash { h, _ := blake2s.New256(nil); return h }, key)
	m.Write(data)
	var out [32]byte
	copy(out[:], m.Sum(nil))
	return out
}

func wgKDF2(key, input []byte) ([32]byte, [32]byte) {
	t0 := wgHMAC(key, input)
	t1 := wgHMAC(t0[:], []byte{0x1})
	t2 := wgHMAC(t0[:], append(t1[:], 0x2))
	return t1, t2
}

func wgKDF1(key, input []byte) [32]byte {
	t0 := wgHMAC(key, input)
	return wgHMAC(t0[:], []byte{0x1})
}

func wgMAC(key, data []byte) [16]byte {
	m, _ := blake2s.New128(key)
	m.Write(data)
	var out [16]byte
	copy(out[:], m.Sum(nil))
	return out
}

func wgSeal(key [32]byte, plaintext, ad []byte) []byte {
	aead, _ := chacha20poly1305.New(key[:])
	nonce := make([]byte, chacha20poly1305.NonceSize) // counter 0
	return aead.Seal(nil, nonce, plaintext, ad)
}

func tai64n(t time.Time) []byte {
	out := make([]byte, 12)
	binary.BigEndian.PutUint64(out[0:8], uint64(0x400000000000000a)+uint64(t.Unix()))
	binary.BigEndian.PutUint32(out[8:12], uint32(t.Nanosecond()))
	return out
}

// buildHandshakeInitiation produces a valid WireGuard handshake initiation
// (message type 1). Cloudflare only answers initiations that decrypt with a
// registered key and carry the account's client_id in the reserved bytes, so a
// type-2 response proves the endpoint is reachable for this WARP account.
func buildHandshakeInitiation(id handshakeIdentity, senderIndex uint32, now time.Time) ([]byte, error) {
	curve := ecdh.X25519()
	static, err := curve.NewPrivateKey(id.privateKey)
	if err != nil {
		return nil, err
	}
	peer, err := curve.NewPublicKey(id.peerPublicKey)
	if err != nil {
		return nil, err
	}
	ephemeral, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}

	msg := make([]byte, wgInitiationSize)
	msg[0] = 1
	binary.LittleEndian.PutUint32(msg[4:8], senderIndex)

	c := wgHash([]byte(wgConstruction))
	h := wgHash(c[:], []byte(wgIdentifier))
	h = wgHash(h[:], id.peerPublicKey)

	ePub := ephemeral.PublicKey().Bytes()
	c = wgKDF1(c[:], ePub)
	copy(msg[8:40], ePub)
	h = wgHash(h[:], ePub)

	dhES, err := ephemeral.ECDH(peer)
	if err != nil {
		return nil, err
	}
	c, k := wgKDF2(c[:], dhES)
	encStatic := wgSeal(k, static.PublicKey().Bytes(), h[:])
	copy(msg[40:88], encStatic)
	h = wgHash(h[:], encStatic)

	dhSS, err := static.ECDH(peer)
	if err != nil {
		return nil, err
	}
	_, k = wgKDF2(c[:], dhSS)
	encTS := wgSeal(k, tai64n(now), h[:])
	copy(msg[88:116], encTS)

	mac1Key := wgHash([]byte(wgLabelMAC1), id.peerPublicKey)
	mac1 := wgMAC(mac1Key[:], msg[:116])
	copy(msg[116:132], mac1[:])
	// mac2 stays zero: it is only required when the responder is under load
	// and has sent a cookie reply.

	// WARP's client_id travels in the reserved bytes, written after the MACs
	// exactly like sing-box/wireguard-go do: Cloudflare verifies mac1 over the
	// message with zeroed reserved bytes.
	copy(msg[1:4], id.reserved[:])
	return msg, nil
}

var errNotHandshakeResponse = errors.New("not a wireguard handshake response")

// parseHandshakeResponse checks that pkt is a type-2 response addressed to
// senderIndex. The payload is not decrypted: reachability is all that matters.
func parseHandshakeResponse(pkt []byte, senderIndex uint32) error {
	if len(pkt) < wgResponseSize || pkt[0] != 2 {
		return errNotHandshakeResponse
	}
	if binary.LittleEndian.Uint32(pkt[8:12]) != senderIndex {
		return errNotHandshakeResponse
	}
	return nil
}
