// Package mirrors merges the built-in GitHub/CDN endpoints with optional
// independent mirrors (wave 1.1.0). An independent mirror is adapter-ready
// until the owner deploys one: the shipped lists are empty, and any URL the
// owner adds must be HTTPS. Mirrors only ever serve signed payloads (the
// Ed25519 feed and the Ed25519 update manifest), so a compromised or
// impersonated mirror cannot inject servers or updates; it can only withhold
// data, which the failover order below absorbs.
package mirrors

import (
	"net/url"
	"strings"
)

// Sanitize keeps only well-formed HTTPS URLs without embedded credentials,
// de-duplicated in first-seen order. Anything else (http, a placeholder the
// owner forgot to replace, a URL with userinfo) is dropped rather than
// fetched, so a misconfigured mirror list fails closed to the built-ins.
func Sanitize(urls []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(urls))
	for _, raw := range urls {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			continue
		}
		if _, dup := seen[raw]; dup {
			continue
		}
		seen[raw] = struct{}{}
		out = append(out, raw)
	}
	return out
}

// Merge returns the failover order for one verified payload: the built-in
// endpoints first, then the sanitized independent mirrors. Callers try each
// URL in order and verify every response (feed signature; keyless Sigstore
// bundle for the update manifest), so the first mirror that answers with a
// validly verified payload wins.
func Merge(builtIn, independent []string) []string {
	return Sanitize(append(append([]string{}, builtIn...), independent...))
}
