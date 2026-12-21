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

// SanitizeURI removes collector advertising from parameter values in the URI
// that is distributed to clients. Cleaning Node.Params alone is not enough:
// BuildAndSignFeed serializes Node.RawURI.
//
// Standard URL schemes are handled with net/url so userinfo stays separate
// from the query. VMess stores its equivalent fields in a base64 JSON object,
// which is decoded and rewritten. If a malformed input reaches this point the
// function returns it unchanged; the parser/tester remains the authority on
// whether a node is publishable.
func SanitizeURI(raw string) string {
	if strings.HasPrefix(strings.ToLower(raw), "vmess://") {
		payload := raw[len("vmess://"):]
		decoded, err := decodeB64(payload)
		if err != nil {
			return raw
		}
		var obj map[string]any
		if json.Unmarshal(decoded, &obj) != nil {
			return raw
		}
		for k, value := range obj {
			key := strings.ToLower(strings.TrimSpace(k))
			if key == "ps" || protectedParams[key] {
				continue
			}
			s, ok := value.(string)
			if !ok {
				continue
			}
			obj[k] = stripAdText(s)
		}
		encoded, err := json.Marshal(obj)
		if err != nil {
			return raw
		}
		return "vmess://" + base64.StdEncoding.EncodeToString(encoded)
	}

	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return raw
	}
	query := u.Query()
	for key, values := range query {
		if protectedParams[strings.ToLower(strings.TrimSpace(key))] {
			continue
		}
		cleaned := make([]string, 0, len(values))
		for _, value := range values {
			value = stripAdText(value)
			if value != "" {
				cleaned = append(cleaned, value)
			}
		}
		if len(cleaned) == 0 {
			query.Del(key)
		} else {
			query[key] = cleaned
		}
	}
	u.RawQuery = query.Encode()
	return u.String()
}

func decodeB64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	s = strings.TrimRight(s, "=")
	return base64.RawStdEncoding.DecodeString(s)
}
