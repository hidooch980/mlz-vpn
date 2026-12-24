// Package subtest collects public V2Ray/Xray/sing-box subscriptions, filters
// and deduplicates them, tests every server end to end through a real core
// (sing-box, or Xray-core for XHTTP) under a hard per-server time budget,
// geolocates each server's real exit IP, scores it, and keeps the strongest
// servers per exit country. feedgen uses it to publish the signed feed.
package subtest

import (
	"bufio"
	"strings"
)

// Source tiers (wave 2.5.0, from the 2026-12-22 source research):
//   - TierPrimary: curated/verified upstream lists (Iran-tested or real
//     multi-round HTTP verified); listed first so the candidate cap keeps
//     them, still re-tested end to end by our own pipeline.
//   - TierStrict: useful aggregators with known noise (Iran exits, .ir
//     SNI, malformed URIs); only usable behind the full Prepare filter.
//   - TierRaw: raw reserves for our own test pipeline only. Nothing from
//     any tier is ever published without passing our end-to-end test.
const (
	TierPrimary = "primary"
	TierStrict  = "strict"
	TierRaw     = "raw"
)

// Source is one raw subscription file published in a public GitHub repo.
type Source struct {
	Repo    string `json:"repo"`
	URL     string `json:"url"`
	License string `json:"license"`
	Tier    string `json:"tier,omitempty"`
}

// CountryHint returns the exit country a per-country source file claims,
// from its path (configs/tr/, Turkey.txt, UAE.txt, ...), or "" for mixed
// files. It is only a candidate-pool priority hint: the 2026-12-24 check
// showed country files are heavily mislabeled (of 925 nodes in TR/AE
// files, only 53 even carried a TR/AE flag and 175 carried none), so the
// published region always comes from the measured exit geo.
func (s Source) CountryHint() string {
	u := strings.ToLower(s.URL)
	for _, hint := range []struct {
		code  string
		parts []string
	}{
		{"TR", []string{"/tr/", "turkey", "t%c3%bcrkiye", "/tr.txt"}},
		{"AE", []string{"/ae/", "emirates", "/uae", "/ae.txt"}},
		{"DE", []string{"/de/", "germany"}},
		{"NL", []string{"/nl/", "netherlands"}},
		{"FI", []string{"/fi/", "finland"}},
		{"FR", []string{"/fr/", "france"}},
		{"GB", []string{"/gb/", "united_kingdom", "/uk.txt", "/gb.txt"}},
		{"SE", []string{"/se/", "sweden"}},
		{"SG", []string{"/sg/", "singapore"}},
		{"JP", []string{"/jp/", "japan"}},
		{"US", []string{"/us/", "united_states", "/usa", "/us.txt"}},
		{"CA", []string{"/ca/", "canada", "/ca.txt"}},
	} {
		for _, p := range hint.parts {
			if strings.Contains(u, p) {
				return hint.code
			}
		}
	}
	return ""
}

