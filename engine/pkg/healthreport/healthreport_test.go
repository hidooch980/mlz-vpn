package healthreport

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestNoOptInNoRecordNoSend(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	rep := New(t.TempDir(), srv.URL)
	if rep.OptIn() {
		t.Fatal("opt-in must default off")
	}
	rep.Record("vless-reality", "mci", true)
	if len(rep.Pending()) != 0 {
		t.Fatal("recorded without consent")
	}
	sent, err := rep.Flush(context.Background())
	if sent || err != nil || hits.Load() != 0 {
		t.Fatalf("sent without consent: sent=%v err=%v hits=%d", sent, err, hits.Load())
	}
}

func TestOptInAggregatesAndFlushesAnonymous(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = make([]byte, r.ContentLength)
		_, _ = r.Body.Read(body)
	}))
	defer srv.Close()
	rep := New(t.TempDir(), srv.URL)
	if err := rep.SetOptIn(true); err != nil {
		t.Fatal(err)
	}
	rep.Record("vless-reality", "mci", true)
	rep.Record("vless-reality", "mci", true)
	rep.Record("hysteria2", "mci", false)
	if got := rep.Pending(); len(got) != 2 || got[0].Count != 2 {
		t.Fatalf("aggregation wrong: %+v", got)
	}
	sent, err := rep.Flush(context.Background())
	if !sent || err != nil {
		t.Fatalf("flush: sent=%v err=%v", sent, err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(rep.Pending()) != 0 {
		t.Fatal("queue not cleared after 2xx")
	}
}

func TestNoEndpointNeverSendsAndOptOutWipes(t *testing.T) {
	rep := New(t.TempDir(), "") // adapter-ready: no receiver yet
	_ = rep.SetOptIn(true)
	rep.Record("trojan", "irancell", true)
	sent, err := rep.Flush(context.Background())
	if sent || err != nil {
		t.Fatalf("sent with no endpoint: %v %v", sent, err)
	}
	if len(rep.Pending()) != 1 {
		t.Fatal("queue must stay local without endpoint")
	}
	_ = rep.SetOptIn(false)
	if len(rep.Pending()) != 0 {
		t.Fatal("opt-out must wipe queue")
	}
}
