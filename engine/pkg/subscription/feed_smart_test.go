package subscription

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestFeedBackoffCaps(t *testing.T) {
	if feedBackoff(1) != 30*time.Second || feedBackoff(2) != time.Minute ||
		feedBackoff(3) != 2*time.Minute || feedBackoff(50) != 2*time.Minute {
		t.Fatal("backoff must be 30s/1m/2m capped")
	}
}

// A stale feed merges bootstrap seeds into the pool and reports urgent
// retry state instead of silently stranding the user (2026-12-22).
func TestStaleFeedMergesSeedsAndReportsUrgent(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	body := signedFeed(t, priv, 10, time.Now().Add(-2*time.Hour), 300)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	f := NewFetcher(FeedSourceConfig{
		PublicKeyBase64: base64.StdEncoding.EncodeToString(pub),
		FeedURLs:        []string{srv.URL},
		EmbeddedSeeds: []model.FeedNode{
			{ID: "seed-1", Engine: model.CoreSingBox, Protocol: "vless", Region: "DE",
				ConfigURI: "vless://11111111-1111-1111-1111-111111111111@seed.example:443?security=reality&pbk=x&sid=ab&sni=example.com"},
		},
	})
	if _, err := f.SyncIfDue(context.Background(), true, false, 0); err != nil {
		t.Fatal(err)
	}
	nodes, _ := f.CachedNodes()
	if len(nodes) != 2 {
		t.Fatalf("stale feed pool must include the seed, got %d nodes", len(nodes))
	}
	st := f.FeedStatus(time.Now())
	if !st.Stale || !st.Urgent || st.AgeSeconds < 3600 {
		t.Fatalf("status must label stale+urgent with age: %+v", st)
	}
}

// Failed syncs count up, schedule a retry, and an urgent fetcher does
// not hammer mirrors before that retry time.
func TestFailedSyncBackoffGate(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	old := feedRetryBackoff
	feedRetryBackoff = time.Millisecond
	defer func() { feedRetryBackoff = old }()

	f := NewFetcher(FeedSourceConfig{
		PublicKeyBase64: base64.StdEncoding.EncodeToString(pub),
		FeedURLs:        []string{srv.URL},
	})
	if _, err := f.SyncIfDue(context.Background(), false, false, 0); err == nil {
		t.Fatal("expected failure")
	}
	st := f.FeedStatus(time.Now())
	if st.ConsecutiveFailures != 1 || st.NextRetryInSeconds <= 0 || !st.Urgent {
		t.Fatalf("failure state wrong: %+v", st)
	}
	before := hits
	if _, err := f.SyncIfDue(context.Background(), false, false, 0); err != nil {
		t.Fatal(err)
	}
	if hits != before {
		t.Fatal("urgent retry must wait for backoff, not hammer mirrors")
	}
}
