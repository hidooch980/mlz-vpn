// Package healthreport implements wave 2.6.0 anonymous server-health
// reporting. It is opt-in only (default off): without explicit consent
// nothing is recorded for sending and nothing is sent. Reports contain
// only aggregate counters per protocol/carrier/result — never an IP,
// identifier, server address, or config. The receiving endpoint does
// not exist yet (no SHAH server), so the sender is adapter-ready: with
// no endpoint configured, Flush is a no-op and the queue stays local.
package healthreport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Event is one aggregate counter bucket. No identifiers by design.
type Event struct {
	Protocol string `json:"protocol"`
	Carrier  string `json:"carrier"`
	Result   string `json:"result"` // "ok" | "fail"
	Day      string `json:"day"`    // UTC date only, no timestamp
	Count    int    `json:"count"`
}

type state struct {
	OptIn  bool    `json:"opt_in"`
	Events []Event `json:"events"`
}

// Reporter queues aggregate events locally and flushes them only when
// the user opted in AND a receiver endpoint is configured.
type Reporter struct {
	mu       sync.Mutex
	path     string
	endpoint string // empty = adapter-ready, never sends
	client   *http.Client
	st       state
}

// New loads (or creates) the local queue at dir/health-report.json.
// A missing/corrupt file means opt-in off and an empty queue.
func New(dir, endpoint string) *Reporter {
	r := &Reporter{path: filepath.Join(dir, "health-report.json"), endpoint: endpoint,
		client: &http.Client{Timeout: 15 * time.Second}}
	if data, err := os.ReadFile(r.path); err == nil {
		_ = json.Unmarshal(data, &r.st)
	}
	return r
}

func (r *Reporter) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(r.st)
	if err != nil {
		return err
	}
	return os.WriteFile(r.path, data, 0o600)
}

// OptIn reports the current consent state (default false).
func (r *Reporter) OptIn() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st.OptIn
}

// SetOptIn records explicit consent. Turning it off wipes the queue.
func (r *Reporter) SetOptIn(on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.OptIn = on
	if !on {
		r.st.Events = nil
	}
	return r.saveLocked()
}

// Record adds one aggregate outcome. Without opt-in it is a no-op:
// nothing is stored for sending.
func (r *Reporter) Record(protocol, carrier string, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.st.OptIn {
		return
	}
	result := "fail"
	if ok {
		result = "ok"
	}
	day := time.Now().UTC().Format("2006-01-02")
	for i := range r.st.Events {
		e := &r.st.Events[i]
		if e.Protocol == protocol && e.Carrier == carrier && e.Result == result && e.Day == day {
			e.Count++
			_ = r.saveLocked()
			return
		}
	}
	r.st.Events = append(r.st.Events, Event{Protocol: protocol, Carrier: carrier, Result: result, Day: day, Count: 1})
	_ = r.saveLocked()
}

// Pending returns the queued aggregate events (for UI/diagnostics).
func (r *Reporter) Pending() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.st.Events...)
}

// Flush sends the queue only with opt-in and a configured endpoint.
// Without either it sends nothing and returns sent=false. The queue
// is cleared only after a 2xx response.
func (r *Reporter) Flush(ctx context.Context) (sent bool, err error) {
	r.mu.Lock()
	if !r.st.OptIn || r.endpoint == "" || len(r.st.Events) == 0 {
		r.mu.Unlock()
		return false, nil
	}
	payload, err := json.Marshal(map[string]any{"schema": "mlz.health.v1", "events": r.st.Events})
	r.mu.Unlock()
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(payload))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return false, fmt.Errorf("health report receiver: HTTP %d", resp.StatusCode)
	}
	r.mu.Lock()
	r.st.Events = nil
	err = r.saveLocked()
	r.mu.Unlock()
	return true, err
}