// DefaultSources are actively maintained public collectors (most aimed at
// users in Iran). Each was checked to exist and to have been updated within
// the last few days when this list was written; dead ones fail softly at fetch
// time and are reported, never fatal. Licenses are the repos' own SPDX ids
// ("none" means the repo declares no license: the configs are third-party
// public posts the collector scraped, so we only redistribute ones we tested,
// with their channel names stripped).
var DefaultSources = []Source{
	// Wave 2.5.0 primary sources (research 2026-12-22): CNT-Cafe claims
	// testing from real Iranian IPs (small project, no licence: primary
	// with monitoring, never the only source); 0xRadikal verified is the
	// strongest quality pipeline (3 real HTTP rounds, sing-box/mihomo
	// validation) plus its top100; Au1rxx below is hourly sing-box tested.
	{"CNT-Cafe/Public-Configs", "https://raw.githubusercontent.com/CNT-Cafe/Public-Configs/main/%E2%9C%A7%20Public%20Configs", "none", TierPrimary},
	{"0xRadikal/Free-v2ray-Configs", "https://raw.githubusercontent.com/0xRadikal/Free-v2ray-Configs/main/verified/configs_base64.txt", "MIT", TierPrimary},
	{"0xRadikal/Free-v2ray-Configs", "https://raw.githubusercontent.com/0xRadikal/Free-v2ray-Configs/main/top100.txt", "MIT", TierPrimary},
	// Wave 2.5.0 strict sources: PSG aggregates Telegram channels (has
	// Iran-exit and inconsistent stats) and morpheusadam's iran bundle
	// shows .ir SNI / mismatched Reality URIs. Both are only usable
	// behind Prepare's hard filter (.ir host+SNI, insecure, no-TLS, weak
	// crypto, private hosts) plus our own end-to-end test and geo check.
	{"itsyebekhe/PSG", "https://raw.githubusercontent.com/itsyebekhe/PSG/main/subscriptions/xray/mix", "MIT", TierStrict},
	{"morpheusadam/v2ray-config", "https://raw.githubusercontent.com/morpheusadam/v2ray-config/main/subs/bundles/iran.txt", "MIT", TierStrict},
	{"morpheusadam/v2ray-config", "https://raw.githubusercontent.com/morpheusadam/v2ray-config/main/subs/bundles/best.txt", "MIT", TierStrict},
	// Wave 2.5.0 raw reserves: feed our test pipeline only, never direct
	// publication. barry-far and MatinGhanbari entries are further down.
	{"Alirewa/V2ray-Configs", "https://raw.githubusercontent.com/Alirewa/V2ray-Configs/main/sub1.txt", "MIT", TierRaw},
	{"Alirewa/V2ray-Configs", "https://raw.githubusercontent.com/Alirewa/V2ray-Configs/main/sub2.txt", "MIT", TierRaw},
	{"Alirewa/V2ray-Configs", "https://raw.githubusercontent.com/Alirewa/V2ray-Configs/main/sub3.txt", "MIT", TierRaw},
	{"MatinGhanbari/v2ray-configs", "https://raw.githubusercontent.com/MatinGhanbari/v2ray-configs/main/subscriptions/v2ray/all_sub.txt", "MIT", TierRaw},
	// Per-country files come first: Prepare caps the pool in source order
	// within each transport family, so these TR/AE/EU servers are never the
	// ones evicted by -max-candidates.
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/tested/test.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Turkey.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/UAE.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Germany.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Netherlands.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Finland.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Poland.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Sweden.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/T%C3%BCrkiye.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/United_Arab_Emirates.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Germany.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/The_Netherlands.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/France.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/United_Kingdom.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Finland.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Sweden.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Poland.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Italy.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Spain.txt", "none", TierRaw},
	// Au1rxx publishes hourly sing-box-tested nodes (research 2026-12-22).
	// Its TR/AE by-country files disappeared (404, checked 2026-12-24) and
	// were removed; TR/AE now come from the sources below.
	{"Au1rxx/free-vpn-subscriptions", "https://raw.githubusercontent.com/Au1rxx/free-vpn-subscriptions/main/output/v2ray-base64.txt", "MIT", TierPrimary},
	// Per-country / per-protocol sources (2026-12-24, checked live that
	// day; TR/AE first so the candidate cap keeps near-Iran servers).
	// lagzian/SS-Collector (MIT) splits by country and protocol and
	// claims 2-hourly testing: strict tier, still behind our filter+test.
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/tr/all.b64", "MIT", TierStrict},
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/ae/all.b64", "MIT", TierStrict},
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/de/all.b64", "MIT", TierStrict},
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/nl/all.b64", "MIT", TierStrict},
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/fi/all.b64", "MIT", TierStrict},
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/fr/all.b64", "MIT", TierStrict},
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/gb/all.b64", "MIT", TierStrict},
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/se/all.b64", "MIT", TierStrict},
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/sg/all.b64", "MIT", TierStrict},
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/jp/all.b64", "MIT", TierStrict},
	// Dedicated TR/AE files found 2026-12-24 (raw tier: tiny, untested
	// upstream, our filter drops e.g. .ir entry hosts).
	{"rzashakeri/v2ray-configs", "https://raw.githubusercontent.com/rzashakeri/v2ray-configs/main/configs/countries/TR.txt", "none", TierRaw},
	{"rzashakeri/v2ray-configs", "https://raw.githubusercontent.com/rzashakeri/v2ray-configs/main/configs/countries/AE.txt", "none", TierRaw},
	{"AmirVoid12/Free-Configs", "https://raw.githubusercontent.com/AmirVoid12/Free-Configs/main/countries/IPv4/TR.txt", "MIT", TierRaw},
	// miladtahanian splits by country, raw and untested upstream.
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/Turkey.txt", "none", TierRaw},
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/United_Arab_Emirates.txt", "none", TierRaw},
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/Germany.txt", "none", TierRaw},
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/Netherlands.txt", "none", TierRaw},
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/Finland.txt", "none", TierRaw},
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/France.txt", "none", TierRaw},
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/United_Kingdom.txt", "none", TierRaw},
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/Sweden.txt", "none", TierRaw},
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/Singapore.txt", "none", TierRaw},
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/Japan.txt", "none", TierRaw},
	// Dedicated US/CA/GB files (2026-12-24, all checked live that day,
	// every repo pushed the same day): GB was present but thin and
	// US/CA had no dedicated country files at all. Same hard filter,
	// our own end-to-end test and the 20% per-country share cap apply.
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/us/all.b64", "MIT", TierStrict},
	{"lagzian/SS-Collector", "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/ca/all.b64", "MIT", TierStrict},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/United_States.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Canada.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/USA.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Canada.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/UK.txt", "none", TierRaw},
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/United_States.txt", "none", TierRaw},
	{"miladtahanian/V2RayScrapeByCountry", "https://raw.githubusercontent.com/miladtahanian/V2RayScrapeByCountry/main/Countries/Canada.txt", "none", TierRaw},
	{"rzashakeri/v2ray-configs", "https://raw.githubusercontent.com/rzashakeri/v2ray-configs/main/configs/countries/US.txt", "none", TierRaw},
	{"rzashakeri/v2ray-configs", "https://raw.githubusercontent.com/rzashakeri/v2ray-configs/main/configs/countries/GB.txt", "none", TierRaw},
	{"AmirVoid12/Free-Configs", "https://raw.githubusercontent.com/AmirVoid12/Free-Configs/main/countries/IPv4/US.txt", "MIT", TierRaw},
	{"AmirVoid12/Free-Configs", "https://raw.githubusercontent.com/AmirVoid12/Free-Configs/main/countries/IPv4/CA.txt", "MIT", TierRaw},
	{"AmirVoid12/Free-Configs", "https://raw.githubusercontent.com/AmirVoid12/Free-Configs/main/countries/IPv4/GB.txt", "MIT", TierRaw},
	// Per-protocol bundles for diversity (UDP/Trojan were starved).
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Protocol/Hysteria2.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Protocol/Tuic.txt", "none", TierRaw},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Protocol/Trojan.txt", "none", TierRaw},
	{"morpheusadam/v2ray-config", "https://raw.githubusercontent.com/morpheusadam/v2ray-config/main/subs/bundles/verified-iran.txt", "MIT", TierStrict},
	{"morpheusadam/v2ray-config", "https://raw.githubusercontent.com/morpheusadam/v2ray-config/main/subs/bundles/tuic.txt", "MIT", TierStrict},
	{"morpheusadam/v2ray-config", "https://raw.githubusercontent.com/morpheusadam/v2ray-config/main/subs/bundles/hysteria2.txt", "MIT", TierStrict},
	{"barry-far/V2ray-Config", "https://raw.githubusercontent.com/barry-far/V2ray-Config/main/Sub1.txt", "MIT", TierRaw},
	{"barry-far/V2ray-Config", "https://raw.githubusercontent.com/barry-far/V2ray-Config/main/Sub2.txt", "MIT", TierRaw},
	{"mahdibland/V2RayAggregator", "https://raw.githubusercontent.com/mahdibland/V2RayAggregator/master/sub/sub_merge.txt", "GPL-3.0", TierRaw},
	{"Surfboardv2ray/TGParse", "https://raw.githubusercontent.com/Surfboardv2ray/TGParse/main/splitted/vless", "none", TierRaw},
	{"Surfboardv2ray/TGParse", "https://raw.githubusercontent.com/Surfboardv2ray/TGParse/main/splitted/trojan", "none", TierRaw},
	{"Surfboardv2ray/TGParse", "https://raw.githubusercontent.com/Surfboardv2ray/TGParse/main/splitted/hysteria2", "none", TierRaw},
	{"MatinGhanbari/v2ray-configs", "https://raw.githubusercontent.com/MatinGhanbari/v2ray-configs/main/subscriptions/v2ray/super-sub.txt", "MIT", TierRaw},
	{"mahsanet/MahsaFreeConfig", "https://raw.githubusercontent.com/mahsanet/MahsaFreeConfig/main/mtn/sub_1.txt", "none", TierRaw},
	{"mahsanet/MahsaFreeConfig", "https://raw.githubusercontent.com/mahsanet/MahsaFreeConfig/main/mci/sub_1.txt", "none", TierRaw},
	{"mahsanet/MahsaFreeConfig", "https://raw.githubusercontent.com/mahsanet/MahsaFreeConfig/main/app/sub.txt", "none", TierRaw},
	{"ALIILAPRO/v2rayNG-Config", "https://raw.githubusercontent.com/ALIILAPRO/v2rayNG-Config/main/sub.txt", "GPL-3.0", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Protocols/vless.txt", "none", TierRaw},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Protocols/trojan.txt", "none", TierRaw},
	{"MhdiTaheri/V2rayCollector_Py", "https://raw.githubusercontent.com/MhdiTaheri/V2rayCollector_Py/main/sub/Mix/mix.txt", "GPL-3.0", TierRaw},
	{"Mahdi0024/ProxyCollector", "https://raw.githubusercontent.com/Mahdi0024/ProxyCollector/master/sub/proxies.txt", "none", TierRaw},
	{"iboxz/free-v2ray-collector", "https://raw.githubusercontent.com/iboxz/free-v2ray-collector/main/main/mix", "none", TierRaw},
	{"DukeMehdi/FreeList-V2ray-Configs", "https://raw.githubusercontent.com/DukeMehdi/FreeList-V2ray-Configs/main/Configs/Lite-DukeMehdi-Configs.txt", "none", TierRaw},
	{"NiREvil/vless", "https://raw.githubusercontent.com/NiREvil/vless/main/sub/SSTime", "GPL-3.0", TierRaw},
}

