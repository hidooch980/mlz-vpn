package ipc

// Wave 1.3.0 user-feature routes: split tunneling, personal servers,
// usage history. All behind the same bearer auth as every other route.
// Personal credentials travel only from the local UI to the local engine
// over loopback and are never echoed back: responses use the
// credential-free public view.

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/personal"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/routing"
)

func (s *Server) registerUserFeatures(mux *http.ServeMux) {
	mux.HandleFunc("/v1/split-tunnel", s.auth(s.handleSplitTunnel))
	mux.HandleFunc("/v1/personal-servers", s.auth(s.handlePersonalServers))
	mux.HandleFunc("/v1/personal-servers/update", s.auth(s.handlePersonalUpdate))
	mux.HandleFunc("/v1/personal-servers/delete", s.auth(s.handlePersonalDelete))
	mux.HandleFunc("/v1/personal-servers/test", s.auth(s.handlePersonalTest))
	mux.HandleFunc("/v1/usage", s.auth(s.handleUsage))
	// Competitor-gap wave: ad/malware block + two-hop chain switches.
	mux.HandleFunc("/v1/block-ads", s.auth(s.handleBlockAds))
	mux.HandleFunc("/v1/multihop", s.auth(s.handleMultihop))
}

// handleBlockAds serves the ad/malware DNS block setting (default on).
// GET reports it; POST {"enabled": bool} persists it for the next
// connect. A missing enabled field is rejected, never guessed.
func (s *Server) handleBlockAds(w http.ResponseWriter, r *http.Request) {
	s.handleBoolSetting(w, r, "block_ads", s.orch.BlockAds, s.orch.SetBlockAds)
}

// handleMultihop serves the two-hop chain setting (default off).
func (s *Server) handleMultihop(w http.ResponseWriter, r *http.Request) {
	s.handleBoolSetting(w, r, "multihop", s.orch.Multihop, s.orch.SetMultihop)
}

func (s *Server) handleBoolSetting(w http.ResponseWriter, r *http.Request, key string, get func() bool, set func(bool) bool) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": get(), key: get()})
	case http.MethodPost:
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if req.Enabled == nil {
			body := errorBody(http.StatusBadRequest, "enabled is required")
			body["message_fa"] = "مقدار روشن/خاموش این تنظیم مشخص نیست."
			writeJSON(w, http.StatusBadRequest, body)
			return
		}
		applied := set(*req.Enabled)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": applied, key: applied})
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func (s *Server) handleSplitTunnel(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"split_tunnel": s.orch.SplitTunnel()})
	case http.MethodPost:
		var req struct {
			SplitTunnel routing.SplitTunnelConfig `json:"split_tunnel"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		applied, err := s.orch.SetSplitTunnel(req.SplitTunnel)
		if err != nil {
			body := errorBody(http.StatusBadRequest, "invalid split tunnel")
			body["message_fa"] = err.Error()
			writeJSON(w, http.StatusBadRequest, body)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"split_tunnel": applied})
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

type personalRequest struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Kind   personal.Kind `json:"kind"`
	Secret string        `json:"secret"`
}

func writePersonalError(w http.ResponseWriter, err error) {
	// err text is Persian and credential-free by construction (package
	// personal never embeds the secret in an error).
	body := errorBody(http.StatusBadRequest, "personal server rejected")
	body["message_fa"] = err.Error()
	writeJSON(w, http.StatusBadRequest, body)
}

func (s *Server) handlePersonalServers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"personal_servers": s.orch.PersonalServers(),
		})
	case http.MethodPost:
		var req personalRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		entry, err := s.orch.AddPersonalServer(r.Context(), req.Name, req.Kind, req.Secret)
		if err != nil {
			writePersonalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"personal_server":  entry,
			"personal_servers": s.orch.PersonalServers(),
		})
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func (s *Server) handlePersonalUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	var req personalRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.ID) == "" {
		writePersonalError(w, errPersonalIDRequired)
		return
	}
	entry, err := s.orch.UpdatePersonalServer(r.Context(), req.ID, req.Name, req.Kind, req.Secret)
	if err != nil {
		writePersonalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"personal_server":  entry,
		"personal_servers": s.orch.PersonalServers(),
	})
}

func (s *Server) handlePersonalDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	var req personalRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.orch.DeletePersonalServer(strings.TrimSpace(req.ID)); err != nil {
		writePersonalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"personal_servers": s.orch.PersonalServers(),
	})
}

func (s *Server) handlePersonalTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": s.orch.TestPersonalServers(r.Context()),
	})
}

func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	days := 7
	if raw := r.URL.Query().Get("days"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			days = n
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"usage": s.orch.UsageSummary(days)})
}

var errPersonalIDRequired = &personalIDError{}

type personalIDError struct{}

func (*personalIDError) Error() string {
	return "شناسهٔ سرور شخصی مشخص نیست؛ فهرست را تازه کنید"
}
