package cores

import (
	"errors"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestBuildSidecarCommandAllCatalog(t *testing.T) {
	target := model.Node{
		Address: "example.com",
		Port:    443,
		Params: map[string]string{
			"password": "secret",
			"domain":   "t.example.com",
			"pubkey":   "abc123",
		},
	}

	// Wave 1.2.0 adapter-ready transports must fail closed with a labelled
	// error for a generic target instead of inventing a command; every
	// other catalog entry must render real arguments.
	adapterReady := map[model.CoreKind]bool{
		model.CoreAmneziaWG: true, model.CoreUsque: true, model.CoreMASQUE: true,
		model.CoreWebTunnel: true, model.CoreSnowflake: true, model.CoreConjure: true,
	}
	for kind := range AllInCatalog() {
		args, err := BuildSidecarCommand(kind, "127.0.0.1:20801", "u", "p", target)
		if adapterReady[kind] {
			if !errors.Is(err, ErrAdapterReady) && kind != model.CoreAmneziaWG {
				t.Fatalf("%s must fail closed adapter-ready, got args=%v err=%v", kind, args, err)
			}
			if err == nil {
				t.Fatalf("%s must not invent a command without its binary/server", kind)
			}
			continue
		}
		if err != nil {
			t.Fatalf("BuildSidecarCommand failed for %s: %v", kind, err)
		}
		if len(args) == 0 {
			t.Fatalf("expected non-empty args for %s", kind)
		}
	}
}
