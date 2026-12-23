package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/parser"
)

// FeedSourceConfig defines the signed GitHub/CDN mirrors, trusted Ed25519 public key,
// and embedded emergency seed URIs used when offline or under heavy cold-start censorship.
type FeedSourceConfig struct {
	PublicKeyBase64 string
	// NextPublicKeyBase64 is the rotation slot (wave 1.1.0): while non-empty,
	// feeds signed by either the current or the next key are accepted. It
	// ships empty and is filled by the owner during a key rotation; see
	// docs/FEED-KEY-ROTATION-FA.md.
	NextPublicKeyBase64 string
	// FeedURLs is the failover order of signed-feed mirrors (built-ins first,
	// then any independent mirror). Every response is signature-verified
	// before use, whichever mirror served it.
	FeedURLs      []string
	EmbeddedSeeds []model.FeedNode
	// StatePath persists the last accepted signed sequence across restarts.
	StatePath string
	// CachePath persists the raw bytes of the last verified feed so a restart
	// (or an offline launch) can reuse it instead of the tiny emergency seeds.
	// The cached copy is re-verified against the pinned key on load.
	CachePath string
}

// trustedKeys returns the feed keys accepted during a rotation window:
// the current key plus the (possibly empty) next-key slot.
func (c FeedSourceConfig) trustedKeys() []string {
	return []string{c.PublicKeyBase64, c.NextPublicKeyBase64}
}

// MaxCachedFeedAge bounds how old an on-disk cached feed may be (measured from
// its signed generated_at) and still be loaded after a restart. It is longer
// than the online freshness window because the cache is only a fallback until
// the next successful sync, and every node is still filtered by Real Delay.
const MaxCachedFeedAge = 72 * time.Hour

// Fetcher maintains cached verified nodes and refreshes every 5 minutes (15 min in battery saver).
type Fetcher struct {
	mu           sync.RWMutex
	syncMu       sync.Mutex // singleflight: one sync at a time (wave 2.8.0)
	cfg          FeedSourceConfig
	lastETag     string
	lastSequence int64
	// lastFetched is the last time a signed feed was successfully verified
	// (new or unchanged). It is what the UI shows as "last sync".
	lastFetched time.Time
	// lastAttempt is the last time any sync was attempted. Scheduling uses it
	// so a failing mirror is retried on the refresh interval, not every tick.
	lastAttempt  time.Time
	cachedFeed   *model.FeedPayload
	cachedNodes  []model.Node
	activeClient *http.Client
	// Wave 2.1.0 honest feed status for UI and diagnostics reports.
	source  string // "network" | "cache" | "seeds"
	lastErr error
	// feed-smart: consecutive failed syncs drive an exponential retry
	// backoff; lastGoodMirror is tried first on the next sync.
	failures       int
	nextRetry      time.Time
	lastGoodMirror string
}

// FeedStatus is the honest, user-visible state of the signed feed.
type FeedStatus struct {
	Source      string // network | cache | seeds
	GeneratedAt time.Time
	AgeSeconds  int64
	Stale       bool
	NodeCount   int
	LastError   string
	// feed-smart honest retry state for UI/diagnostics.
	Urgent              bool
	ConsecutiveFailures int
	NextRetryInSeconds  int64
}