// ParseSourceList reads one source per line ("URL" or "repo URL [license [tier]]");
// blank lines and lines starting with # are ignored. Commas also separate
// entries so the legacy feedgen -sources flag keeps working.
func ParseSourceList(text string) []Source {
	var out []Source
	sc := bufio.NewScanner(strings.NewReader(strings.ReplaceAll(text, ",", "\n")))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		switch {
		case len(fields) == 1:
			out = append(out, Source{URL: fields[0], Repo: repoFromURL(fields[0]), Tier: TierRaw})
		case len(fields) == 2:
			out = append(out, Source{Repo: fields[0], URL: fields[1], Tier: TierRaw})
		case len(fields) == 3:
			out = append(out, Source{Repo: fields[0], URL: fields[1], License: fields[2], Tier: TierRaw})
		default:
			out = append(out, Source{Repo: fields[0], URL: fields[1], License: fields[2], Tier: fields[3]})
		}
	}
	return out
}

func repoFromURL(u string) string {
	const prefix = "https://raw.githubusercontent.com/"
	if !strings.HasPrefix(u, prefix) {
		return u
	}
	parts := strings.SplitN(strings.TrimPrefix(u, prefix), "/", 3)
	if len(parts) < 2 {
		return u
	}
	return parts[0] + "/" + parts[1]
}
