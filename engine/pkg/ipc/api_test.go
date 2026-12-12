package ipc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/orchestrator"
)

const testToken = "secret-token-123"

func newTestServer(t *testing.T) *Server {
	t.Helper()
	orch := orchestrator.New(orchestrator.Config{
		DisableFallback:    true,
		CacheDir:           t.TempDir(),
		CurrentVersion:     "9.9.9",
		CurrentBuild:       999,
		DisableHealthCheck: true,
	}, noopRunner{})
	return NewServer(orch, testToken, nil)
}

func call(t *testing.T, s *Server, method, path, body string, auth bool) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var rdr *bytes.Buffer
	if body != "" {
		rdr = bytes.NewBufferString(body)
	} else {
		rdr = &bytes.Buffer{}
	}
	req := httptest.NewRequest(method, path, rdr)
	if auth {
		req.Header.Set("Authorization", "Bearer "+testToken)
	}
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: response is not JSON (%d): %q", method, path, rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("%s %s: content-type %q", method, path, ct)
	}
	return rec, out
}

func assertErrorShape(t *testing.T, out map[string]any, code string) {
	t.Helper()
	if out["code"] != code {
		t.Fatalf("expected code %q, got %v (%v)", code, out["code"], out)
	}
	if s, _ := out["error"].(string); s == "" {
		t.Fatalf("missing error detail: %v", out)
	}
	fa, _ := out["message_fa"].(string)
	if fa == "" || !strings.ContainsAny(fa, "ابپتثجچحخدذرزسشصضطظعغفقکگلمنوهی") {
		t.Fatalf("missing Persian message: %v", out)
	}
}

// Regression: errors were plain text (http.Error), so the Flutter client's
// jsonDecode threw a FormatException instead of showing the reason.
func TestErrorsAreJSON(t *testing.T) {
	s := newTestServer(t)

	rec, out := call(t, s, http.MethodGet, "/v1/status", "", false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	assertErrorShape(t, out, codeUnauthorized)

	rec, out = call(t, s, http.MethodGet, "/v1/nope", "", true)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
	assertErrorShape(t, out, codeNotFound)

	rec, out = call(t, s, http.MethodDelete, "/v1/status", "", true)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}
	assertErrorShape(t, out, codeMethodNotAllowed)

	rec, out = call(t, s, http.MethodPost, "/v1/connect", "{not json", true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	assertErrorShape(t, out, codeBadRequest)

	big := `{"enabled":true,"pad":"` + strings.Repeat("x", 2<<20) + `"}`
	rec, out = call(t, s, http.MethodPost, "/v1/lan", big, true)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 400/413 for oversized body, got %d", rec.Code)
	}
	if out["code"] == nil {
		t.Fatalf("oversized body error has no code: %v", out)
	}
}

// Regression: any method other than POST on /v1/lan silently returned info.
func TestLANRejectsUnknownMethods(t *testing.T) {
	s := newTestServer(t)
	rec, _ := call(t, s, http.MethodGet, "/v1/lan", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/lan should work, got %d", rec.Code)
	}
	rec, out := call(t, s, http.MethodPut, "/v1/lan", `{}`, true)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") == "" {
		t.Fatalf("expected 405 with Allow, got %d %v", rec.Code, out)
	}
}

func TestConnectValidatesInput(t *testing.T) {
	s := newTestServer(t)
	cases := []string{
		`{"tunnel_mode":"wireguard","engine_mode":"auto"}`,
		`{"tunnel_mode":"tun","engine_mode":"rm -rf"}`,
		`{"tunnel_mode":"tun","engine_mode":"auto","country":{"auto":false,"code":"../../x"}}`,
	}
	for _, body := range cases {
		rec, out := call(t, s, http.MethodPost, "/v1/connect", body, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d", body, rec.Code)
		}
		assertErrorShape(t, out, codeBadRequest)
	}
}

func TestValidateConnectDefaults(t *testing.T) {
	tun, eng, c, err := validateConnect("", "", model.CountryPreference{Code: "auto"})
	if err != nil || tun != model.TunnelModeTUN || eng != model.EngineModeAuto || !c.Auto {
		t.Fatalf("defaults not applied: %v %v %v %v", tun, eng, c, err)
	}
	_, _, c, err = validateConnect("proxy", "xray_antidpi", model.CountryPreference{Code: " DE "})
	if err != nil || c.Auto || c.Code != "DE" {
		t.Fatalf("explicit country lost: %+v %v", c, err)
	}
	if _, _, _, err := validateConnect("tun", "auto", model.CountryPreference{Code: "unknown"}); err != nil {
		t.Fatalf("the flagless bucket must stay selectable: %v", err)
	}
}

