package resilience

// Wave 1.2.0 smart protocol selection and ready-made profiles.
//
// The selector learns, per operator/network, which protocol families
// actually connect here (EWMA of real connect outcomes, persisted), boosts
// proven families, and rotates away from a family that keeps failing
// ("burned") for a cooldown instead of retrying it first on every connect.
// The operator hint comes from Android's TelephonyManager when available;
// on desktop the network fingerprint alone keys the learning, so a home
// ISP and a mobile hotspot learn separately.

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// BurnedCooldown is how long a burned protocol family stays demoted.
const BurnedCooldown = 30 * time.Minute

// burnedThreshold is the consecutive-failure count that marks a family burned.
const burnedThreshold = 3

// FamilyStats is the learned record of one protocol family on one network.
type FamilyStats struct {
	SuccessEWMA         float64 `json:"success_ewma"`
	Samples             int     `json:"samples"`
	ConsecutiveFailures int     `json:"consecutive_failures,omitempty"`
	LastSuccessUnix     int64   `json:"last_success_unix,omitempty"`
	LastFailureUnix     int64   `json:"last_failure_unix,omitempty"`
	BurnedUntilUnix     int64   `json:"burned_until_unix,omitempty"`
}

// LearningStore persists family stats keyed by operator|network|family.
type LearningStore struct {
	mu    sync.Mutex
	path  string
	stats map[string]FamilyStats
	now   func() time.Time
}

// NewLearningStore loads the store from path (missing/corrupt = empty).
func NewLearningStore(path string) *LearningStore {
	s := &LearningStore{path: path, stats: map[string]FamilyStats{}, now: time.Now}
	if path == "" {
		return s
	}
	if raw, err := os.ReadFile(path); err == nil {
		var stored map[string]FamilyStats
		if json.Unmarshal(raw, &stored) == nil {
			for k, v := range stored {
				if k != "" && !math.IsNaN(v.SuccessEWMA) {
					s.stats[k] = v
				}
			}
		}
	}
	return s
}

func learningKey(operator, networkKey, family string) string {
	op := strings.ToLower(strings.TrimSpace(operator))
	if op == "" {
		op = "unknown-operator"
	}
	return op + "|" + strings.TrimSpace(networkKey) + "|" + strings.ToLower(strings.TrimSpace(family))
}

// Record folds one real connection outcome for a protocol family.
func (s *LearningStore) Record(operator, networkKey, family string, ok bool) {
	if s == nil || family == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := learningKey(operator, networkKey, family)
	st, seen := s.stats[key]
	if !seen {
		st.SuccessEWMA = 0.5
	}
	outcome := 0.0
	if ok {
		outcome = 1
	}
	st.SuccessEWMA = clamp01f(0.6*st.SuccessEWMA + 0.4*outcome)
	st.Samples++
	now := s.now()
	if ok {
		st.ConsecutiveFailures = 0
		st.BurnedUntilUnix = 0
		st.LastSuccessUnix = now.Unix()
	} else {
		st.ConsecutiveFailures++
		st.LastFailureUnix = now.Unix()
		if st.ConsecutiveFailures >= burnedThreshold {
			st.BurnedUntilUnix = now.Add(BurnedCooldown).Unix()
		}
	}
	s.stats[key] = st
}

