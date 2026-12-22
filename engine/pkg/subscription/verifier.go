// Package subscription manages the 5-minute signed feed lifecycle,
// Ed25519 authenticity verification, and battery-aware refresh intervals.
package subscription

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

const (
	DefaultRefreshInterval      = 5 * time.Minute
	BatterySaverRefreshInterval = 15 * time.Minute
	ExpectedFeedSchema          = "mlz.feed.v1"
	MaxFeedTTL                  = 24 * time.Hour
	FeedFutureSkew              = 10 * time.Minute
	FeedExpiryGrace             = 4 * time.Hour
	// FeedStaleAfter marks a signed feed as stale for UI/reporting (wave
	// 2.1.0). A stale feed is still used, honestly labelled, instead of
	// silently dropping to the tiny embedded seeds.
	FeedStaleAfter = time.Hour
	// FeedUrgentAfter (feed-smart): past this age the client retries the
	// mirrors on a short backoff instead of the normal refresh interval,
	// and merges the embedded bootstrap seeds into the candidate pool.
	FeedUrgentAfter = 45 * time.Minute
	// MaxFeedAge is the hard limit: a signed feed older than this is
	// refused even as a degraded fallback (same bound as the disk cache).
	MaxFeedAge = 72 * time.Hour
)

var (
	ErrInvalidSchema    = errors.New("unexpected feed schema")
	ErrInvalidSignature = errors.New("feed Ed25519 signature verification failed")
	ErrInvalidPublicKey = errors.New("invalid Ed25519 public key")
	ErrFeedExpired      = errors.New("signed feed is older than its TTL")
	ErrFeedFromFuture   = errors.New("signed feed generation time is in the future")
	ErrInvalidTTL       = errors.New("signed feed has an invalid TTL")
	ErrFeedRollback     = errors.New("signed feed sequence rolled back")
)

// ValidateFeedFreshness rejects implausible clocks and truly expired signed
// payloads. Wave 2.1.0: a feed past its TTL+grace is accepted as degraded
// (stale, labelled in the UI, every node still Real-Delay tested) up to
// MaxFeedAge. Before this, a feed older than ~4h was refused outright and
// the app silently fell back to five old embedded seeds with no error shown
// — exactly what happened on Iranian carriers on 2026-12-21.
func ValidateFeedFreshness(payload *model.FeedPayload, now time.Time) error {
	if payload == nil {
		return errors.New("nil feed payload")
	}
	if payload.GeneratedAt.IsZero() {
		return ErrFeedFromFuture
	}
	if payload.TTLSeconds <= 0 || time.Duration(payload.TTLSeconds)*time.Second > MaxFeedTTL {
		return ErrInvalidTTL
	}
	if payload.GeneratedAt.After(now.Add(FeedFutureSkew)) {
		return ErrFeedFromFuture
	}
	if now.Sub(payload.GeneratedAt) > MaxFeedAge {
		return ErrFeedExpired
	}
	return nil
}

// IsFeedStale reports whether a signed feed is older than FeedStaleAfter.
func IsFeedStale(payload *model.FeedPayload, now time.Time) bool {
	return payload == nil || payload.GeneratedAt.IsZero() ||
		now.Sub(payload.GeneratedAt) > FeedStaleAfter
}

type canonicalFeed struct {
	Schema      string           `json:"schema"`
	Sequence    int64            `json:"sequence"`
	GeneratedAt time.Time        `json:"generated_at"`
	TTLSeconds  int              `json:"ttl_seconds"`
	Mirrors     []string         `json:"mirrors,omitempty"`
	Nodes       []model.FeedNode `json:"nodes"`
}

// VerifyFeedSignature validates that payload was signed by the trusted Ed25519 private key.
func VerifyFeedSignature(pubKeyBase64 string, payload *model.FeedPayload) error {
	return VerifyFeedSignatureAny([]string{pubKeyBase64}, payload)
}

// VerifyFeedSignatureAny is the key-rotation form (wave 1.1.0): during the
// transition window the client trusts the current feed key and the next one,
// so a feed signed by either is accepted and the signer can switch without a
// flag day. Empty entries are ignored (the next-key slot ships empty until
// the owner fills it). It fails closed: with no usable key at all it returns
// ErrInvalidPublicKey, and a signature matching none of the keys returns
// ErrInvalidSignature.
func VerifyFeedSignatureAny(pubKeysBase64 []string, payload *model.FeedPayload) error {
	if payload == nil {
		return errors.New("nil feed payload")
	}
	if payload.Schema != ExpectedFeedSchema {
		return fmt.Errorf("%w: %s", ErrInvalidSchema, payload.Schema)
	}

	keys := make([]ed25519.PublicKey, 0, len(pubKeysBase64))
	seen := map[string]struct{}{}
	for _, raw := range pubKeysBase64 {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if _, dup := seen[raw]; dup {
			continue
		}
		seen[raw] = struct{}{}
		pubBytes, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(pubBytes) != ed25519.PublicKeySize {
			continue
		}
		keys = append(keys, ed25519.PublicKey(pubBytes))
	}
	if len(keys) == 0 {
		return ErrInvalidPublicKey
	}

	sigBytes, err := base64.StdEncoding.DecodeString(payload.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return ErrInvalidSignature
	}

	canonical := canonicalFeed{
		Schema:      payload.Schema,
		Sequence:    payload.Sequence,
		GeneratedAt: payload.GeneratedAt.UTC(),
		TTLSeconds:  payload.TTLSeconds,
		Mirrors:     payload.Mirrors,
		Nodes:       payload.Nodes,
	}
	msg, err := json.Marshal(canonical)
	if err != nil {
		return fmt.Errorf("marshal canonical feed: %w", err)
	}

	for _, key := range keys {
		if ed25519.Verify(key, msg, sigBytes) {
			return nil
		}
	}
	return ErrInvalidSignature
}

// RefreshInterval returns 5 minutes normally, or 15 minutes when mobile battery saver is active.
func RefreshInterval(batterySaver bool) time.Duration {
	if batterySaver {
		return BatterySaverRefreshInterval
	}
	return DefaultRefreshInterval
}

// ShouldRefresh reports whether the cached feed has exceeded its refresh window.
func ShouldRefresh(lastFetched time.Time, now time.Time, batterySaver bool) bool {
	if lastFetched.IsZero() {
		return true
	}
	return now.Sub(lastFetched) >= RefreshInterval(batterySaver)
}
