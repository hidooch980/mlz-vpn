// Command keygen creates one Ed25519 key pair for feed signing. Store the
// private key only in CI secrets, never in the repository.
//
// There is deliberately no release purpose anymore: version.json is signed
// keylessly (Sigstore) by the GitHub Actions release workflow, so no
// long-lived release key exists to generate. See docs/BUILD_AND_RELEASE.md.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	purpose := flag.String("purpose", "feed", "key purpose: feed (release manifests are signed keylessly, no key needed)")
	flag.Parse()

	if strings.TrimSpace(*purpose) != "feed" {
		fmt.Fprintln(os.Stderr, "-purpose must be feed; release signing is keyless (Sigstore) and needs no key")
		os.Exit(2)
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fmt.Fprintln(os.Stderr, "key generation failed:", err)
		os.Exit(1)
	}
	fmt.Printf("MLZ_FEED_PRIVKEY=%s\n", base64.StdEncoding.EncodeToString(priv))
	fmt.Printf("MLZ_FEED_PUBKEY=%s\n", base64.StdEncoding.EncodeToString(pub))
}
