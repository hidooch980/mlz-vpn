package updater

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Wave 1.1.0 independent update mirror, now keyless: every mirror must serve
// both version.json and its Sigstore bundle, and the bundle is verified
// against that same mirror's manifest bytes. A down mirror, a mirror without
// a bundle, and a mirror serving a tampered manifest are all skipped; the
// first fully verified mirror wins. If no mirror verifies, the check fails
// closed.
func TestCheckForUpdateMirrorFailoverVerifiesEveryMirror(t *testing.T) {
	good := &VersionManifest{Version: "1.1.0", BuildNumber: 120, ChangelogFA: []string{"موج اعتماد"}}
	goodBytes, err := json.Marshal(good)
	if err != nil {
		t.Fatal(err)
	}
	tampered := *good
	tampered.BuildNumber = 999 // bundle below still covers the untampered bytes
	tamperedBytes, err := json.Marshal(&tampered)
	if err != nil {
		t.Fatal(err)
	}

	serve := func(manifest, bundle []byte) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/version.json":
				_, _ = w.Write(manifest)
			case "/version.json.sigstore.json":
				if bundle == nil {
					http.NotFound(w, r)
					return
				}
				_, _ = w.Write(bundle)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(down.Close)

	urls := []string{
		down.URL + "/version.json",
		serve(goodBytes, nil).URL + "/version.json",                          // bundle missing
		serve(tamperedBytes, fixtureBundle(goodBytes)).URL + "/version.json", // tampered manifest
		serve(goodBytes, fixtureBundle(goodBytes)).URL + "/version.json",     // verified
	}
	res, err := CheckForUpdateVersionWithVerifier(context.Background(), 112, "1.0.12", urls, 0, fixtureVerifier)
	if err != nil {
		t.Fatalf("failover to the verified mirror must succeed: %v", err)
	}
	if !res.UpdateAvailable || res.Manifest.BuildNumber != 120 {
		t.Fatalf("expected the verified 1.1.0 manifest, got %+v", res.Manifest)
	}

	// No verified mirror anywhere: fail closed.
	if _, err := CheckForUpdateVersionWithVerifier(context.Background(), 112, "1.0.12",
		[]string{serve(tamperedBytes, fixtureBundle(goodBytes)).URL + "/version.json"}, 0, fixtureVerifier); err == nil {
		t.Fatal("tampered manifest mirror must be rejected")
	}
	if _, err := CheckForUpdateVersionWithVerifier(context.Background(), 112, "1.0.12",
		[]string{serve(goodBytes, nil).URL + "/version.json"}, 0, fixtureVerifier); err == nil {
		t.Fatal("mirror without a signature bundle must be rejected")
	}
	if _, err := CheckForUpdateVersionWithVerifier(context.Background(), 112, "1.0.12",
		nil, 0, fixtureVerifier); err == nil {
		t.Fatal("no mirrors configured must fail closed")
	}
}
