package orchestrator

import "testing"

// Wave 3.0.1 regression: fail-closed teardown calls Disconnect right
// after a failed attempt. It must not erase the precise Persian
// reason before UI/diagnostics read it (the generic «بدون نتیجه» bug).
func TestLastAttemptSurvivesFailClosedDisconnect(t *testing.T) {
	o := New(Config{CacheDir: t.TempDir(), DisableHealthCheck: true, DisableFallback: true}, &stubRunner{})
	const reason = "هیچ‌کدام از 16 مسیر برتر اتصال سالم برقرار نکردند؛ آخرین خطا: سرور پاسخ نداد."
	o.failWith(reason)
	if err := o.Disconnect(); err != nil {
		t.Fatal(err)
	}
	snap := o.Snapshot()
	if snap.LastAttemptFA != reason {
		t.Fatalf("last attempt erased by disconnect: %q", snap.LastAttemptFA)
	}
	if rt := o.runtimeDiagnosticsContext(); rt.LastErrorFA != reason {
		t.Fatalf("diagnostics lost last error: %q", rt.LastErrorFA)
	}
}
