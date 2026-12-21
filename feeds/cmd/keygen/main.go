// Command keygen creates one Ed25519 key pair for either feed or release
// signing. Store private keys only in CI secrets, never in the repository.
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
	purpose := flag.String("purpose", "feed", "key purpose: feed or release")
	flag.Parse()

	prefix := "MLZ_" + strings.ToUpper(strings.TrimSpace(*purpose))
	if prefix != "MLZ_FEED" && prefix != "MLZ_RELEASE" {
		fmt.Fprintln(os.Stderr, "-purpose must be feed or release")
		os.Exit(2)
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fmt.Fprintln(os.Stderr, "key generation failed:", err)
		os.Exit(1)
	}
	fmt.Printf("%s_PRIVKEY=%s\n", prefix, base64.StdEncoding.EncodeToString(priv))
	fmt.Printf("%s_PUBKEY=%s\n", prefix, base64.StdEncoding.EncodeToString(pub))
}
