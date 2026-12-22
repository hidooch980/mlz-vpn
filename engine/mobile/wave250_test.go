package mobile

import (
	"errors"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/orchestrator"
)

// Wave 2.5.0: a connect budget timeout reaches Kotlin as a visible
// Persian failure (code connect_timeout), never as a silent abort.
func TestConnectTimeoutJSONIsVisibleFailure(t *testing.T) {
	snap := orchestrator.StatusSnapshot{
		State:          model.StateError,
		ErrorMessageFA: "زمان اتصال به پایان رسید؛ سرور سالمی در مهلت مقرر پیدا نشد. دوباره تلاش کنید.",
	}
	m := decode(t, connectResultJSON(snap, errors.Join(orchestrator.ErrConnectTimeout, errors.New("deadline"))))
	if m["code"] != "connect_timeout" || m["aborted"] == true {
		t.Fatalf("timeout must be a visible failure: %v", m)
	}
	if s, _ := m["error"].(string); !strings.Contains(s, "زمان اتصال") {
		t.Fatalf("timeout error must be Persian: %v", m)
	}
}

// Wave 2.5.0: a second simultaneous Connect is rejected in Persian
// instead of racing the running attempt.
func TestSecondConnectRejected(t *testing.T) {
	mu.Lock()
	savedOrch, savedFlight := orch, connectInFlight
	orch = orchestrator.New(orchestrator.Config{}, nil)
	connectInFlight = true
	mu.Unlock()
	defer func() {
		mu.Lock()
		orch, connectInFlight = savedOrch, savedFlight
		mu.Unlock()
	}()
	m := decode(t, Connect("auto", "auto", true))
	if m["code"] != "connect_in_progress" {
		t.Fatalf("second connect = %v", m)
	}
	if s, _ := m["error"].(string); s == "" || s[0] < 0x80 {
		t.Fatalf("rejection must be Persian: %v", m)
	}
}

// Wave 2.5.0: empty network snapshots are rejected before the TUN with a
// precise Persian error; a real interface passes.
func TestValidateNetworkSnapshot(t *testing.T) {
	for _, raw := range []string{"", "{}", "not json", `{"default":"","interfaces":[]}`,
		`{"interfaces":[{"name":"tun0","index":9,"flags":1,"addresses":["172.19.0.1/30"]}]}`,
		`{"interfaces":[{"name":"wlan0","index":3,"flags":0,"addresses":["192.168.1.5/24"]}]}`} {
		if _, err := validateNetworkSnapshot(raw); err == nil {
			t.Errorf("snapshot %q must be rejected", raw)
		} else if !strings.Contains(err.Error(), "شبکه") {
			t.Errorf("rejection must be precise Persian: %v", err)
		}
	}
	good := `{"default":"wlan0","default_index":3,"interfaces":[{"name":"wlan0","index":3,"mtu":1500,"flags":33,"addresses":["192.168.1.5/24"],"dns":["192.168.1.1"],"type":1}]}`
	snap, err := validateNetworkSnapshot(good)
	if err != nil || snap.Default != "wlan0" || len(snap.Interfaces) != 1 {
		t.Fatalf("good snapshot rejected: %+v %v", snap, err)
	}
}
