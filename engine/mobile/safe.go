package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/orchestrator"
)

// errNotInitializedJSON is returned by calls that need the VPN service's
// engine before Init ran. The text is shown to the user as-is.
const errNotInitializedJSON = `{"error":"هسته هنوز راه‌اندازی نشده است؛ ابتدا اتصال را برقرار کنید.","code":"not_initialized"}`

// recoverJSON turns a panic inside an exported gomobile call into an error
// JSON reply. An unrecovered Go panic aborts the whole Android process, which
// the user sees as the app crashing and the VPN dropping.
func recoverJSON(name string, out *string) {
	if rec := recover(); rec != nil {
		log.Printf("mobile: panic in %s: %v\n%s", name, rec, debug.Stack())
		*out = errorJSON("internal_error", fmt.Sprintf("خطای داخلی هسته در %s رخ داد؛ دوباره تلاش کنید.", name))
	}
}

func errorJSON(code, messageFA string) string {
	b, _ := json.Marshal(map[string]string{"error": messageFA, "code": code})
	return string(b)
}

// connectResultJSON is the snapshot plus an explicit outcome so Kotlin does
// not have to guess: "error" holds the Persian reason of a failure, and
// "aborted" marks an attempt the user cancelled by disconnecting.
func connectResultJSON(snap orchestrator.StatusSnapshot, err error) string {
	raw, _ := json.Marshal(snap)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if m == nil {
		m = map[string]any{"state": string(snap.State)}
	}
	switch {
	case err == nil:
	case errors.Is(err, orchestrator.ErrConnectTimeout):
		// Wave 2.5.0: a budget timeout is a visible failure with its
		// Persian reason, never a silent abort.
		msg := snap.ErrorMessageFA
		if msg == "" {
			msg = "زمان اتصال به پایان رسید؛ دوباره تلاش کنید."
		}
		m["error"] = msg
		m["code"] = "connect_timeout"
	case errors.Is(err, orchestrator.ErrConnectAborted):
		m["aborted"] = true
	default:
		msg := snap.ErrorMessageFA
		if msg == "" {
			msg = "اتصال برقرار نشد؛ دوباره تلاش کنید."
		}
		m["error"] = msg
		m["code"] = "connect_failed"
	}
	b, _ := json.Marshal(m)
	return string(b)
}
