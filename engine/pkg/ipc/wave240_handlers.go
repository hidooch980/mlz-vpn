package ipc

import (
	"context"
	"net/http"
	"time"
)

// Wave 2.4.0 endpoints: anonymous no-log mode, DNS/IP leak check and the
// kill-switch self-test. Results are honest by construction: an
// unmeasurable leak check or an unsupported platform says so in Persian
// instead of claiming safety.

func (s *Server) registerWave240(mux *http.ServeMux) {
	mux.HandleFunc("/v1/anonymous", s.auth(s.handleAnonymous))
	mux.HandleFunc("/v1/leak-check", s.auth(s.handleLeakCheck))
	mux.HandleFunc("/v1/killswitch/selftest", s.auth(s.handleKillSwitchSelfTest))
}

func (s *Server) handleAnonymous(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": s.orch.AnonymousMode()})
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	s.orch.SetAnonymousMode(req.Enabled)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": s.orch.AnonymousMode()})
}

func (s *Server) handleLeakCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.orch.LeakCheck(ctx))
}

func (s *Server) handleKillSwitchSelfTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.orch.KillSwitchSelfTest())
}
