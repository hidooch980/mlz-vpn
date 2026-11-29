// Package fallback implements the emergency transports MLZ VPN falls back to
// when no server from the signed feed works: Cloudflare WARP (sing-box
// WireGuard endpoint), Psiphon and Tor (bridged with Snowflake/obfs4).
package fallback

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mathrand "math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
)

var randRead = rand.Read

// WARP registration API, as used by the official 1.1.1.1 Android app and by
// wgcf. A free account needs nothing but a fresh Curve25519 public key.
const (
	DefaultWARPAPIURL     = "https://api.cloudflareclient.com"
	warpAPIVersion        = "v0a5641"
	warpClientVersion     = "a-6.38.9-5641"
	warpUserAgent         = "1.1.1.1/6.38.9-5641 (Android 16.0.0)"
	warpEndpointCacheTTL  = 6 * time.Hour
	warpAccountFileName   = "warp-account.json"
	maxWARPResponseBytes  = 1 << 20
	defaultWARPScanSample = 160
)

// WARPAccount is a registered free WARP device. It is stored only on this
// device (0600) and never leaves it except as the WireGuard key exchange.
type WARPAccount struct {
	DeviceID      string `json:"device_id"`
	Token         string `json:"token"`
	PrivateKey    string `json:"private_key"`
	PeerPublicKey string `json:"peer_public_key"`
	AddressV4     string `json:"address_v4"`
	AddressV6     string `json:"address_v6,omitempty"`
	ClientID      string `json:"client_id,omitempty"`
	RegisteredAt  int64  `json:"registered_at"`

	// Last endpoint that answered a handshake, reused until it goes stale.
	LastEndpoint   string `json:"last_endpoint,omitempty"`
	LastEndpointAt int64  `json:"last_endpoint_at,omitempty"`
}

// Reserved decodes the 3-byte client_id Cloudflare expects in the reserved
// header bytes of every WireGuard message.
func (a WARPAccount) Reserved() ([3]byte, error) {
	var out [3]byte
	if a.ClientID == "" {
		return out, nil
	}
	raw, err := base64.StdEncoding.DecodeString(a.ClientID)
	if err != nil || len(raw) != 3 {
		return out, fmt.Errorf("invalid warp client_id")
	}
	copy(out[:], raw)
	return out, nil
}

func (a WARPAccount) valid() bool {
	priv, err := base64.StdEncoding.DecodeString(a.PrivateKey)
	if err != nil || len(priv) != 32 {
		return false
	}
	peer, err := base64.StdEncoding.DecodeString(a.PeerPublicKey)
	if err != nil || len(peer) != 32 {
		return false
	}
	if _, err := a.Reserved(); err != nil {
		return false
	}
	addr, err := netip.ParseAddr(a.AddressV4)
	return err == nil && addr.Is4()
}

func (a WARPAccount) identity() (handshakeIdentity, error) {
	priv, err := base64.StdEncoding.DecodeString(a.PrivateKey)
	if err != nil {
		return handshakeIdentity{}, err
	}
	peer, err := base64.StdEncoding.DecodeString(a.PeerPublicKey)
	if err != nil {
		return handshakeIdentity{}, err
	}
	reserved, err := a.Reserved()
	if err != nil {
		return handshakeIdentity{}, err
	}
	return handshakeIdentity{privateKey: priv, peerPublicKey: peer, reserved: reserved}, nil
}

// Profile converts the account into a sing-box WireGuard endpoint profile.
func (a WARPAccount) Profile(endpoint netip.AddrPort) (cores.WARPProfile, error) {
	reserved, err := a.Reserved()
	if err != nil {
		return cores.WARPProfile{}, err
	}
	p := cores.WARPProfile{
		PrivateKey:    a.PrivateKey,
		PeerPublicKey: a.PeerPublicKey,
		AddressV4:     a.AddressV4,
		AddressV6:     a.AddressV6,
		Reserved:      reserved,
		Endpoint:      endpoint,
		MTU:           1280,
	}
	return p, p.Validate()
}

// WARPRegistrar registers new free WARP devices.
type WARPRegistrar struct {
	APIURL     string
	HTTPClient *http.Client
	Now        func() time.Time
}

type warpRegisterRequest struct {
	Key          string `json:"key"`
	InstallID    string `json:"install_id"`
	FCMToken     string `json:"fcm_token"`
	TOS          string `json:"tos"`
	Model        string `json:"model"`
	SerialNumber string `json:"serial_number"`
	Locale       string `json:"locale"`
	OSVersion    string `json:"os_version"`
	KeyType      string `json:"key_type"`
	TunnelType   string `json:"tunnel_type"`
}

type warpRegisterResponse struct {
	ID     string `json:"id"`
	Token  string `json:"token"`
	Config struct {
		ClientID string `json:"client_id"`
		Peers    []struct {
			PublicKey string `json:"public_key"`
		} `json:"peers"`
		Interface struct {
			Addresses struct {
				V4 string `json:"v4"`
				V6 string `json:"v6"`
			} `json:"addresses"`
		} `json:"interface"`
	} `json:"config"`
}

