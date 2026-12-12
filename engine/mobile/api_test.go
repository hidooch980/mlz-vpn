package mobile

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/asi"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/orchestrator"
)

func decode(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("not JSON: %q", raw)
	}
	return m
}

// Regression: a Go panic inside a gomobile call killed the Android process.
func TestRecoverJSONTurnsPanicIntoError(t *testing.T) {
	out := func() (out string) {
		defer recoverJSON("Boom", &out)
		panic("boom")
	}()
	m := decode(t, out)
	if m["code"] != "internal_error" || m["error"] == "" {
		t.Fatalf("unexpected panic reply: %v", m)
	}
}

// Regression: calls before Init returned the English "engine not initialized",
// which the UI could only flatten into a generic message.
func TestNotInitializedRepliesArePersian(t *testing.T) {
	mu.Lock()
	saved := orch
	orch = nil
	mu.Unlock()
	defer func() { mu.Lock(); orch = saved; mu.Unlock() }()

	for name, raw := range map[string]string{
		"Connect":          Connect("auto", "auto", true),
		"ToggleLANSharing": ToggleLANSharing(true, false),
		"CheckAppUpdate":   CheckAppUpdate(),
	} {
		m := decode(t, raw)
		if m["code"] != "not_initialized" {
			t.Fatalf("%s: unexpected reply %v", name, m)
		}
		if s, _ := m["error"].(string); s == "" || s[0] < 0x80 {
			t.Fatalf("%s: error should be Persian, got %q", name, s)
		}
	}
	h := decode(t, Health())
	if h["ok"] != true || h["initialized"] != false {
		t.Fatalf("unexpected health: %v", h)
	}
	if st := decode(t, GetStatusJSON()); st["state"] != "disconnected" {
		t.Fatalf("unexpected status: %v", st)
	}
}

// Regression: Connect discarded the orchestrator's error, and a connect the
// user cancelled looked like a failure to the Kotlin service.
func TestConnectResultJSON(t *testing.T) {
	snap := orchestrator.StatusSnapshot{State: model.StateError, ErrorMessageFA: "سرور پیدا نشد"}
	m := decode(t, connectResultJSON(snap, errors.New("no candidate nodes")))
	if m["error"] != "سرور پیدا نشد" || m["code"] != "connect_failed" || m["state"] != "error" {
		t.Fatalf("failure not reported: %v", m)
	}
	m = decode(t, connectResultJSON(orchestrator.StatusSnapshot{State: model.StateDisconnected}, errors.Join(orchestrator.ErrConnectAborted, errors.New("canceled"))))
	if m["aborted"] != true || m["error"] != nil {
		t.Fatalf("abort not reported: %v", m)
	}
	m = decode(t, connectResultJSON(orchestrator.StatusSnapshot{State: model.StateConnected}, nil))
	if m["state"] != "connected" || m["error"] != nil {
		t.Fatalf("success polluted: %v", m)
	}
}

func TestGetASIStatusIsReadOnlyAndFailsClosedWithoutIndependentEvidence(t *testing.T) {
	mu.Lock()
	saved := orch
	orch = nil
	mu.Unlock()
	defer func() { mu.Lock(); orch = saved; mu.Unlock() }()

	response := decode(t, GetASIStatusJSON())
	if response["mode"] != "recommendation_only" || response["read_only"] != true {
		t.Fatalf("unexpected ASI response metadata: %v", response)
	}
	decision, ok := response["decision"].(map[string]any)
	if !ok || decision["code"] != "DATA_UNTRUSTED" || decision["requires_human_approval"] != true {
		t.Fatalf("missing evidence must fail closed, got: %v", response["decision"])
	}
	evidence, ok := response["evidence"].(map[string]any)
	if !ok || evidence["evidence"] == nil {
		t.Fatalf("missing evidence snapshot: %v", response["evidence"])
	}
}

func TestRecordAndroidPlatformEvidenceDoesNotClaimDNSHealth(t *testing.T) {
	previous := asiPlatformRegistry
	asiPlatformRegistry = asi.NewEvidenceRegistry()
	defer func(){ asiPlatformRegistry = previous }()
	raw := `{"default":"wlan0","default_index":7,"interfaces":[{"name":"wlan0","dns":["192.0.2.1"]}]}`
	if err := recordAndroidPlatformEvidence(raw); err != nil { t.Fatal(err) }
	snapshot := asiPlatformRegistry.Snapshot(time.Now())
	route := snapshot.Evidence[asi.ObservationRouteState]
	if route.Quality != asi.QualityValid || route.Observation.State != asi.StateUp {
		t.Fatalf("active default network not reflected: %+v",route)
	}
	dns := snapshot.Evidence[asi.ObservationDNSState]
	if dns.Quality != asi.QualityValid || dns.Observation.State != asi.StateUnknown {
		t.Fatalf("configured DNS was incorrectly treated as healthy: %+v",dns)
	}
	if err := recordAndroidPlatformEvidence("{invalid"); err == nil {
		t.Fatal("malformed Android network snapshot accepted")
	}
}
