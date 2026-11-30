package ipc

// Filtering-mode / clean-IP / DNS-tunnel endpoints (feat/shutdown-resilience).
// Everything here is optional diagnostics: the engine runs all of it
// automatically; the UI only needs the single connect button.

import (
	"net/http"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/resilience"
)

func (s *Server) registerResilience(mux *http.ServeMux) {
	mux.HandleFunc("/v1/filtering", s.auth(s.handleFilteringStatus))
	mux.HandleFunc("/v1/filtering/detect", s.auth(s.handleFilteringDetect))
	mux.HandleFunc("/v1/filtering/scan", s.auth(s.handleCleanIPScan))
	mux.HandleFunc("/v1/filtering/dns-tunnel", s.auth(s.handleDNSTunnel))
}

func (s *Server) handleFilteringStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.orch.FilteringStatus())
}

func (s *Server) handleFilteringDetect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.orch.DetectFilteringMode(r.Context()))
}

func (s *Server) handleCleanIPScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rep, err := s.orch.RunCleanIPScan(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"report": rep, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": rep})
}

func (s *Server) handleDNSTunnel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusOK, map[string]any{"configured": s.orch.FilteringStatus().DNSTunnel})
		return
	}
	var req resilience.DNSTunnelSettings
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.orch.SetDNSTunnelSettings(req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
