package mobile

import (
	"crypto/ed25519"
	"encoding/base64"
	"testing"
)

func TestSigningIdentitiesAreSeparate(t *testing.T) {
	if feedPublicKey == releasePublicKey {
		t.Fatal("feed and release public keys must not share an identity")
	}
	feed, err := base64.StdEncoding.DecodeString(feedPublicKey)
	if err != nil || len(feed) != ed25519.PublicKeySize {
		t.Fatal("feed public key must be a valid Ed25519 public key")
	}
	if releasePublicKey == "REPLACE_WITH_MLZ_RELEASE_PUBKEY" {
		t.Skip("release key is injected during the one-time key rotation")
	}
	release, err := base64.StdEncoding.DecodeString(releasePublicKey)
	if err != nil || len(release) != ed25519.PublicKeySize {
		t.Fatal("release public key must be a valid Ed25519 public key")
	}
}
