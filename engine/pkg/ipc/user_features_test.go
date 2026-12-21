package ipc

// Wave 1.3.0 routes: split tunnel, personal servers, usage.

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestUserFeatureRoutes(t *testing.T) {
	s := newTestServer(t)

	// Auth required.
	if rec, _ := call(t, s, http.MethodGet, "/v1/personal-servers", "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth personal list = %d", rec.Code)
	}

	// Split tunnel: default off, set bypass, reject invalid app.
	_, out := call(t, s, http.MethodGet, "/v1/split-tunnel", "", true)
	if st := out["split_tunnel"].(map[string]any); st["mode"] != "off" {
		t.Fatalf("default split = %v", st)
	}
	rec, out := call(t, s, http.MethodPost, "/v1/split-tunnel",
		`{"split_tunnel":{"mode":"bypass","apps":["chrome.exe"]}}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("set split = %d %v", rec.Code, out)
	}
	rec, out = call(t, s, http.MethodPost, "/v1/split-tunnel",
		`{"split_tunnel":{"mode":"bypass","apps":["../evil.exe"]}}`, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid split app = %d %v", rec.Code, out)
	}
	assertErrorShape(t, out, codeBadRequest)

	// Personal config: add, list without secret, reject insecure + http sub.
	uri := "vless://11111111-1111-1111-1111-111111111111@de.example.com:443?security=tls&sni=de.example.com#mine"
	rec, out = call(t, s, http.MethodPost, "/v1/personal-servers",
		`{"name":"من","kind":"config","secret":"`+uri+`"}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("add personal = %d %v", rec.Code, out)
	}
	if strings.Contains(rec.Body.String(), "11111111") {
		t.Fatal("credential echoed in response")
	}
	entry := out["personal_server"].(map[string]any)
	if entry["label_fa"] != "شخصی" {
		t.Fatalf("personal label missing: %v", entry)
	}
	id := entry["id"].(string)

	rec, out = call(t, s, http.MethodPost, "/v1/personal-servers",
		`{"kind":"subscription","secret":"http://sub.example.com/SECRETTOKEN"}`, true)
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "SECRETTOKEN") {
		t.Fatalf("http subscription must fail closed without leaking: %d %s", rec.Code, rec.Body.String())
	}
	assertErrorShape(t, out, codeBadRequest)

	// Rename via update, then delete.
	rec, _ = call(t, s, http.MethodPost, "/v1/personal-servers/update",
		`{"id":"`+id+`","name":"تازه","kind":"config","secret":""}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("update personal = %d", rec.Code)
	}
	rec, out = call(t, s, http.MethodPost, "/v1/personal-servers/delete",
		`{"id":"`+id+`"}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete personal = %d %v", rec.Code, out)
	}
	if list := out["personal_servers"].([]any); len(list) != 0 {
		t.Fatalf("personal list after delete = %v", list)
	}

	// Usage: 7 days, no invented data.
	rec, out = call(t, s, http.MethodGet, "/v1/usage?days=7", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("usage = %d", rec.Code)
	}
	usage := out["usage"].(map[string]any)
	days := usage["days"].([]any)
	if len(days) != 7 {
		t.Fatalf("usage days = %d", len(days))
	}
	for _, d := range days {
		day := d.(map[string]any)
		if day["has_data"] != false || day["download_bytes"].(float64) != 0 {
			t.Fatalf("invented usage day: %v", day)
		}
	}

	// New profile modes validate on connect.
	for _, mode := range []string{"profile_streaming", "profile_banking"} {
		if _, _, _, err := validateConnect(model.TunnelModeTUN,
			model.EngineMode(mode), model.CountryPreference{Auto: true}); err != nil {
			t.Fatal(err)
		}
	}
}
