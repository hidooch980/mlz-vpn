package lan

import "testing"

func TestLANHelpers(t *testing.T) {
	pin, err := GeneratePIN()
	if err != nil {
		t.Fatalf("expected secure PIN generation, got error: %v", err)
	}
	if len(pin) != 12 {
		t.Fatalf("expected 12-digit LAN credential, got %q", pin)
	}
	for _, ch := range pin {
		if ch < '0' || ch > '9' {
			t.Fatalf("expected numeric PIN, got %q", pin)
		}
	}

	primary, list := DetectLANAddresses()
	if primary == "" || len(list) == 0 {
		t.Fatalf("expected non-empty primary IP fallback, got primary=%q list=%v", primary, list)
	}
}
