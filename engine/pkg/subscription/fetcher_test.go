package subscription

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func signedFeed(t *testing.T, priv ed25519.PrivateKey, seq int64, generated time.Time, ttl int) []byte {
	t.Helper()
	canon := canonicalFeed{
		Schema:      ExpectedFeedSchema,
		Sequence:    seq,
		GeneratedAt: generated.UTC(),
		TTLSeconds:  ttl,
		Nodes: []model.FeedNode{
			{ID: "n1", Engine: model.CoreSingBox, Protocol: "hysteria2", Region: "NL", ConfigURI: "hysteria2://a@b:443"},
		},
	}
	msg, err := json.Marshal(canon)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, msg)
	payload := model.FeedPayload{
		Schema:      canon.Schema,
		Sequence:    canon.Sequence,
		GeneratedAt: canon.GeneratedAt,
		TTLSeconds:  canon.TTLSeconds,
		Nodes:       canon.Nodes,
		Signature:   base64.StdEncoding.EncodeToString(sig),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestFetcherRejectsRollbackAndExpiredFeed(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	body := signedFeed(t, priv, 10, now, 300)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	cfg := FeedSourceConfig{
		PublicKeyBase64: base64.StdEncoding.EncodeToString(pub),
		FeedURLs:        []string{srv.URL},
		StatePath:       filepath.Join(t.TempDir(), "seq"),
	}
	f := NewFetcher(cfg)
	updated, err := f.SyncIfDue(context.Background(), true, false, 0)
	if err != nil || !updated {
		t.Fatalf("initial sync: updated=%v err=%v", updated, err)
	}
	nodes, _ := f.CachedNodes()
	if len(nodes) != 1 {
		t.Fatalf("expected accepted node, got %d", len(nodes))
	}

	body = signedFeed(t, priv, 9, now, 300)
	if _, err := f.SyncIfDue(context.Background(), true, false, 0); err == nil {
		t.Fatal("expected rollback rejection")
	}
	nodes, _ = f.CachedNodes()
	if len(nodes) != 1 {
		t.Fatal("rollback must not discard the accepted feed")
	}

	body = signedFeed(t, priv, 11, now.Add(-73*time.Hour), 300)
	if _, err := f.SyncIfDue(context.Background(), true, false, 0); err == nil {
		t.Fatal("expected expired feed rejection")
	}

	body = signedFeed(t, priv, 12, now, 300)
	f.cfg.PublicKeyBase64 = ""
	if _, err := f.SyncIfDue(context.Background(), true, false, 0); err == nil {
		t.Fatal("expected unsigned/unpinned feed rejection")
	}
}

func newTestFeedServer(t *testing.T, body *[]byte, status *int, hits *int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*hits++
		if *status != 0 && *status != http.StatusOK {
			w.WriteHeader(*status)
			return
		}
		_, _ = w.Write(*body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetcherEqualSequenceIsNotModified(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	body := signedFeed(t, priv, 10, time.Now().UTC(), 300)
	status, hits := 0, 0
	srv := newTestFeedServer(t, &body, &status, &hits)
	dir := t.TempDir()
	cfg := FeedSourceConfig{
		PublicKeyBase64: base64.StdEncoding.EncodeToString(pub),
		FeedURLs:        []string{srv.URL},
		StatePath:       filepath.Join(dir, "seq"),
	}
	f := NewFetcher(cfg)
	if updated, err := f.SyncIfDue(context.Background(), true, false, 0); err != nil || !updated {
		t.Fatalf("initial sync: updated=%v err=%v", updated, err)
	}
	_, first := f.CachedNodes()
	time.Sleep(5 * time.Millisecond)
	updated, err := f.SyncIfDue(context.Background(), true, false, 0)
	if err != nil {
		t.Fatalf("unchanged feed must not be an error, got %v", err)
	}
	if updated {
		t.Fatal("unchanged feed must report updated=false")
	}
	nodes, second := f.CachedNodes()
	if len(nodes) != 1 {
		t.Fatalf("expected cached node kept, got %d", len(nodes))
	}
	if !second.After(first) {
		t.Fatal("not-modified sync should refresh the last-sync time")
	}
}

func TestFetcherFailedSyncWaitsForRefreshInterval(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	var body []byte
	status, hits := http.StatusInternalServerError, 0
	srv := newTestFeedServer(t, &body, &status, &hits)
	f := NewFetcher(FeedSourceConfig{
		PublicKeyBase64: base64.StdEncoding.EncodeToString(pub),
		FeedURLs:        []string{srv.URL},
	})
	if _, err := f.SyncIfDue(context.Background(), false, false, 0); err == nil {
		t.Fatal("expected mirror error")
	}
	for i := 0; i < 3; i++ {
		if _, err := f.SyncIfDue(context.Background(), false, false, 0); err != nil {
			t.Fatalf("non-forced sync inside the refresh window should be skipped, got %v", err)
		}
	}
	if hits != 2 {
		t.Fatalf("expected 2 mirror requests (retry pass) after a failure, got %d", hits)
	}
	if _, err := f.SyncIfDue(context.Background(), true, false, 0); err == nil {
		t.Fatal("forced sync must still hit the mirror")
	}
	if hits != 4 {
		t.Fatalf("expected forced sync to retry, hits=%d", hits)
	}
}

func TestFetcherRestoresVerifiedCacheAfterRestart(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	body := signedFeed(t, priv, 10, time.Now().UTC(), 300)
	status, hits := 0, 0
	srv := newTestFeedServer(t, &body, &status, &hits)
	dir := t.TempDir()
	cfg := FeedSourceConfig{
		PublicKeyBase64: base64.StdEncoding.EncodeToString(pub),
		FeedURLs:        []string{srv.URL},
		StatePath:       filepath.Join(dir, "seq"),
		CachePath:       filepath.Join(dir, "feed.json"),
	}
	if _, err := NewFetcher(cfg).SyncIfDue(context.Background(), true, false, 0); err != nil {
		t.Fatal(err)
	}

	// Restart while every mirror is down: the cached signed feed is used.
	status = http.StatusServiceUnavailable
	f2 := NewFetcher(cfg)
	if nodes, _ := f2.CachedNodes(); len(nodes) != 1 {
		t.Fatalf("expected cached feed node after restart, got %d", len(nodes))
	}
	if _, err := f2.SyncIfDue(context.Background(), true, false, 0); err == nil {
		t.Fatal("expected mirror error")
	}
	if nodes, _ := f2.CachedNodes(); len(nodes) != 1 {
		t.Fatal("failed sync must keep the cached feed")
	}

	// Mirrors back with the same sequence: not modified, no rollback error.
	status = 0
	if updated, err := f2.SyncIfDue(context.Background(), true, false, 0); err != nil || updated {
		t.Fatalf("same-sequence after restart: updated=%v err=%v", updated, err)
	}
}

func TestFetcherRestartWithoutCacheAcceptsSameSequence(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	body := signedFeed(t, priv, 10, time.Now().UTC(), 300)
	status, hits := 0, 0
	srv := newTestFeedServer(t, &body, &status, &hits)
	cfg := FeedSourceConfig{
		PublicKeyBase64: base64.StdEncoding.EncodeToString(pub),
		FeedURLs:        []string{srv.URL},
		StatePath:       filepath.Join(t.TempDir(), "seq"),
	}
	if _, err := NewFetcher(cfg).SyncIfDue(context.Background(), true, false, 0); err != nil {
		t.Fatal(err)
	}
	f2 := NewFetcher(cfg)
	updated, err := f2.SyncIfDue(context.Background(), true, false, 0)
	if err != nil || !updated {
		t.Fatalf("restart must reload the same signed feed: updated=%v err=%v", updated, err)
	}
	if nodes, _ := f2.CachedNodes(); len(nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(nodes))
	}
}

func TestFetcherRejectsTamperedStaleOrRolledBackCache(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	key := base64.StdEncoding.EncodeToString(pub)
	now := time.Now().UTC()
	cases := map[string]struct {
		body     []byte
		stateSeq string
	}{
		"tampered": {body: []byte(strings.Replace(string(signedFeed(t, priv, 10, now, 300)), "hysteria2://a@b", "hysteria2://x@b", 1))},
		"stale":    {body: signedFeed(t, priv, 10, now.Add(-MaxCachedFeedAge-time.Hour), 300)},
		"future":   {body: signedFeed(t, priv, 10, now.Add(time.Hour), 300)},
		"rollback": {body: signedFeed(t, priv, 10, now, 300), stateSeq: "11"},
		"wrongkey": {body: func() []byte {
			_, other, _ := ed25519.GenerateKey(rand.Reader)
			return signedFeed(t, other, 10, now, 300)
		}()},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			cfg := FeedSourceConfig{PublicKeyBase64: key, CachePath: filepath.Join(dir, "feed.json")}
			if err := os.WriteFile(cfg.CachePath, tc.body, 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.stateSeq != "" {
				cfg.StatePath = filepath.Join(dir, "seq")
				if err := os.WriteFile(cfg.StatePath, []byte(tc.stateSeq), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if nodes, _ := NewFetcher(cfg).CachedNodes(); len(nodes) != 0 {
				t.Fatalf("%s cache must not be loaded, got %d nodes", name, len(nodes))
			}
		})
	}
}