// FeedStatus returns the current feed state; a stale feed is labelled,
// never hidden.
func (f *Fetcher) FeedStatus(now time.Time) FeedStatus {
	f.mu.RLock()
	defer f.mu.RUnlock()
	st := FeedStatus{Source: f.source, NodeCount: len(f.cachedNodes)}
	if st.Source == "" {
		st.Source = "seeds"
		st.NodeCount = len(f.cfg.EmbeddedSeeds)
	}
	if f.cachedFeed != nil {
		st.GeneratedAt = f.cachedFeed.GeneratedAt
		st.AgeSeconds = int64(now.Sub(f.cachedFeed.GeneratedAt).Seconds())
		if st.AgeSeconds < 0 {
			st.AgeSeconds = 0
		}
		st.Stale = IsFeedStale(f.cachedFeed, now)
	} else {
		st.Stale = true
	}
	if f.lastErr != nil {
		st.LastError = f.lastErr.Error()
	}
	st.Urgent = f.cachedFeed == nil || now.Sub(f.cachedFeed.GeneratedAt) > FeedUrgentAfter
	st.ConsecutiveFailures = f.failures
	if f.nextRetry.After(now) {
		st.NextRetryInSeconds = int64(f.nextRetry.Sub(now).Seconds())
	}
	return st
}

// NewFetcher constructs a 5-minute signed feed fetcher.
func NewFetcher(cfg FeedSourceConfig) *Fetcher {
	f := &Fetcher{
		cfg:          cfg,
		activeClient: &http.Client{Timeout: 8 * time.Second},
	}
	if cfg.StatePath != "" {
		if raw, err := os.ReadFile(cfg.StatePath); err == nil {
			if seq, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64); err == nil && seq > 0 {
				f.lastSequence = seq
			}
		}
	}
	f.loadCachedFeed(time.Now())
	return f
}

// loadCachedFeed restores the last verified feed from CachePath. A cached feed
// is only used when its signature still verifies, it is not older than
// MaxCachedFeedAge, it is not from the future, and its sequence is not below
// the persisted rollback floor.
func (f *Fetcher) loadCachedFeed(now time.Time) {
	if f.cfg.CachePath == "" {
		return
	}
	raw, err := os.ReadFile(f.cfg.CachePath)
	if err != nil {
		return
	}
	var payload model.FeedPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return
	}
	if err := VerifyFeedSignatureAny(f.cfg.trustedKeys(), &payload); err != nil {
		return
	}
	if payload.GeneratedAt.IsZero() || payload.GeneratedAt.After(now.Add(FeedFutureSkew)) {
		return
	}
	if now.Sub(payload.GeneratedAt) > MaxCachedFeedAge {
		return
	}
	if f.lastSequence > 0 && payload.Sequence < f.lastSequence {
		return
	}
	nodes := convertFeedNodes(payload.Nodes)
	if len(nodes) == 0 {
		return
	}
	f.cachedFeed = &payload
	f.cachedNodes = nodes
	f.source = "cache"
	if payload.Sequence > f.lastSequence {
		f.lastSequence = payload.Sequence
	}
}

// CachedNodes returns currently verified nodes (or embedded seeds before first online sync).
func (f *Fetcher) CachedNodes() ([]model.Node, time.Time) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if len(f.cachedNodes) == 0 {
		return convertFeedNodes(f.cfg.EmbeddedSeeds), f.lastFetched
	}
	out := make([]model.Node, len(f.cachedNodes))
	copy(out, f.cachedNodes)
	// feed-smart: a stale feed keeps working, but the fresh embedded
	// bootstrap seeds join the pool so dead feed nodes are not the only
	// option. Dedup by endpoint; feed nodes keep priority order.
	if f.cachedFeed == nil || time.Since(f.cachedFeed.GeneratedAt) > FeedUrgentAfter {
		seen := make(map[string]bool, len(out))
		for _, n := range out {
			seen[n.Address+"/"+strconv.Itoa(n.Port)+"/"+n.Protocol] = true
		}
		for _, seed := range convertFeedNodes(f.cfg.EmbeddedSeeds) {
			key := seed.Address + "/" + strconv.Itoa(seed.Port) + "/" + seed.Protocol
			if !seen[key] {
				seen[key] = true
				out = append(out, seed)
			}
		}
	}
	return out, f.lastFetched
}