// Bonus returns the ranking adjustment per family for this operator/network,
// in [-0.2, 0.2]; unknown families get 0.
func (s *LearningStore) Bonus(operator, networkKey string) map[string]float64 {
	out := map[string]float64{}
	if s == nil {
		return out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := learningKey(operator, networkKey, "")
	for k, st := range s.stats {
		if !strings.HasPrefix(k, prefix) || st.Samples == 0 {
			continue
		}
		family := strings.TrimPrefix(k, prefix)
		out[family] = (clamp01f(st.SuccessEWMA) - 0.5) * 0.4
	}
	return out
}

// Burned returns families currently in burned cooldown on this network.
func (s *LearningStore) Burned(operator, networkKey string) map[string]bool {
	out := map[string]bool{}
	if s == nil {
		return out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := learningKey(operator, networkKey, "")
	now := s.now().Unix()
	for k, st := range s.stats {
		if strings.HasPrefix(k, prefix) && st.BurnedUntilUnix > now {
			out[strings.TrimPrefix(k, prefix)] = true
		}
	}
	return out
}

// Stats returns one family's record (diagnostics/tests).
func (s *LearningStore) Stats(operator, networkKey, family string) (FamilyStats, bool) {
	if s == nil {
		return FamilyStats{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.stats[learningKey(operator, networkKey, family)]
	return st, ok
}

// Save persists atomically (0600); a no-op for in-memory stores.
func (s *LearningStore) Save() error {
	if s == nil || s.path == "" {
		return nil
	}
	s.mu.Lock()
	raw, err := json.Marshal(s.stats)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func clamp01f(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// ProtocolProfile is a ready-made wave 1.2.0 profile (item 13): the UI
// picks it, the engine applies exactly these behaviours.
type ProtocolProfile struct {
	Mode         model.EngineMode
	TitleFA      string
	Multipath    bool // keep two servers up, seamless failover
	FragmentTLS  bool // ClientHello + record fragmentation on plain TLS
	RotateUTLS   bool // new uTLS fingerprint per connection
	PreferDoQ    bool // DoQ final instead of DoH
	ByeDPIChain  bool // chain dial through local ByeDPI when binary exists
	EmergencyDNS bool // try DNS tunnel / emergency chain earlier
	// Wave 1.3.0 user profiles layered on the protocol profiles.
	BankingDirect bool // domestic banking/payment domains direct, rest tunnel
	LowJitter     bool // gaming: jitter dominates the quality term
	Streaming     bool // streaming: throughput + stability + country first
}

// ProfileForMode maps an engine mode to its profile, if it is one.
func ProfileForMode(mode model.EngineMode) (ProtocolProfile, bool) {
	switch mode {
	case model.EngineModeProfileSpeed:
		return ProtocolProfile{Mode: mode, TitleFA: "سرعت", Multipath: true}, true
	case model.EngineModeProfileGaming:
		return ProtocolProfile{Mode: mode, TitleFA: "بازی", Multipath: true, LowJitter: true}, true
	case model.EngineModeProfileStreaming:
		// Country choice stays the user's; ranking weights measured
		// throughput and stability, multipath hides a dying path.
		return ProtocolProfile{Mode: mode, TitleFA: "استریم", Multipath: true, Streaming: true}, true
	case model.EngineModeProfileBanking:
		// Banking/payment domains direct (routing.BankingDirectSuffixes),
		// everything else tunnels; no multipath so the exit stays stable
		// for sessions that bind to one IP.
		return ProtocolProfile{Mode: mode, TitleFA: "بانکی", BankingDirect: true}, true
	case model.EngineModeProfileAntiFilter:
		return ProtocolProfile{Mode: mode, TitleFA: "ضدفیلتر شدید",
			FragmentTLS: true, RotateUTLS: true, PreferDoQ: true, ByeDPIChain: true}, true
	case model.EngineModeProfileEmergency:
		return ProtocolProfile{Mode: mode, TitleFA: "اضطراری",
			FragmentTLS: true, RotateUTLS: true, PreferDoQ: true,
			ByeDPIChain: true, EmergencyDNS: true}, true
	}
	return ProtocolProfile{}, false
}

// utlsRotation mirrors cores.UTLSFingerprints without an import cycle
// (cores does not import resilience; resilience must not import cores).
var utlsRotation = []string{"chrome", "firefox", "edge", "safari", "ios", "android", "randomized"}

// ApplyProfileHints applies fragmentation, uTLS rotation and ECH opt-in to
// candidate nodes for one connection attempt. seed varies per connect so
// the fingerprint rotates; previous is never repeated. Params are copied,
// cached feed nodes are never mutated. ECH is enabled only when the node
// advertises it (ech=1 / ech_config / ech_capable=1): forcing ECH on a
// server without it would break every candidate.
func ApplyProfileHints(nodes []model.Node, profile ProtocolProfile, seed uint64, previousFP string) []model.Node {
	if !profile.FragmentTLS && !profile.RotateUTLS {
		return nodes
	}
	fp := utlsRotation[seed%uint64(len(utlsRotation))]
	if fp == previousFP {
		fp = utlsRotation[(seed+1)%uint64(len(utlsRotation))]
	}
	out := make([]model.Node, len(nodes))
	for i, n := range nodes {
		out[i] = n
		if n.Engine != "" && n.Engine != model.CoreSingBox && n.Engine != model.CoreXray {
			continue
		}
		class := ClassOf(n)
		isReality := class == ClassReality
		tlsLike := isReality || class == ClassTLS || class == ClassCDN ||
			class == ClassCDNClean || class == ClassStealth
		if !tlsLike {
			continue
		}
		params := make(map[string]string, len(n.Params)+3)
		for k, v := range n.Params {
			params[k] = v
		}
		if profile.FragmentTLS && !isReality {
			if params["tls_fragment"] == "" {
				params["tls_fragment"] = "1"
			}
			if params["tls_record_fragment"] == "" {
				params["tls_record_fragment"] = "1"
			}
		}
		if profile.RotateUTLS && (params["fp"] == "" || params["utls_rotate"] == "1") {
			params["fp"] = fp
		}
		if params["ech_capable"] == "1" && params["ech"] == "" && !isReality {
			params["ech"] = "1"
		}
		out[i].Params = params
	}
	return out
}