// Regression: a failed connect returned only the raw English error, so the
// UI fell back to a generic message even though the engine had a precise
// Persian explanation in its snapshot.
func TestConnectFailureCarriesPersianReason(t *testing.T) {
	s := newTestServer(t)
	rec, out := call(t, s, http.MethodPost, "/v1/connect", `{"tunnel_mode":"proxy","engine_mode":"auto","country":{"auto":true}}`, true)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 without any servers, got %d: %v", rec.Code, out)
	}
	fa, _ := out["message_fa"].(string)
	status, _ := out["status"].(map[string]any)
	if fa == "" || status == nil || status["error_message_fa"] != fa {
		t.Fatalf("message_fa should be the engine's Persian reason: %v", out)
	}
	if out["code"] != codeUpstream {
		t.Fatalf("unexpected code: %v", out["code"])
	}
}

func TestHealthEndpoint(t *testing.T) {
	s := newTestServer(t)
	rec, out := call(t, s, http.MethodGet, "/v1/health", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if out["ok"] != true || out["version"] != "9.9.9" || out["build"] != float64(999) || out["api_version"] != float64(APIVersion) {
		t.Fatalf("unexpected health body: %v", out)
	}
	if out["state"] != string(model.StateDisconnected) {
		t.Fatalf("unexpected state: %v", out["state"])
	}
	rec, _ = call(t, s, http.MethodGet, "/v1/health", "", false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("health must require the session token, got %d", rec.Code)
	}
}

// Regression: a panic in a handler dropped the connection with no body.
func TestMiddlewareRecoversPanics(t *testing.T) {
	s := newTestServer(t)
	h := s.withMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/status", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("panic reply is not JSON: %q", rec.Body.String())
	}
	assertErrorShape(t, out, codeInternal)
}

func TestMiddlewareAppliesRouteTimeouts(t *testing.T) {
	s := newTestServer(t)
	var got time.Duration
	h := s.withMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dl, ok := r.Context().Deadline()
		if !ok {
			t.Error("request has no deadline")
		}
		got = time.Until(dl)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/status", nil))
	if got <= 0 || got > 5*time.Second {
		t.Fatalf("status deadline should be <=5s, got %v", got)
	}
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/connect", nil))
	if got < time.Minute {
		t.Fatalf("connect needs a long deadline, got %v", got)
	}
}

func TestASIStatusConcurrentReadOnlyRequests(t *testing.T) {
	s := newTestServer(t)
	const workers = 64
	var wg sync.WaitGroup
	errs := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/v1/asi/status", nil)
			req.Header.Set("Authorization", "Bearer "+testToken)
			rec := httptest.NewRecorder()
			s.httpServer.Handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				errs <- fmt.Sprintf("status=%d body=%s", rec.Code, rec.Body.String())
				return
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				errs <- "invalid JSON: " + err.Error()
				return
			}
			if body["read_only"] != true || body["mode"] != "recommendation_only" {
				errs <- "unexpected ASI response contract"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestASIStatusEndpointIsReadOnlyAndFailsClosed(t *testing.T) {
	s := newTestServer(t)
	rec, out := call(t, s, http.MethodGet, "/v1/asi/status", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %v", rec.Code, out)
	}
	if out["mode"] != "recommendation_only" || out["read_only"] != true {
		t.Fatalf("unexpected ASI metadata: %v", out)
	}
	decision, ok := out["decision"].(map[string]any)
	if !ok || decision["code"] != "DATA_UNTRUSTED" {
		t.Fatalf("missing independent evidence must fail closed: %v", out["decision"])
	}
	if _, ok := out["evidence"].(map[string]any); !ok {
		t.Fatalf("missing evidence snapshot: %v", out["evidence"])
	}

	rec, _ = call(t, s, http.MethodGet, "/v1/asi/status", "", false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("ASI endpoint must require the session token, got %d", rec.Code)
	}
	rec, _ = call(t, s, http.MethodPost, "/v1/asi/status", "", true)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("ASI endpoint must be read-only GET, got %d", rec.Code)
	}
}
