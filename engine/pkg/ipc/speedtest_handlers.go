package ipc

import (
	"context"
	"net/http"
	"time"
)

// Wave 2.2.0 in-app real speed test: measures download/upload/ping/jitter
// through the live tunnel. The result is honest by construction — parts
// that could not be measured are flagged, never filled with invented
// numbers, and a disconnected app gets a clear Persian refusal.

func (s *Server) registerSpeedTest(mux *http.ServeMux) {
	mux.HandleFunc("/v1/speedtest", s.auth(s.handleSpeedTest))
}

func (s *Server) handleSpeedTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.orch.RunSpeedTest(ctx))
}
