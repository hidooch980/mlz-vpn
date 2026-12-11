package cores

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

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

	for kind := range AllInCatalog() {
		args, err := BuildSidecarCommand(kind, "127.0.0.1:20801", "u", "p", target)
		if err != nil {
			t.Fatalf("BuildSidecarCommand failed for %s: %v", kind, err)
		}
		if len(args) == 0 {
			t.Fatalf("expected non-empty args for %s", kind)
		}
	}
}


func TestWaitForSidecarListenerRequiresReadyEndpoint(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	done := make(chan struct{})
	if err := waitForSidecarListener(context.Background(), ln.Addr().String(), time.Second, done, func() error { return nil }); err != nil {
		t.Fatalf("listener should be ready: %v", err)
	}
}

func TestWaitForSidecarListenerFailsOnTimeout(t *testing.T) {
	done := make(chan struct{})
	err := waitForSidecarListener(context.Background(), "127.0.0.1:1", 20*time.Millisecond, done, func() error { return nil })
	if err == nil {
		t.Fatal("expected readiness timeout")
	}
}

func TestWaitForSidecarListenerFailsWhenProcessExits(t *testing.T) {
	done := make(chan struct{})
	close(done)
	err := waitForSidecarListener(context.Background(), "127.0.0.1:1", time.Second, done, func() error { return errors.New("exit status 1") })
	if err == nil {
		t.Fatal("expected early process-exit error")
	}
}
