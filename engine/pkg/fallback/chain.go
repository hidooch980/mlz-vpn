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

// Order is the failover order after the signed feed servers: WARP is fastest
// and needs no extra binary, Psiphon has the widest transport mix, Tor over
// Snowflake/obfs4 is the slow last resort.
var Order = []model.CoreKind{model.CoreWARP, model.CorePsiphon, model.CoreTor}

// ChainConfig selects and configures the default transports.
type ChainConfig struct {
	StateDir string
	// Android limits the chain to WARP: libbox ships WireGuard, while the
	// Psiphon and Tor sidecars are Windows executables (see docs).
	Android  bool
	Binaries cores.FallbackBinaries
}

// DefaultChain returns the transports for this platform in Order.
func DefaultChain(cfg ChainConfig) []Transport {
	chain := []Transport{&warpTransport{stateDir: filepath.Join(cfg.StateDir, "warp")}}
	if cfg.Android {
		return chain
	}
	return append(chain,
		&sidecarTransport{kind: model.CorePsiphon, budget: 90 * time.Second, start: func(ctx context.Context) (*cores.SidecarProcess, error) {
			return cores.StartPsiphon(ctx, cfg.Binaries, filepath.Join(cfg.StateDir, "psiphon"), 75*time.Second)
		}},
		&sidecarTransport{kind: model.CoreTor, budget: 150 * time.Second, start: func(ctx context.Context) (*cores.SidecarProcess, error) {
			return cores.StartTor(ctx, cfg.Binaries, filepath.Join(cfg.StateDir, "tor"), 140*time.Second)
		}},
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
