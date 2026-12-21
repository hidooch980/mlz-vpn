package orchestrator

// Wave 1.3.0: split tunnel persistence, personal servers in snapshot,
// usage session accounting.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/personal"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/routing"
)

type userNoopRunner struct{}

func (userNoopRunner) StartSingBox(ctx context.Context, cfg []byte) error { return nil }
func (userNoopRunner) StopSingBox() error                                 { return nil }
func (userNoopRunner) StartXray(ctx context.Context, cfg []byte) error    { return nil }
func (userNoopRunner) StopXray() error                                    { return nil }

func newUserOrch(t *testing.T) *Orchestrator {
	t.Helper()
	return New(Config{
		CacheDir: t.TempDir(), DisableFallback: true,
		DisableHealthCheck: true, CurrentVersion: "1.3.0", CurrentBuild: 140,
	}, userNoopRunner{})
}

func TestSplitTunnelPersistAndReject(t *testing.T) {
	o := newUserOrch(t)
	if o.SplitTunnel().Mode != routing.SplitOff {
		t.Fatal("default split must be off")
	}
	applied, err := o.SetSplitTunnel(routing.SplitTunnelConfig{
		Mode: routing.SplitBypass, Apps: []string{"chrome.exe"},
	})
	if err != nil || !applied.Active() {
		t.Fatalf("set split: %+v %v", applied, err)
	}
	// A fresh orchestrator on the same cache dir reads it back.
	o2 := New(Config{CacheDir: o.cfg.CacheDir, DisableFallback: true}, userNoopRunner{})
	if got := o2.SplitTunnel(); got.Mode != routing.SplitBypass || len(got.Apps) != 1 {
		t.Fatalf("split not persisted: %+v", got)
	}
	if _, err := o.SetSplitTunnel(routing.SplitTunnelConfig{
		Mode: routing.SplitBypass, Apps: []string{"../evil.exe"},
	}); err == nil {
		t.Fatal("invalid app must be rejected fail-closed")
	}
	if o.SplitTunnel().Mode != routing.SplitBypass {
		t.Fatal("rejected change must keep previous setting")
	}
}

func TestPersonalServerSnapshotAndNodes(t *testing.T) {
	o := newUserOrch(t)
	uri := "vless://11111111-1111-1111-1111-111111111111@de.example.com:443?security=tls&sni=de.example.com#mine"
	entry, err := o.AddPersonalServer(context.Background(), "من", personal.KindConfig, uri)
	if err != nil {
		t.Fatal(err)
	}
	snap := o.Snapshot()
	if snap.PersonalCount != 1 || len(snap.PersonalServers) != 1 {
		t.Fatalf("snapshot personal wrong: %+v", snap.PersonalServers)
	}
	if strings.Contains(snap.PersonalServers[0].Detail, "11111111") {
		t.Fatal("credential leaked into snapshot")
	}
	nodes := o.personalNodesForConnect(context.Background())
	if len(nodes) != 1 || !nodes[0].Personal {
		t.Fatalf("personal nodes for connect wrong: %+v", nodes)
	}
	if err := o.DeletePersonalServer(entry.ID); err != nil {
		t.Fatal(err)
	}
	if o.Snapshot().PersonalCount != 0 {
		t.Fatal("delete not reflected")
	}
}

func TestUsageSessionAccounting(t *testing.T) {
	o := newUserOrch(t)
	node := &model.Node{Name: "de-1", Personal: true}
	o.startUsageSession(node)
	o.recordUsageBytes(1000, 5000)
	o.recordUsageBytes(500, 2500)
	// Let the session last at least a second boundary for the record
	// filter (zero-length zero-byte sessions are dropped; bytes exist
	// here, so this is only belt and braces).
	o.user.mu.Lock()
	o.user.sessionStart = time.Now().Add(-2 * time.Second)
	o.user.mu.Unlock()
	o.finishUsageSession()
	sum := o.UsageSummary(7)
	if sum.TotalSessions != 1 || sum.TotalUpload != 1500 || sum.TotalDownload != 7500 {
		t.Fatalf("usage totals wrong: %+v", sum)
	}
	if len(sum.RecentSessions) != 1 || !sum.RecentSessions[0].Personal {
		t.Fatalf("session history wrong: %+v", sum.RecentSessions)
	}
	// Finishing twice records once.
	o.finishUsageSession()
	if o.UsageSummary(7).TotalSessions != 1 {
		t.Fatal("double finish duplicated session")
	}
}
