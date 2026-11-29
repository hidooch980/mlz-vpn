package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestManifestURLsPointAtPublishedReleaseAsset(t *testing.T) {
	if len(manifestURLs) == 0 {
		t.Fatal("at least one manifest URL is required")
	}
	for _, raw := range manifestURLs {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" {
			t.Fatalf("manifest URL must be https: %q", raw)
		}
		if u.Host != "github.com" || !strings.Contains(u.Path, "/releases/") || !strings.HasSuffix(u.Path, "/version.json") {
			t.Fatalf("manifest URL must be a GitHub release asset (version.json is not committed to main): %q", raw)
		}
	}
}