// Register creates a new free WARP device with a freshly generated key.
func (r WARPRegistrar) Register(ctx context.Context) (WARPAccount, error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return WARPAccount{}, err
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	body, _ := json.Marshal(warpRegisterRequest{
		Key:        base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()),
		TOS:        now().UTC().Format("2006-01-02T15:04:05.000Z07:00"),
		Model:      "PC",
		Locale:     "en_US",
		OSVersion:  "16.0.0",
		KeyType:    "curve25519",
		TunnelType: "wireguard",
	})
	apiURL := strings.TrimRight(r.APIURL, "/")
	if apiURL == "" {
		apiURL = DefaultWARPAPIURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL+"/"+warpAPIVersion+"/reg", bytes.NewReader(body))
	if err != nil {
		return WARPAccount{}, err
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("User-Agent", warpUserAgent)
	req.Header.Set("CF-Client-Version", warpClientVersion)
	req.Header.Set("Connection", "Keep-Alive")

	client := r.HTTPClient
	if client == nil {
		client = newWARPAPIClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		return WARPAccount{}, fmt.Errorf("warp registration request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxWARPResponseBytes))
	if err != nil {
		return WARPAccount{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return WARPAccount{}, fmt.Errorf("warp registration returned HTTP %d", resp.StatusCode)
	}
	var parsed warpRegisterResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return WARPAccount{}, fmt.Errorf("warp registration response is not JSON: %w", err)
	}
	acct := WARPAccount{
		DeviceID:      parsed.ID,
		Token:         parsed.Token,
		PrivateKey:    base64.StdEncoding.EncodeToString(key.Bytes()),
		PeerPublicKey: cores.WARPPeerPublicKey,
		AddressV4:     parsed.Config.Interface.Addresses.V4,
		AddressV6:     parsed.Config.Interface.Addresses.V6,
		ClientID:      parsed.Config.ClientID,
		RegisteredAt:  now().Unix(),
	}
	if len(parsed.Config.Peers) > 0 && parsed.Config.Peers[0].PublicKey != "" {
		acct.PeerPublicKey = parsed.Config.Peers[0].PublicKey
	}
	if !acct.valid() {
		return WARPAccount{}, errors.New("warp registration response is missing keys or addresses")
	}
	return acct, nil
}

// LoadWARPAccount reads a stored account; a missing or corrupt file is
// reported as an error so the caller registers a new one.
func LoadWARPAccount(path string) (WARPAccount, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return WARPAccount{}, err
	}
	var acct WARPAccount
	if err := json.Unmarshal(raw, &acct); err != nil {
		return WARPAccount{}, err
	}
	if !acct.valid() {
		return WARPAccount{}, errors.New("stored warp account is incomplete")
	}
	return acct, nil
}

// SaveWARPAccount writes the account atomically with owner-only permissions.
func SaveWARPAccount(path string, acct WARPAccount) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(acct, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".warp-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	// os.CreateTemp already creates the file 0600 on POSIX; on Windows the
	// per-user cache directory ACL protects it.
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// WARPOptions configures PrepareWARP.
type WARPOptions struct {
	StateDir   string
	Registrar  WARPRegistrar
	ScanSample int
	Scan       ScanOptions
	Rand       *mathrand.Rand
	Now        func() time.Time

	// probe replaces the real UDP handshake probe in tests.
	probe probeFunc
}

// PrepareWARP loads (or registers on first use) the local WARP account, finds
// a WireGuard endpoint that answers from this network, and returns the
// sing-box profile.
func PrepareWARP(ctx context.Context, opts WARPOptions) (cores.WARPProfile, error) {
	if opts.StateDir == "" {
		return cores.WARPProfile{}, errors.New("warp needs a state directory")
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	path := filepath.Join(opts.StateDir, warpAccountFileName)
	acct, err := LoadWARPAccount(path)
	if err != nil {
		regCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		acct, err = opts.Registrar.Register(regCtx)
		cancel()
		if err != nil {
			return cores.WARPProfile{}, err
		}
		if err := SaveWARPAccount(path, acct); err != nil {
			return cores.WARPProfile{}, fmt.Errorf("store warp account: %w", err)
		}
	}

	id, err := acct.identity()
	if err != nil {
		return cores.WARPProfile{}, err
	}
	probe := opts.probe
	if probe == nil {
		probe = func(ctx context.Context, ep netip.AddrPort, timeout time.Duration) (time.Duration, error) {
			return probeWireGuard(ctx, id, ep, timeout)
		}
	}

	candidates := make([]netip.AddrPort, 0, defaultWARPScanSample+4)
	if last, err := netip.ParseAddrPort(acct.LastEndpoint); err == nil &&
		now().Sub(time.Unix(acct.LastEndpointAt, 0)) < warpEndpointCacheTTL {
		candidates = append(candidates, last)
	}
	sample := opts.ScanSample
	if sample <= 0 {
		sample = defaultWARPScanSample
	}
	candidates = append(candidates, WARPScanCandidates(newRand(opts.Rand), sample)...)

	scan := opts.Scan
	if scan.StopAfter <= 0 {
		scan.StopAfter = 3
	}
	results := scanEndpoints(ctx, candidates, scan, probe)
	if len(results) == 0 {
		return cores.WARPProfile{}, errors.New("no warp endpoint answered the wireguard handshake from this network")
	}
	best := results[0].Endpoint
	acct.LastEndpoint = best.String()
	acct.LastEndpointAt = now().Unix()
	_ = SaveWARPAccount(path, acct)
	return acct.Profile(best)
}

func newWARPAPIClient() *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Client{
		Timeout: 25 * time.Second,
		Transport: &http.Transport{
			DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return dialWARPTLS(ctx, dialer, network, addr)
			},
			ForceAttemptHTTP2:   false,
			TLSHandshakeTimeout: 10 * time.Second,
		},
	}
}

func newRand(r *mathrand.Rand) *mathrand.Rand {
	if r != nil {
		return r
	}
	var seed [32]byte
	_, _ = randRead(seed[:])
	return mathrand.New(mathrand.NewChaCha8(seed))
}
