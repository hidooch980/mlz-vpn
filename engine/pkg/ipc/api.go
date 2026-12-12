package ipc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/asi"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/orchestrator"
)

// APIVersion is bumped when the IPC contract changes incompatibly.
const APIVersion = 1

// Error codes shared by every IPC error body:
//
//	{"error": "<english detail>", "code": "<code>", "message_fa": "<persian text>"}
//
// "error" stays a plain string so older clients keep working.
const (
	codeBadRequest       = "bad_request"
	codeUnauthorized     = "unauthorized"
	codeNotFound         = "not_found"
	codeMethodNotAllowed = "method_not_allowed"
	codeTooLarge         = "payload_too_large"
	codeInternal         = "internal_error"
	codeUpstream         = "upstream_failed"
	codeUnavailable      = "unavailable"
	codeTimeout          = "timeout"
	codeAborted          = "aborted"
)

func codeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return codeBadRequest
	case http.StatusUnauthorized:
		return codeUnauthorized
	case http.StatusNotFound:
		return codeNotFound
	case http.StatusMethodNotAllowed:
		return codeMethodNotAllowed
	case http.StatusRequestEntityTooLarge:
		return codeTooLarge
	case http.StatusBadGateway:
		return codeUpstream
	case http.StatusServiceUnavailable:
		return codeUnavailable
	case http.StatusGatewayTimeout:
		return codeTimeout
	case http.StatusConflict:
		return codeAborted
	}
	if status >= 500 {
		return codeInternal
	}
	return codeBadRequest
}

func persianForCode(code string) string {
	switch code {
	case codeBadRequest:
		return "درخواست برنامه به هسته نامعتبر بود."
	case codeUnauthorized:
		return "نشست برنامه با هسته منقضی شده است؛ برنامه را دوباره باز کنید."
	case codeNotFound:
		return "این قابلیت در نسخهٔ فعلی هسته وجود ندارد؛ برنامه را به‌روزرسانی کنید."
	case codeMethodNotAllowed:
		return "درخواست برنامه به هسته نامعتبر بود."
	case codeTooLarge:
		return "حجم درخواست بیش از حد مجاز است."
	case codeUpstream:
		return "عملیات در شبکه ناموفق بود؛ دوباره تلاش کنید."
	case codeUnavailable:
		return "هسته هنوز آماده نیست؛ چند لحظه بعد دوباره تلاش کنید."
	case codeTimeout:
		return "زمان پاسخ هسته به پایان رسید؛ دوباره تلاش کنید."
	case codeAborted:
		return "اتصال لغو شد."
	}
	return "خطای داخلی هسته رخ داد؛ دوباره تلاش کنید."
}

// errorBody builds the shared error shape.
func errorBody(status int, detail string) map[string]any {
	code := codeForStatus(status)
	return map[string]any{
		"error":      strings.TrimSpace(detail),
		"code":       code,
		"message_fa": persianForCode(code),
	}
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, errorBody(status, detail))
}

// routeTimeouts bounds each request so a hung probe cannot pin a handler
// goroutine (and its sockets) forever. Unlisted routes get defaultTimeout.
var routeTimeouts = map[string]time.Duration{
	"/v1/health":           5 * time.Second,
	"/v1/asi/status":       5 * time.Second,
	"/v1/status":           5 * time.Second,
	"/v1/connect":          3 * time.Minute,
	"/v1/disconnect":       30 * time.Second,
	"/v1/test-ip":          30 * time.Second,
	"/v1/diagnostics":      2 * time.Minute,
	"/v1/diagnostics/heal": 3 * time.Minute,
	"/v1/download-update":  290 * time.Second, // under the server's 5m WriteTimeout
}

const defaultTimeout = 60 * time.Second

// withMiddleware wraps the mux with panic recovery, per-route timeouts and
// conversion of plain-text http.Error replies into the JSON error shape.
func (s *Server) withMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jw := &jsonErrorWriter{ResponseWriter: w}
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				log.Printf("ipc: panic in %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
				if !jw.wroteHeader {
					writeError(w, http.StatusInternalServerError, fmt.Sprint(rec))
				}
				return
			}
			jw.finish()
		}()

		timeout, ok := routeTimeouts[r.URL.Path]
		if !ok {
			timeout = defaultTimeout
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		next.ServeHTTP(jw, r.WithContext(ctx))
	})
}

// jsonErrorWriter buffers plain-text error replies (http.Error, http.NotFound,
// MaxBytesReader) and re-emits them as JSON, so every error the Flutter client
// sees has the same shape. Successful and JSON replies pass straight through.
type jsonErrorWriter struct {
	http.ResponseWriter
	wroteHeader bool
	capturing   bool
	status      int
	buf         bytes.Buffer
}

func (j *jsonErrorWriter) WriteHeader(status int) {
	if j.wroteHeader {
		return
	}
	j.wroteHeader = true
	ct := j.Header().Get("Content-Type")
	if status >= 400 && !strings.HasPrefix(ct, "application/json") {
		j.capturing = true
		j.status = status
		return
	}
	j.ResponseWriter.WriteHeader(status)
}

