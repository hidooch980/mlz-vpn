package subtest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// DisplayName is the clean name the feed publishes for a tested server, e.g.
// "🇩🇪 DE-01 reality". Starting with the flag keeps the app's flag-based
// region detection working even for clients that ignore the feed region.
func DisplayName(cc string, idx int, transport string) string {
	return strings.TrimSpace(fmt.Sprintf("%s %s-%02d %s", FlagEmoji(cc), cc, idx, transport))
}

// RenameURI replaces the display name of a proxy URI (the #fragment, or the
// "ps" field inside a vmess:// JSON blob) without touching anything else.
// Collector names are mostly Telegram channel adverts; replacing them also
// stops the feed from advertising third parties.
func RenameURI(raw, name string) (string, error) {
	if strings.HasPrefix(strings.ToLower(raw), "vmess://") {
		payload := raw[len("vmess://"):]
		decoded, err := decodeB64(payload)
		if err != nil {
			return "", err
		}
		var obj map[string]any
		if err := json.Unmarshal(decoded, &obj); err != nil {
			return "", err
		}
		obj["ps"] = name
		enc, err := json.Marshal(obj)
		if err != nil {
			return "", err
		}
		return "vmess://" + base64.StdEncoding.EncodeToString(enc), nil
	}
	base := raw
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		base = raw[:i]
	}
	return base + "#" + url.PathEscape(name), nil
}

func decodeB64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	s = strings.TrimRight(s, "=")
	return base64.RawStdEncoding.DecodeString(s)
}
