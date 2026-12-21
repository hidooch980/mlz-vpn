// Command refresh-trusted-root fetches the current Sigstore public-good
// trusted_root.json through sigstore-go's own TUF client (which verifies the
// TUF metadata chain) and writes it to the path given as the first argument,
// defaulting to pkg/updater/trusted_root.json relative to the engine module.
//
// It is a maintainer tool run at release time (see
// scripts/refresh-sigstore-trusted-root.sh and docs/BUILD_AND_RELEASE.md);
// it is not shipped in the app and needs no secret or owner key. The client
// embeds the snapshot so update verification works fully offline and never
// has to trust a root fetched at update time.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
)

func main() {
	out := filepath.Join("pkg", "updater", "trusted_root.json")
	if len(os.Args) > 1 {
		out = os.Args[1]
	}

	// Disable the local cache so the snapshot is always the freshest TUF
	// target, never a stale cached copy.
	opts := tuf.DefaultOptions().WithDisableLocalCache()
	client, err := tuf.New(opts)
	if err != nil {
		fatal("create Sigstore TUF client", err)
	}
	raw, err := client.GetTarget("trusted_root.json")
	if err != nil {
		fatal("fetch trusted_root.json via TUF", err)
	}
	// Refuse to embed anything the verifier itself cannot parse.
	if _, err := root.NewTrustedRootFromJSON(raw); err != nil {
		fatal("parse fetched trusted_root.json", err)
	}

	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		fatal("format trusted_root.json", err)
	}
	pretty.WriteByte('\n')
	if err := os.WriteFile(out, pretty.Bytes(), 0o644); err != nil {
		fatal("write "+out, err)
	}
	fmt.Printf("wrote %s (%d bytes) from Sigstore TUF trusted_root.json\n", out, pretty.Len())
}

func fatal(what string, err error) {
	fmt.Fprintf(os.Stderr, "refresh-trusted-root: %s: %v\n", what, err)
	os.Exit(1)
}