func (j *jsonErrorWriter) Write(p []byte) (int, error) {
	if !j.wroteHeader {
		j.WriteHeader(http.StatusOK)
	}
	if j.capturing {
		if j.buf.Len() < 4096 {
			j.buf.Write(p)
		}
		return len(p), nil
	}
	return j.ResponseWriter.Write(p)
}

func (j *jsonErrorWriter) Flush() {
	if f, ok := j.ResponseWriter.(http.Flusher); ok && !j.capturing {
		f.Flush()
	}
}

func (j *jsonErrorWriter) finish() {
	if !j.capturing {
		return
	}
	h := j.ResponseWriter.Header()
	h.Del("Content-Length")
	h.Del("X-Content-Type-Options")
	writeError(j.ResponseWriter, j.status, j.buf.String())
}

// registerAPIExtras adds the routes introduced with the hardened API.
func (s *Server) registerAPIExtras(mux *http.ServeMux) {
	s.startedAt = time.Now()
	mux.HandleFunc("/v1/health", s.auth(s.handleHealth))
	mux.HandleFunc("/v1/asi/status", s.auth(s.handleASIStatus))
}

// handleASIStatus returns deterministic, read-only evidence and a council
// recommendation. It does not probe or mutate the network. Missing independent
// DNS, route, or transport evidence remains DATA_UNTRUSTED.
func (s *Server) handleASIStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	snap := s.orch.Snapshot()
	latencyMS := -1
	if snap.Stats.RealDelayMS > 0 {
		latencyMS = snap.Stats.RealDelayMS
	}
	now := time.Now()
	evidence := asi.CaptureRuntimeSnapshot(now, snap.State, snap.ActiveCore, latencyMS, time.Minute)
	platformSnapshots := []asi.Snapshot{evidence}
	for _, observer := range asi.PlatformObservers() {
		observations, err := observer.Observe(r.Context(), now)
		if err != nil { continue }
		platformSnapshots = append(platformSnapshots, asi.BuildSnapshot(now, observations))
	}
	evidence = asi.MergeSnapshots(now, platformSnapshots...)
	decision := asi.EvaluateEvidence(evidence)
	writeJSON(w, http.StatusOK, map[string]any{
		"mode": "recommendation_only",
		"read_only": true,
		"evidence": evidence,
		"decision": decision,
	})
}

// handleHealth is a cheap liveness probe for the UI: it proves the engine is
// running and that the session token is valid, and reports the build.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	version, build := s.orch.BuildInfo()
	snap := s.orch.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"api_version":    APIVersion,
		"version":        version,
		"build":          build,
		"os":             runtime.GOOS,
		"state":          snap.State,
		"uptime_seconds": int64(time.Since(s.startedAt).Seconds()),
	})
}

// writeConnectError reports a failed /v1/connect. The engine already phrased
// the reason in Persian in the snapshot, so that text becomes message_fa. A
// connect cancelled by Disconnect is a 409, not a server failure.
func writeConnectError(w http.ResponseWriter, err error, snap orchestrator.StatusSnapshot) {
	status := http.StatusBadGateway
	if errors.Is(err, orchestrator.ErrConnectAborted) {
		status = http.StatusConflict
	}
	body := errorBody(status, err.Error())
	if fa := strings.TrimSpace(snap.ErrorMessageFA); fa != "" && status != http.StatusConflict {
		body["message_fa"] = fa
	}
	body["status"] = snap
	writeJSON(w, status, body)
}

func methodNotAllowed(w http.ResponseWriter, allowed string) {
	w.Header().Set("Allow", allowed)
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}

// Country codes are ISO 3166-1 alpha-2, plus short internal buckets such as
// "unknown" for servers without a flag.
var countryCodeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{1,15}$`)

// validateConnect rejects values the orchestrator would otherwise carry into
// generated core configs. Empty values keep their defaults.
func validateConnect(tunnel model.TunnelMode, engine model.EngineMode, country model.CountryPreference) (model.TunnelMode, model.EngineMode, model.CountryPreference, error) {
	switch tunnel {
	case "":
		tunnel = model.TunnelModeTUN
	case model.TunnelModeTUN, model.TunnelModeProxy:
	default:
		return tunnel, engine, country, fmt.Errorf("unknown tunnel_mode %q", tunnel)
	}
	switch engine {
	case "":
		engine = model.EngineModeAuto
	case model.EngineModeAuto, model.EngineModeSingBoxFast, model.EngineModeXrayAntiDPI,
		model.EngineModeSidecarModern, model.EngineModeSidecarEmergency,
		model.EngineModeDPIDesync, model.EngineModeBatterySaver:
	default:
		return tunnel, engine, country, fmt.Errorf("unknown engine_mode %q", engine)
	}
	code := strings.TrimSpace(country.Code)
	if country.Auto || code == "" || strings.EqualFold(code, "auto") {
		country = model.CountryPreference{Auto: true}
	} else if !countryCodeRe.MatchString(code) {
		return tunnel, engine, country, fmt.Errorf("invalid country code %q", code)
	} else {
		country = model.CountryPreference{Code: code}
	}
	return tunnel, engine, country, nil
}
