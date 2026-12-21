package mirrors

import (
	"reflect"
	"testing"
)

func TestSanitizeKeepsOnlyHTTPSWithoutCredentials(t *testing.T) {
	got := Sanitize([]string{
		"https://mirror.example.com/feed.v1.json",
		"http://mirror.example.com/feed.v1.json", // plain http: dropped
		"https://user:pass@mirror.example.com/feed.v1.json",
		"REPLACE_WITH_MIRROR_URL",
		"",
		"  https://mirror.example.com/feed.v1.json  ", // duplicate after trim
		"https://cdn.example.net/feed.v1.json",
	})
	want := []string{
		"https://mirror.example.com/feed.v1.json",
		"https://cdn.example.net/feed.v1.json",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestMergePutsBuiltInsFirstAndEmptyIndependentIsNoOp(t *testing.T) {
	builtIn := []string{"https://raw.githubusercontent.com/x/feed.v1.json"}
	if got := Merge(builtIn, nil); !reflect.DeepEqual(got, builtIn) {
		t.Fatalf("empty independent list must not change built-ins: %v", got)
	}
	got := Merge(builtIn, []string{"https://mirror.example.com/feed.v1.json"})
	want := []string{builtIn[0], "https://mirror.example.com/feed.v1.json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
