package probe

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

const (
	// probeAlpha is the EWMA weight of a single Real Delay probe outcome. Probes
	// are cheap and noisy, so they move the success rate slowly.
	probeAlpha = 0.2
	// connectAlpha is the EWMA weight of a full connection attempt (core start
	// plus end-to-end health check), which is a much stronger signal.
	connectAlpha = 0.4
	// unknownSuccessPrior is the success rate assumed for a node with no history.
	// It sits below a proven node (~1.0) and above a repeatedly failing one.
	unknownSuccessPrior = 0.7
	// failurePenaltyHalfLife controls how quickly a recent failure is forgiven.
	failurePenaltyHalfLife = 20 * time.Minute
	// maxHistoryEntries bounds the persisted history file.
	maxHistoryEntries = 512
)

// NodeStats is the persisted connection history of one endpoint.
type NodeStats struct {
	SuccessEWMA         float64 `json:"success_ewma"`
	DelayEWMA           float64 `json:"delay_ewma_ms,omitempty"`
	Samples             int     `json:"samples"`
	ConsecutiveFailures int     `json:"consecutive_failures,omitempty"`
	LastSuccessUnix     int64   `json:"last_success_unix,omitempty"`
	LastFailureUnix     int64   `json:"last_failure_unix,omitempty"`
}

func (s NodeStats) lastActivity() int64 {
	if s.LastSuccessUnix > s.LastFailureUnix {
		return s.LastSuccessUnix
	}
	return s.LastFailureUnix
}

// History keeps an exponentially weighted success rate and recent-failure
// record per endpoint so automatic selection prefers servers that have
// actually worked on this network, not only the ones that answer fastest once.
// A nil *History is valid and behaves as "no history".
type History struct {
	mu    sync.Mutex
	path  string
	nodes map[string]NodeStats
	now   func() time.Time
}

// NewHistory loads history from path (if it exists). An empty path keeps the
// history in memory only. A corrupt file is ignored rather than failing startup.
func NewHistory(path string) *History {
	h := &History{path: path, nodes: map[string]NodeStats{}, now: time.Now}
	if path == "" {
		return h
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return h
	}
	var stored map[string]NodeStats
	if err := json.Unmarshal(raw, &stored); err == nil {
		for k, v := range stored {
			if k == "" || math.IsNaN(v.SuccessEWMA) {
				continue
			}
			v.SuccessEWMA = clamp01(v.SuccessEWMA)
			h.nodes[k] = v
		}
	}
	return h
}

// NodeKey identifies an endpoint independently of feed IDs, which are
// renumbered on every feed regeneration.
func NodeKey(n model.Node) string {
	return fmt.Sprintf("%s|%s|%d", strings.ToLower(n.Protocol), strings.ToLower(n.Address), n.Port)
}

// Stats returns the recorded history for node.
func (h *History) Stats(n model.Node) (NodeStats, bool) {
	if h == nil {
		return NodeStats{}, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.nodes[NodeKey(n)]
	return s, ok
}

// RecordProbe folds one Real Delay probe outcome into the node's history.
func (h *History) RecordProbe(n model.Node, ok bool, delayMS int) {
	h.record(n, ok, delayMS, probeAlpha, false)
}

// RecordConnect folds one full connection attempt into the node's history.
// Only connection failures count as "recent failures" for the penalty.
func (h *History) RecordConnect(n model.Node, ok bool, delayMS int) {
	h.record(n, ok, delayMS, connectAlpha, true)
}

func (h *History) record(n model.Node, ok bool, delayMS int, alpha float64, strong bool) {
	if h == nil || n.Address == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	key := NodeKey(n)
	s, seen := h.nodes[key]
	if !seen {
		s.SuccessEWMA = unknownSuccessPrior
	}
	outcome := 0.0
	if ok {
		outcome = 1.0
	}
	s.SuccessEWMA = clamp01((1-alpha)*s.SuccessEWMA + alpha*outcome)
	s.Samples++
	now := h.now().Unix()
	if ok {
		s.LastSuccessUnix = now
		// A probe only proves the endpoint answers; only a real connection
		// clears the recent-failure record.
		if strong {
			s.ConsecutiveFailures = 0
		}
		if delayMS > 0 {
			if s.DelayEWMA <= 0 {
				s.DelayEWMA = float64(delayMS)
			} else {
				s.DelayEWMA = 0.7*s.DelayEWMA + 0.3*float64(delayMS)
			}
		}
	} else if strong {
		s.LastFailureUnix = now
		s.ConsecutiveFailures++
	}
	h.nodes[key] = s
}

// successRate returns the EWMA success rate or the neutral prior.
func (h *History) successRate(n model.Node) float64 {
	s, ok := h.Stats(n)
	if !ok || s.Samples == 0 {
		return unknownSuccessPrior
	}
	return s.SuccessEWMA
}

// failurePenalty is in [0, 0.5]: it grows with consecutive connection failures
// and decays with a half-life since the last one, so a server that just failed
// is tried after its peers but is forgiven later.
func (h *History) failurePenalty(n model.Node, now time.Time) float64 {
	s, ok := h.Stats(n)
	if !ok || s.ConsecutiveFailures == 0 || s.LastFailureUnix == 0 {
		return 0
	}
	age := now.Sub(time.Unix(s.LastFailureUnix, 0))
	if age < 0 {
		age = 0
	}
	decay := math.Pow(0.5, float64(age)/float64(failurePenaltyHalfLife))
	strength := math.Min(float64(s.ConsecutiveFailures), 3) / 3
	return 0.5 * strength * decay
}

// Save writes the history atomically, keeping the most recently active entries.
func (h *History) Save() error {
	if h == nil || h.path == "" {
		return nil
	}
	h.mu.Lock()
	keys := make([]string, 0, len(h.nodes))
	for k := range h.nodes {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		ai, aj := h.nodes[keys[i]].lastActivity(), h.nodes[keys[j]].lastActivity()
		if ai != aj {
			return ai > aj
		}
		return keys[i] < keys[j]
	})
	if len(keys) > maxHistoryEntries {
		for _, k := range keys[maxHistoryEntries:] {
			delete(h.nodes, k)
		}
	}
	raw, err := json.Marshal(h.nodes)
	h.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0o755); err != nil {
		return err
	}
	tmp := h.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, h.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func clamp01(v float64) float64 {
	switch {
	case v < 0:
		return 0
	case v > 1:
		return 1
	default:
		return v
	}
}

// Clear wipes every recorded endpoint history from memory and disk
// (wave 2.4.0 anonymous mode). The history stays usable afterwards.
func (h *History) Clear() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.nodes = map[string]NodeStats{}
	path := h.path
	h.mu.Unlock()
	if path != "" {
		_ = os.Remove(path)
		_ = os.Remove(path + ".tmp")
	}
}
