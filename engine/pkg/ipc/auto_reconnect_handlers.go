package ipc

import "net/http"

// Wave 1.1.0 auto-reconnect endpoints: the UI pushes the user's preference
// and may report a platform network change; the engine decides whether a
// reconnect is actually needed.

func (s *Server) registerAutoReconnect(mux *http.ServeMux) {
	mux.HandleFunc("/v1/auto-reconnect", s.auth(s.handleAutoReconnect))
	mux.HandleFunc("/v1/network-changed", s.auth(s.handleNetworkChanged))
}

func (s *Server) handleAutoReconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": s.orch.AutoReconnect()})
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	s.orch.SetAutoReconnect(req.Enabled)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": s.orch.AutoReconnect()})
}

func (s *Server) handleNetworkChanged(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "reconnecting": s.orch.NotifyNetworkChanged()})
}
