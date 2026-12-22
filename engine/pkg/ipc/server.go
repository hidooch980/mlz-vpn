// Package ipc exposes a token-authenticated localhost control API used by the Flutter UI
// to communicate with both unprivileged Proxy and elevated UAC TUN mlz-engine processes on Windows.
package ipc

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/orchestrator"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/routing"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/updater"
)

// Server wraps the orchestrator behind a constant-time Bearer-authenticated HTTP/JSON API.
type Server struct {
	orch       *orchestrator.Orchestrator
	token      string
	httpServer *http.Server
	shutdownFn func()
	startedAt  time.Time
}

// NewServer constructs an authenticated local control API server.
func NewServer(orch *orchestrator.Orchestrator, bearerToken string, onShutdown func()) *Server {
	s := &Server{
		orch:       orch,
		token:      bearerToken,
		shutdownFn: onShutdown,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/status", s.auth(s.handleStatus))
	mux.HandleFunc("/v1/connect", s.auth(s.handleConnect))
	mux.HandleFunc("/v1/disconnect", s.auth(s.handleDisconnect))
	mux.HandleFunc("/v1/test-ip", s.auth(s.handleTestIP))
	mux.HandleFunc("/v1/diagnostics", s.auth(s.handleDiagnostics))
	mux.HandleFunc("/v1/diagnostics/heal", s.auth(s.handleAutoHealDiagnostics))
	mux.HandleFunc("/v1/lan", s.auth(s.handleLAN))
	mux.HandleFunc("/v1/sync", s.auth(s.handleSync))
	mux.HandleFunc("/v1/updates", s.auth(s.handleCheckUpdate))
	mux.HandleFunc("/v1/download-update", s.auth(s.handleDownloadUpdate))
	mux.HandleFunc("/v1/shutdown", s.auth(s.handleShutdown))
	s.registerResilience(mux)    // resilience hook: /v1/filtering* (resilience_handlers.go)
	s.registerAutoReconnect(mux) // wave 1.1.0: /v1/auto-reconnect, /v1/network-changed
	s.registerAPIExtras(mux)     // /v1/health and the hardened API (api.go)
	s.registerUserFeatures(mux)  // wave 1.3.0: split tunnel, personal servers, usage
	s.registerSpeedTest(mux)     // wave 2.2.0: /v1/speedtest through the live tunnel
	s.registerWave240(mux)       // wave 2.4.0: anonymous mode, leak check, kill-switch self-test

	s.httpServer = &http.Server{
		Handler:           s.withMiddleware(mux),
		ReadTimeout:       30 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	return s
}

// ListenAndServe binds strictly to loopback 127.0.0.1 and serves requests until closed.
func (s *Server) ListenAndServe(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return s.Serve(ln)
}

// Serve accepts connections on an already-bound listener (used by the
// single-instance startup path so a bind failure is detected before launch).
func (s *Server) Serve(ln net.Listener) error {
	return s.httpServer.Serve(ln)
}

// Shutdown gracefully stops the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.token == "" {
			writeError(w, http.StatusServiceUnavailable, "server token not configured")
			return
		}
		hdr := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(hdr), []byte(s.token)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.orch.Snapshot())
}

func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		TunnelMode   model.TunnelMode        `json:"tunnel_mode"`
		EngineMode   model.EngineMode        `json:"engine_mode"`
		Country      model.CountryPreference `json:"country"`
		BatterySaver bool                    `json:"battery_saver"`
		// KillSwitch defaults to true when omitted (desktop TUN only).
		KillSwitch *bool `json:"kill_switch"`
		// SplitTunnel (wave 1.3.0) optionally replaces the persisted
		// per-app routing choice.
		SplitTunnel *routing.SplitTunnelConfig `json:"split_tunnel"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	var verr error
	if req.TunnelMode, req.EngineMode, req.Country, verr = validateConnect(req.TunnelMode, req.EngineMode, req.Country); verr != nil {
		writeError(w, http.StatusBadRequest, verr.Error())
		return
	}
	killSwitch := true
	if req.KillSwitch != nil {
		killSwitch = *req.KillSwitch
	}
	if err := s.orch.Connect(r.Context(), orchestrator.ConnectRequest{
		TunnelMode:   req.TunnelMode,
		EngineMode:   req.EngineMode,
		Country:      req.Country,
		BatterySaver: req.BatterySaver,
		KillSwitch:   killSwitch,
		SplitTunnel:  req.SplitTunnel,
	}); err != nil {
		writeConnectError(w, err, s.orch.Snapshot())
		return
	}
	writeJSON(w, http.StatusOK, s.orch.Snapshot())
}

func (s *Server) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	_ = s.orch.Disconnect()
	writeJSON(w, http.StatusOK, s.orch.Snapshot())
}

func (s *Server) handleTestIP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	res, err := s.orch.TestIPHealth(ctx)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	report := s.orch.RunSmartDiagnostics(r.Context())
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleAutoHealDiagnostics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		TunnelMode model.TunnelMode `json:"tunnel_mode"`
	}
	if r.Body != nil {
		// The body is optional (an empty or malformed body keeps the default
		// tunnel mode), but it is still bounded like every other JSON endpoint.
		r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
		}
	}
	report := s.orch.AutoHealDiagnostics(r.Context(), req.TunnelMode)
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleLAN(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.orch.LANInfo())
		return
	case http.MethodPost:
	default:
		methodNotAllowed(w, "GET, POST")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
		UsePIN  bool `json:"use_pin"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	info, err := s.orch.SetLANSharing(r.Context(), req.Enabled, req.UsePIN)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	updated, err := s.orch.SyncFeed(r.Context(), true)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"updated": updated, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated, "status": s.orch.Snapshot()})
}

func (s *Server) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	res, err := s.orch.CheckAppUpdate(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleDownloadUpdate downloads the update asset named in the engine's own
// Ed25519-verified release manifest. The request may only choose an asset key
// for this platform; any URL or digest the caller sends is ignored.
func (s *Server) handleDownloadUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		AssetKey string `json:"asset_key"`
	}
	if r.ContentLength != 0 {
		// Reject unknown fields so a stale client that still sends "url" or
		// "sha256" fails loudly instead of silently trusting them.
		if !decodeJSONStrict(w, r, &req) {
			return
		}
	}
	if req.AssetKey != "" && !updater.AssetKeyAllowedForPlatform(req.AssetKey) {
		http.Error(w, "asset key is not valid for this platform", http.StatusBadRequest)
		return
	}
	res, err := s.orch.DownloadAppUpdate(r.Context(), req.AssetKey)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	_ = s.orch.Disconnect()
	writeJSON(w, http.StatusOK, map[string]bool{"closing": true})
	if s.shutdownFn != nil {
		go func() {
			time.Sleep(100 * time.Millisecond)
			s.shutdownFn()
		}()
	}
}

// maxJSONBodyBytes bounds every IPC request body.
const maxJSONBodyBytes = 1 << 20

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decodeJSONBody(w, r, dst, false)
}

func decodeJSONStrict(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decodeJSONBody(w, r, dst, true)
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any, strict bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(dst); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "request body must contain a single JSON object", http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	// Handlers report failures as {"error": ...}; give them the shared code
	// and Persian message so the client never has to parse English text.
	if m, ok := v.(map[string]any); ok && code >= 400 {
		if _, has := m["code"]; !has {
			c := codeForStatus(code)
			m["code"] = c
			if _, hasFA := m["message_fa"]; !hasFA {
				m["message_fa"] = persianForCode(c)
			}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
