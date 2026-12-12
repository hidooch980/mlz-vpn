package cores

import (
	"context"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// Unverified adapters must not be selectable merely because their names are
// present in the model enum. This is a fail-closed product-surface gate.
func TestBrookAndGostAreNotSelectableWithoutVerifiedRuntime(t *testing.T) {
	manager := NewManager(t.TempDir(), "", false)
	for _, kind := range []model.CoreKind{model.CoreBrook, model.CoreGost} {
		if _, ok := manager.Descriptor(kind); ok {
			t.Fatalf("%s unexpectedly appears in the selectable sidecar catalog", kind)
		}
		if _, err := manager.ResolveBinaryPath(kind); err == nil {
			t.Fatalf("%s unexpectedly resolves a runtime without a verified adapter", kind)
		}
		if _, err := manager.StartProcessSidecar(context.Background(), kind, model.Node{}); err == nil {
			t.Fatalf("%s unexpectedly starts without a verified adapter", kind)
		}
	}
}

func TestDirectSidecarDownloadsFailClosed(t *testing.T) {
	manager := NewManager(t.TempDir(), "", false)
	if path, err := manager.EnsureBinaryDownloaded(context.Background(), model.CoreNaiveProxy,
		"https://github.com/example/naive.exe", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err == nil {
		t.Fatalf("direct download unexpectedly returned path %q", path)
	}
}
