package ipc

// Competitor-gap wave routes: /v1/block-ads (default on) and
// /v1/multihop (default off), GET/POST behind the same bearer auth.

import (
	"net/http"
	"testing"
)

func TestBlockAdsAndMultihopRoutes(t *testing.T) {
	s := newTestServer(t)

	if rec, _ := call(t, s, http.MethodGet, "/v1/block-ads", "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth block-ads = %d", rec.Code)
	}
	if rec, _ := call(t, s, http.MethodGet, "/v1/multihop", "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth multihop = %d", rec.Code)
	}

	_, out := call(t, s, http.MethodGet, "/v1/block-ads", "", true)
	if out["enabled"] != true || out["block_ads"] != true {
		t.Fatalf("block-ads default must be on: %v", out)
	}
	_, out = call(t, s, http.MethodGet, "/v1/multihop", "", true)
	if out["enabled"] != false || out["multihop"] != false {
		t.Fatalf("multihop default must be off: %v", out)
	}

	rec, out := call(t, s, http.MethodPost, "/v1/block-ads", `{"enabled":false}`, true)
	if rec.Code != http.StatusOK || out["enabled"] != false {
		t.Fatalf("block-ads opt-out = %d %v", rec.Code, out)
	}
	rec, out = call(t, s, http.MethodPost, "/v1/multihop", `{"enabled":true}`, true)
	if rec.Code != http.StatusOK || out["enabled"] != true {
		t.Fatalf("multihop opt-in = %d %v", rec.Code, out)
	}
	_, out = call(t, s, http.MethodGet, "/v1/block-ads", "", true)
	if out["enabled"] != false {
		t.Fatalf("block-ads opt-out must stick: %v", out)
	}
	_, out = call(t, s, http.MethodGet, "/v1/multihop", "", true)
	if out["enabled"] != true {
		t.Fatalf("multihop opt-in must stick: %v", out)
	}

	// Missing enabled is rejected, never guessed as off.
	rec, out = call(t, s, http.MethodPost, "/v1/block-ads", `{}`, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing enabled = %d %v", rec.Code, out)
	}
	assertErrorShape(t, out, codeBadRequest)
	if rec, _ := call(t, s, http.MethodDelete, "/v1/multihop", "", true); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE multihop = %d", rec.Code)
	}
}
