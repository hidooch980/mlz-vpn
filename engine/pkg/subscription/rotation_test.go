package subscription

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func payloadOf(t *testing.T, body []byte) *model.FeedPayload {
	t.Helper()
	var p model.FeedPayload
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatal(err)
	}
	return &p
}

// Wave 1.1.0 key rotation: during the transition window a feed signed by
// either the current or the next key verifies; anything else fails closed.
func TestVerifyFeedSignatureAnyRotationWindow(t *testing.T) {
	curPub, curPriv, _ := ed25519.GenerateKey(rand.Reader)
	nextPub, nextPriv, _ := ed25519.GenerateKey(rand.Reader)
	_, strangerPriv, _ := ed25519.GenerateKey(rand.Reader)
	cur := base64.StdEncoding.EncodeToString(curPub)
	next := base64.StdEncoding.EncodeToString(nextPub)
	now := time.Now().UTC()

	byCurrent := payloadOf(t, signedFeed(t, curPriv, 10, now, 300))
	byNext := payloadOf(t, signedFeed(t, nextPriv, 10, now, 300))
	byStranger := payloadOf(t, signedFeed(t, strangerPriv, 10, now, 300))

	if err := VerifyFeedSignatureAny([]string{cur, next}, byCurrent); err != nil {
		t.Fatalf("current-key feed must verify during rotation: %v", err)
	}
	if err := VerifyFeedSignatureAny([]string{cur, next}, byNext); err != nil {
		t.Fatalf("next-key feed must verify during rotation: %v", err)
	}
	if err := VerifyFeedSignatureAny([]string{cur, next}, byStranger); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("unknown signer must be rejected, got %v", err)
	}
	// The empty next-key slot (as shipped) is ignored, not an error.
	if err := VerifyFeedSignatureAny([]string{cur, ""}, byCurrent); err != nil {
		t.Fatalf("empty next slot must be ignored: %v", err)
	}
	if err := VerifyFeedSignatureAny([]string{cur, ""}, byNext); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("next-key feed must not verify before the slot is filled, got %v", err)
	}
	// No usable key at all fails closed.
	if err := VerifyFeedSignatureAny([]string{"", "not-base64!!"}, byCurrent); !errors.Is(err, ErrInvalidPublicKey) {
		t.Fatalf("no usable key must fail closed, got %v", err)
	}
	// After rotation completes the old key is retired: only the new key is
	// configured and old-signed feeds stop verifying.
	if err := VerifyFeedSignatureAny([]string{next, ""}, byCurrent); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("retired key must stop verifying, got %v", err)
	}
}

// Mirror failover: a mirror serving a tampered feed is skipped (signature
// checked on every mirror) and the next mirror's validly signed feed — here
// signed by the rotation next key — is accepted.
func TestFetcherMirrorFailoverVerifiesEveryMirror(t *testing.T) {
	curPub, _, _ := ed25519.GenerateKey(rand.Reader)
	nextPub, nextPriv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Now().UTC()
	good := signedFeed(t, nextPriv, 20, now, 300)
	tampered := append([]byte{}, good...)
	tampered[len(tampered)/2] ^= 0x01

	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(tampered)
	}))
	defer badSrv.Close()
	downSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer downSrv.Close()
	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(good)
	}))
	defer goodSrv.Close()

	f := NewFetcher(FeedSourceConfig{
		PublicKeyBase64:     base64.StdEncoding.EncodeToString(curPub),
		NextPublicKeyBase64: base64.StdEncoding.EncodeToString(nextPub),
		FeedURLs:            []string{downSrv.URL, badSrv.URL, goodSrv.URL},
	})
	updated, err := f.SyncIfDue(context.Background(), true, false, 0)
	if err != nil || !updated {
		t.Fatalf("failover to the valid mirror must succeed: updated=%v err=%v", updated, err)
	}
	if nodes, _ := f.CachedNodes(); len(nodes) != 1 {
		t.Fatalf("expected the verified mirror's node, got %d", len(nodes))
	}

	// With only the tampered mirror left, sync fails and the cache survives.
	f.cfg.FeedURLs = []string{badSrv.URL}
	if _, err := f.SyncIfDue(context.Background(), true, false, 0); err == nil {
		t.Fatal("tampered-only mirror must be rejected")
	}
	if nodes, _ := f.CachedNodes(); len(nodes) != 1 {
		t.Fatal("rejected mirror must not discard the verified cache")
	}
}
