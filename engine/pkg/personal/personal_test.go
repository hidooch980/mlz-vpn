package personal

import (
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testConfigURI = "vless://11111111-1111-1111-1111-111111111111@de.example.com:443?security=tls&sni=de.example.com#mine"

func TestAddConfigAndPublicViewHidesSecret(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "personal.json"))
	entry, err := store.Add(context.Background(), "سرور من", KindConfig, testConfigURI)
	if err != nil {
		t.Fatal(err)
	}
	if entry.LabelFA != "شخصی" || entry.NodeCount != 1 {
		t.Fatalf("public entry wrong: %+v", entry)
	}
	if strings.Contains(entry.Detail, "11111111") {
		t.Fatalf("credential leaked into public detail: %q", entry.Detail)
	}
	nodes := store.Nodes()
	if len(nodes) != 1 || !nodes[0].Personal {
		t.Fatalf("nodes not marked personal: %+v", nodes)
	}
	// Persisted owner-only. Windows has no POSIX mode bits (the file
	// reports 0666 regardless); owner-only there is ACL-based, so the
	// mode assertion only applies on POSIX systems.
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(filepath.Dir(store.path), "personal.json"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("store file mode = %o, want 600", info.Mode().Perm())
		}
	}
	// Reload keeps it.
	if got := NewStore(store.path).Count(); got != 1 {
		t.Fatalf("reload count = %d", got)
	}
}

func TestAddConfigRejectsInsecureAndInvalid(t *testing.T) {
	store := NewStore("")
	insecure := "trojan://pw@de.example.com:443?allowInsecure=1#x"
	if _, err := store.Add(context.Background(), "", KindConfig, insecure); err == nil {
		t.Fatal("insecure TLS config must be rejected fail-closed")
	} else if strings.Contains(err.Error(), "pw@") {
		t.Fatalf("secret leaked into error: %v", err)
	}
	if _, err := store.Add(context.Background(), "", KindConfig, "not a uri"); err == nil {
		t.Fatal("invalid config must be rejected")
	}
	if _, err := store.Add(context.Background(), "", KindConfig, testConfigURI+"\n"+testConfigURI); err == nil {
		t.Fatal("multi-line config must be rejected")
	}
	if store.Count() != 0 {
		t.Fatal("rejected entries must not be stored")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func subscriptionStore(t *testing.T, body string, status int) *Store {
	t.Helper()
	store := NewStore("")
	store.lookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}
	store.SetHTTPClient(&http.Client{Transport: roundTripFunc(
		func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: status,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
				Request:    r,
			}, nil
		})})
	return store
}

func TestSubscriptionHTTPSFetchAndParse(t *testing.T) {
	body := base64.StdEncoding.EncodeToString([]byte(
		testConfigURI + "\n" +
			"trojan://pw@nl.example.com:443?sni=nl.example.com#nl\n" +
			"trojan://pw@bad.example.com:443?allowInsecure=1#bad\n"))
	store := subscriptionStore(t, body, http.StatusOK)
	entry, err := store.Add(context.Background(), "اشتراک من", KindSubscription,
		"https://sub.example.com/path/SECRETTOKEN?token=SECRETTOKEN")
	if err != nil {
		t.Fatal(err)
	}
	if entry.NodeCount != 2 {
		t.Fatalf("insecure node must be dropped, count=%d", entry.NodeCount)
	}
	if strings.Contains(entry.Detail, "SECRETTOKEN") {
		t.Fatalf("subscription token leaked: %q", entry.Detail)
	}
	if entry.LastFetchUnix == 0 {
		t.Fatal("last fetch not recorded")
	}
}

func TestSubscriptionRejectsUnsafeURLs(t *testing.T) {
	store := subscriptionStore(t, testConfigURI, http.StatusOK)
	for _, raw := range []string{
		"http://sub.example.com/SECRETTOKEN",
		"https://127.0.0.1/sub",
		"https://192.168.1.1/sub",
		"https://localhost/sub",
		"https://router.local/sub",
		"ftp://sub.example.com/sub",
	} {
		if _, err := store.Add(context.Background(), "", KindSubscription, raw); err == nil {
			t.Fatalf("unsafe subscription accepted: %s", raw)
		} else if strings.Contains(err.Error(), "SECRETTOKEN") {
			t.Fatalf("token leaked into error: %v", err)
		}
	}
	if store.Count() != 0 {
		t.Fatal("unsafe subscriptions must not be stored")
	}
}

func TestSubscriptionDNSRebindingRejected(t *testing.T) {
	store := subscriptionStore(t, testConfigURI, http.StatusOK)
	store.lookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.0.0.5")}, nil
	}
	if _, err := store.Add(context.Background(), "", KindSubscription,
		"https://sub.example.com/x"); err == nil {
		t.Fatal("host resolving to private IP must be rejected")
	}
}

func TestSubscriptionEmptyOrErrorStatusRejected(t *testing.T) {
	store := subscriptionStore(t, "garbage", http.StatusOK)
	if _, err := store.Add(context.Background(), "", KindSubscription,
		"https://sub.example.com/x"); err == nil {
		t.Fatal("subscription with no valid nodes must be rejected")
	}
	store = subscriptionStore(t, testConfigURI, http.StatusForbidden)
	if _, err := store.Add(context.Background(), "", KindSubscription,
		"https://sub.example.com/x"); err == nil {
		t.Fatal("non-200 subscription must be rejected")
	}
}

func TestUpdateAndDelete(t *testing.T) {
	store := NewStore("")
	entry, err := store.Add(context.Background(), "الف", KindConfig, testConfigURI)
	if err != nil {
		t.Fatal(err)
	}
	// Rename only.
	renamed, err := store.Update(context.Background(), entry.ID, "ب", KindConfig, "")
	if err != nil || renamed.Name != "ب" || renamed.NodeCount != 1 {
		t.Fatalf("rename failed: %+v %v", renamed, err)
	}
	// Bad replacement keeps the old entry.
	if _, err := store.Update(context.Background(), entry.ID, "ب", KindConfig, "junk"); err == nil {
		t.Fatal("invalid replacement must fail")
	}
	if got := store.Public()[0]; got.NodeCount != 1 || got.Name != "ب" {
		t.Fatalf("old entry not preserved: %+v", got)
	}
	if err := store.Delete("missing"); err == nil {
		t.Fatal("deleting unknown id must error")
	}
	if err := store.Delete(entry.ID); err != nil {
		t.Fatal(err)
	}
	if store.Count() != 0 {
		t.Fatal("delete did not remove")
	}
}

func TestCorruptStoreFailClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "personal.json")
	if err := os.WriteFile(path, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStore(path)
	if _, err := store.Add(context.Background(), "", KindConfig, testConfigURI); err == nil {
		t.Fatal("corrupt store must refuse mutation instead of overwriting")
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "{corrupt" {
		t.Fatal("corrupt file was overwritten")
	}
}