// SyncIfDue refreshes the signed feed when the 5-minute (or 15-minute battery) window elapses.
// localHTTPProxyPort > 0 routes the fetch through the active tunnel; 0 falls back to direct mirrors.
//
// A verified feed whose sequence equals the one already held is "not modified":
// it returns (false, nil) and refreshes the last-sync time. Only a strictly
// lower sequence is treated as a rollback.
func (f *Fetcher) SyncIfDue(ctx context.Context, force bool, batterySaver bool, localHTTPProxyPort int) (updated bool, err error) {
	// Singleflight: background sync, connect and manual sync must not
	// race sequence checks or cache writes (wave 2.8.0).
	f.syncMu.Lock()
	defer f.syncMu.Unlock()
	now := time.Now()
	f.mu.Lock()
	urgent := f.cachedFeed == nil || now.Sub(f.cachedFeed.GeneratedAt) > FeedUrgentAfter
	if !force {
		// feed-smart: urgent (stale/no feed) retries on the short backoff
		// schedule; a fresh feed keeps the calm 5/15-minute interval.
		if urgent {
			if now.Before(f.nextRetry) {
				f.mu.Unlock()
				return false, nil
			}
		} else if !ShouldRefresh(f.lastAttempt, now, batterySaver) {
			f.mu.Unlock()
			return false, nil
		}
	}
	f.lastAttempt = now
	mirrors := f.orderedMirrorsLocked()
	f.mu.Unlock()

	client := f.clientForPort(localHTTPProxyPort)
	var lastErr error
	// Wave 2.1.0: two passes over all mirrors with backoff, so one
	// transient carrier/DNS failure does not strand the app on old nodes.
	for pass := 0; pass < 2; pass++ {
		if pass > 0 {
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case <-time.After(feedRetryBackoff):
			}
		}
		for _, mirrorURL := range mirrors {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, mirrorURL, nil)
			if reqErr != nil {
				lastErr = reqErr
				continue
			}
			resp, doErr := client.Do(req)
			if doErr != nil {
				lastErr = doErr
				continue
			}

			if resp.StatusCode != http.StatusOK {
				resp.Body.Close()
				lastErr = fmt.Errorf("mirror %s HTTP %d", mirrorURL, resp.StatusCode)
				continue
			}

			body, readErr := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
			if readErr == nil && len(body) > 4<<20 {
				readErr = errors.New("feed body exceeds 4MB limit")
			}
			newETag := resp.Header.Get("ETag")
			resp.Body.Close()
			if readErr != nil {
				lastErr = readErr
				continue
			}

			var payload model.FeedPayload
			if jsonErr := json.Unmarshal(body, &payload); jsonErr != nil {
				lastErr = jsonErr
				continue
			}

			// Fail closed: an unsigned feed is never accepted, even if configuration
			// accidentally omits the pinned Ed25519 public key.
			if sigErr := VerifyFeedSignatureAny(f.cfg.trustedKeys(), &payload); sigErr != nil {
				lastErr = sigErr
				continue
			}
			if payload.Sequence <= 0 || payload.Sequence > time.Now().Unix()+86400 {
				lastErr = fmt.Errorf("%w: implausible sequence %d", ErrFeedRollback, payload.Sequence)
				continue
			}
			if freshErr := ValidateFeedFreshness(&payload, time.Now()); freshErr != nil {
				lastErr = freshErr
				continue
			}

			f.mu.Lock()
			if f.lastSequence > 0 && payload.Sequence < f.lastSequence {
				f.mu.Unlock()
				lastErr = fmt.Errorf("%w: got %d, have %d", ErrFeedRollback, payload.Sequence, f.lastSequence)
				continue
			}
			if payload.Sequence == f.lastSequence && len(f.cachedNodes) > 0 {
				// Not modified: the same signed feed we already hold.
				f.lastFetched = time.Now()
				f.lastETag = newETag
				f.failures = 0
				f.nextRetry = time.Time{}
				f.lastGoodMirror = mirrorURL
				f.mu.Unlock()
				return false, nil
			}
			f.mu.Unlock()

			nodes := convertFeedNodes(payload.Nodes)
			if len(nodes) == 0 {
				lastErr = errors.New("verified feed contained 0 valid nodes")
				continue
			}

			f.mu.Lock()
			f.cachedFeed = &payload
			f.cachedNodes = nodes
			f.source = "network"
			f.lastErr = nil
			f.lastETag = newETag
			f.lastSequence = payload.Sequence
			f.lastFetched = time.Now()
			f.failures = 0
			f.nextRetry = time.Time{}
			f.lastGoodMirror = mirrorURL
			statePath := f.cfg.StatePath
			cachePath := f.cfg.CachePath
			f.mu.Unlock()
			if statePath != "" {
				_ = writeSequence(statePath, payload.Sequence)
			}
			if cachePath != "" {
				_ = writeFileAtomic(cachePath, body)
			}
			return true, nil
		}
	}
	f.mu.Lock()
	f.lastErr = lastErr
	f.failures++
	f.nextRetry = time.Now().Add(feedBackoff(f.failures))
	f.mu.Unlock()
	return false, lastErr
}

