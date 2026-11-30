package cores

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyBundledSidecarEnforcesPinnedDNSTTDigest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "dnstt-client.exe")
	if err := os.WriteFile(p, []byte("dnstt"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := pinnedDNSTTClientSHA256
	t.Cleanup(func() { pinnedDNSTTClientSHA256 = old })

	pinnedDNSTTClientSHA256 = ""
	if err := verifyBundledSidecar("dnstt-client", p); err != nil {
		t.Fatalf("dev build without a digest must not refuse: %v", err)
	}
	sum := sha256.Sum256([]byte("dnstt"))
	pinnedDNSTTClientSHA256 = hex.EncodeToString(sum[:])
	if err := verifyBundledSidecar("dnstt-client", p); err != nil {
		t.Fatalf("matching digest refused: %v", err)
	}
	pinnedDNSTTClientSHA256 = hex.EncodeToString(make([]byte, 32))
	if err := verifyBundledSidecar("dnstt-client", p); err == nil {
		t.Fatal("mismatched digest must be refused")
	}
}
