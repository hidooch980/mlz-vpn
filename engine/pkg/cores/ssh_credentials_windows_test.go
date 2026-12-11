//go:build windows

package cores

import (
	"context"
	"fmt"
	"os"
	"testing"
)

func TestWindowsCredentialManagerSSHProviderRoundTripAndDelete(t *testing.T) {
	nodeID := fmt.Sprintf("ci-ssh-credential-%d", os.Getpid())
	if err := StoreWindowsSSHCredentials(nodeID, "ci-only-secret-value", nil); err != nil {
		t.Fatalf("store Windows Credential Manager record: %v", err)
	}
	defer func() { _ = DeleteWindowsSSHCredentials(nodeID) }()

	got, err := (windowsSSHCredentialProvider{}).ResolveSSHCredentials(context.Background(), nodeID)
	if err != nil {
		t.Fatalf("resolve Windows Credential Manager record: %v", err)
	}
	if got.Password != "ci-only-secret-value" || len(got.PrivateKey) != 0 {
		t.Fatal("Windows Credential Manager returned unexpected credential type or value")
	}
	if err := DeleteWindowsSSHCredentials(nodeID); err != nil {
		t.Fatalf("delete Windows Credential Manager record: %v", err)
	}
	if err := DeleteWindowsSSHCredentials(nodeID); err != nil {
		t.Fatalf("second delete should be idempotent: %v", err)
	}
	if _, err := (windowsSSHCredentialProvider{}).ResolveSSHCredentials(context.Background(), nodeID); err == nil {
		t.Fatal("credential unexpectedly remained after deletion")
	}
}

func TestWindowsCredentialTargetDoesNotExposeNodeID(t *testing.T) {
	target, err := credentialTarget("private-node-identifier")
	if err != nil {
		t.Fatal(err)
	}
	if target == "" || target == "private-node-identifier" {
		t.Fatal("credential target must be non-empty and must not expose the node ID")
	}
}
