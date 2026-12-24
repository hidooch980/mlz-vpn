package fallback

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// Route tells sing-box how to reach an active fallback transport: either a
// native WireGuard endpoint (WARP) or a loopback SOCKS5 sidecar.
type Route struct {
	UpstreamSocks string
	WARP          *cores.WARPProfile
}

// Transport is one emergency fallback in the failover chain.
type Transport interface {
	Kind() model.CoreKind
	// Budget bounds how long Prepare may take, including sidecar bootstrap.
	Budget() time.Duration
	// Prepare readies the transport (registering, scanning or starting a
	// sidecar) and returns the route sing-box should use.
	Prepare(ctx context.Context) (Route, error)
	// Stop releases anything Prepare started. It is safe to call repeatedly.
	Stop()
}

// Order is the failover order after the signed feed servers: WARP
// WireGuard is fastest and needs no extra binary; usque is the same free
// WARP network over MASQUE/HTTP-3 (QUIC/443) for networks that block
// WireGuard UDP; Psiphon has the widest transport mix; Tor over
// Snowflake/obfs4/WebTunnel is the slow last resort.
var Order = []model.CoreKind{model.CoreWARP, model.CoreUsque, model.CorePsiphon, model.CoreTor}

// ChainConfig selects and configures the default transports.
type ChainConfig struct {
	StateDir string
	// Android: WARP always; Psiphon/Tor join the chain only when their
	// native-library binaries are bundled in the APK (wave 2.1.0) —
	// Resolve() stays fail-closed without a pinned digest.
	Android         bool
	AndroidSidecars bool
	Binaries        cores.FallbackBinaries
}

// DefaultChain returns the transports for this platform in Order.
func DefaultChain(cfg ChainConfig) []Transport {
	chain := []Transport{&warpTransport{stateDir: filepath.Join(cfg.StateDir, "warp")}}
	if cfg.Android && !cfg.AndroidSidecars {
		return chain
	}
	tor := &torTransport{cfg: cfg}
	chain = append(chain, &sidecarTransport{kind: model.CoreUsque, budget: 75 * time.Second, start: func(ctx context.Context) (*cores.SidecarProcess, error) {
		return cores.StartUsque(ctx, cfg.Binaries, filepath.Join(cfg.StateDir, "usque"), 30*time.Second)
	}})
	return append(chain,
		&sidecarTransport{kind: model.CorePsiphon, budget: 90 * time.Second, start: func(ctx context.Context) (*cores.SidecarProcess, error) {
			return cores.StartPsiphon(ctx, cfg.Binaries, filepath.Join(cfg.StateDir, "psiphon"), 75*time.Second)
		}},
		tor,
	)
}

type warpTransport struct{ stateDir string }

func (w *warpTransport) Kind() model.CoreKind  { return model.CoreWARP }
func (w *warpTransport) Budget() time.Duration { return 35 * time.Second }
func (w *warpTransport) Stop()                 {}
func (w *warpTransport) Prepare(ctx context.Context) (Route, error) {
	profile, err := PrepareWARP(ctx, WARPOptions{StateDir: w.stateDir})
	if err != nil {
		return Route{}, err
	}
	return Route{WARP: &profile}, nil
}

type sidecarTransport struct {
	kind   model.CoreKind
	budget time.Duration
	start  func(context.Context) (*cores.SidecarProcess, error)

	mu   sync.Mutex
	proc *cores.SidecarProcess
}

func (s *sidecarTransport) Kind() model.CoreKind  { return s.kind }
func (s *sidecarTransport) Budget() time.Duration { return s.budget }

func (s *sidecarTransport) Prepare(ctx context.Context) (Route, error) {
	s.Stop()
	proc, err := s.start(ctx)
	if err != nil {
		return Route{}, err
	}
	s.mu.Lock()
	s.proc = proc
	s.mu.Unlock()
	return Route{UpstreamSocks: proc.SocksAddress()}, nil
}

func (s *sidecarTransport) Stop() {
	s.mu.Lock()
	proc := s.proc
	s.proc = nil
	s.mu.Unlock()
	proc.Stop()
}

// DisplayName is the user-facing name of a fallback transport.
func DisplayName(kind model.CoreKind) string {
	switch kind {
	case model.CoreWARP:
		return "Cloudflare WARP"
	case model.CoreUsque:
		return "Cloudflare WARP MASQUE (usque)"
	case model.CorePsiphon:
		return "سایفون (Psiphon)"
	case model.CoreTor:
		return "Tor (پل Snowflake/obfs4)"
	}
	return string(kind)
}

// TryingStatusFA is shown while a fallback is being attempted.
func TryingStatusFA(kind model.CoreKind) string {
	return "سرورهای اصلی پاسخ ندادند؛ در حال تلاش با مسیر اضطراری " + DisplayName(kind) + "…"
}

// ActiveStatusFA is shown while connected through a fallback.
func ActiveStatusFA(kind model.CoreKind) string {
	msg := "سرورهای اصلی در دسترس نبودند؛ اتصال اضطراری از طریق " + DisplayName(kind) + " برقرار است."
	if kind == model.CoreTor {
		msg += " سرعت این مسیر کم است."
	}
	return msg
}

// torTransport is the Tor fallback with feed-provided bridge lines
// (wave 1.2.0 Snowflake/WebTunnel), set before each chain walk.
type torTransport struct {
	cfg ChainConfig

	mu        sync.Mutex
	proc      *cores.SidecarProcess
	snowflake []string
	webtunnel []string
}

func (t *torTransport) Kind() model.CoreKind  { return model.CoreTor }
func (t *torTransport) Budget() time.Duration { return 150 * time.Second }

// SetBridges records healthiest-first bridge lines from the signed feed.
func (t *torTransport) SetBridges(snowflake, webtunnel []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.snowflake = append([]string(nil), snowflake...)
	t.webtunnel = append([]string(nil), webtunnel...)
}

func (t *torTransport) Prepare(ctx context.Context) (Route, error) {
	t.Stop()
	t.mu.Lock()
	snow, web := t.snowflake, t.webtunnel
	t.mu.Unlock()
	proc, err := cores.StartTorWithBridges(ctx, t.cfg.Binaries,
		filepath.Join(t.cfg.StateDir, "tor"), 140*time.Second, snow, web)
	if err != nil {
		return Route{}, err
	}
	t.mu.Lock()
	t.proc = proc
	t.mu.Unlock()
	return Route{UpstreamSocks: proc.SocksAddress()}, nil
}

func (t *torTransport) Stop() {
	t.mu.Lock()
	proc := t.proc
	t.proc = nil
	t.mu.Unlock()
	proc.Stop()
}

// SetTorBridges hands feed bridge lines to the Tor transport in chain, if
// present. Other transports are untouched.
func SetTorBridges(chain []Transport, snowflake, webtunnel []string) {
	for _, tr := range chain {
		if tor, ok := tr.(*torTransport); ok {
			tor.SetBridges(snowflake, webtunnel)
		}
	}
}
