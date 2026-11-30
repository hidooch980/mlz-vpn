package probe

import (
	"sort"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// UnknownCountryCode groups servers whose name carries no flag emoji.
const UnknownCountryCode = "unknown"

// CountrySummary is one row of the country picker shown by the app.
type CountrySummary struct {
	Code        string `json:"code"`
	NameFA      string `json:"name_fa"`
	Flag        string `json:"flag"`
	ServerCount int    `json:"server_count"`
	// HealthyCount is the number of servers that answered the last probe round.
	HealthyCount int `json:"healthy_count"`
	// BestPingMS is the best Real Delay measured in the last probe round (0 = not measured).
	BestPingMS int `json:"best_ping_ms"`
}

// FlagEmoji turns an ISO 3166-1 alpha-2 code into its flag emoji ("" if invalid).
func FlagEmoji(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return ""
	}
	const base = 0x1F1E6
	return string([]rune{rune(base + int(code[0]-'A')), rune(base + int(code[1]-'A'))})
}

// SummarizeCountries groups nodes by region for the country picker. delays maps
// NodeKey to the last measured Real Delay (0/missing = unmeasured or failed).
//
// Order (deterministic): countries with a measured server first, by best ping;
// then unmeasured countries by server count (desc); ties by code. Servers
// without a region form one "unknown" group that is always last.
func SummarizeCountries(nodes []model.Node, delays map[string]int) []CountrySummary {
	byCode := map[string]*CountrySummary{}
	seen := map[string]struct{}{}
	for _, n := range nodes {
		key := NodeKey(n)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		code := strings.ToUpper(strings.TrimSpace(n.Region))
		if FlagEmoji(code) == "" {
			code = UnknownCountryCode
		}
		row, ok := byCode[code]
		if !ok {
			row = &CountrySummary{Code: code}
			if code == UnknownCountryCode {
				row.NameFA = "نامشخص (بدون پرچم)"
				row.Flag = "🏳️"
			} else {
				row.NameFA = CountryNameFA(code)
				row.Flag = FlagEmoji(code)
			}
			byCode[code] = row
		}
		row.ServerCount++
		if ms := delays[key]; ms > 0 {
			row.HealthyCount++
			if row.BestPingMS == 0 || ms < row.BestPingMS {
				row.BestPingMS = ms
			}
		}
	}
	out := make([]CountrySummary, 0, len(byCode))
	for _, row := range byCode {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Code == UnknownCountryCode) != (b.Code == UnknownCountryCode) {
			return b.Code == UnknownCountryCode
		}
		if (a.BestPingMS > 0) != (b.BestPingMS > 0) {
			return a.BestPingMS > 0
		}
		if a.BestPingMS != b.BestPingMS {
			return a.BestPingMS < b.BestPingMS
		}
		if a.ServerCount != b.ServerCount {
			return a.ServerCount > b.ServerCount
		}
		return a.Code < b.Code
	})
	return out
}