// feedRetryBackoff is a var so tests can shrink it.
var feedRetryBackoff = 2 * time.Second

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	fh, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := fh.Name()
	defer os.Remove(tmp)
	if err := fh.Chmod(0o600); err != nil {
		fh.Close()
		return err
	}
	if _, err := fh.Write(data); err != nil {
		fh.Close()
		return err
	}
	if err := fh.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func writeSequence(path string, seq int64) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeFileAtomic(path, []byte(strconv.FormatInt(seq, 10)))
}

func (f *Fetcher) clientForPort(proxyPort int) *http.Client {
	if proxyPort <= 0 {
		return f.activeClient
	}
	u, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", proxyPort))
	if err != nil {
		return f.activeClient
	}
	return &http.Client{
		Timeout:   8 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyURL(u)},
	}
}

func convertFeedNodes(feedNodes []model.FeedNode) []model.Node {
	out := make([]model.Node, 0, len(feedNodes))
	seen := map[string]bool{}
	for _, fn := range feedNodes {
		if len(out) >= 500 {
			break
		}
		parsed, err := parser.ParseURI(fn.ConfigURI)
		if err != nil {
			continue
		}
		// Engine/Protocol come from the parsed URI only; feed metadata
		// must not reroute a candidate to the wrong core (wave 2.8.0).
		key := parsed.Address + "/" + strconv.Itoa(parsed.Port) + "/" + parsed.Protocol
		if seen[key] {
			continue
		}
		seen[key] = true
		if fn.ID != "" {
			parsed.ID = fn.ID
		}
		if fn.Region != "" {
			parsed.Region = fn.Region
		}
		parsed.Tags = fn.Tags
		parsed.Weight = fn.Weight
		parsed.Dedicated = fn.Dedicated
		out = append(out, parsed)
	}
	return out
}

// feedBackoff is the retry delay after n consecutive failed syncs:
// 30s, 1m, 2m, then capped at 2m while urgent so a stale feed is retried
// soon without hammering the mirrors.
func feedBackoff(failures int) time.Duration {
	if failures < 1 {
		failures = 1
	}
	d := 30 * time.Second << (failures - 1)
	if d > 2*time.Minute || d <= 0 {
		d = 2 * time.Minute
	}
	return d
}

// orderedMirrorsLocked puts the last mirror that served a verified feed
// first; the rest keep their configured order. Caller holds f.mu.
func (f *Fetcher) orderedMirrorsLocked() []string {
	out := make([]string, 0, len(f.cfg.FeedURLs))
	for _, u := range f.cfg.FeedURLs {
		if u == f.lastGoodMirror && u != "" {
			out = append(out, u)
			break
		}
	}
	for _, u := range f.cfg.FeedURLs {
		if u != f.lastGoodMirror {
			out = append(out, u)
		}
	}
	return out
}
