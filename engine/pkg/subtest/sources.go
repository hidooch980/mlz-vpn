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

// Source is one raw subscription file published in a public GitHub repo.
type Source struct {
	Repo    string `json:"repo"`
	URL     string `json:"url"`
	License string `json:"license"`
}

// DefaultSources are actively maintained public collectors (most aimed at
// users in Iran). Each was checked to exist and to have been updated within
// the last few days when this list was written; dead ones fail softly at fetch
// time and are reported, never fatal. Licenses are the repos' own SPDX ids
// ("none" means the repo declares no license: the configs are third-party
// public posts the collector scraped, so we only redistribute ones we tested,
// with their channel names stripped).
var DefaultSources = []Source{
	// Per-country files come first: Prepare caps the pool in source order
	// within each transport family, so these TR/AE/EU servers are never the
	// ones evicted by -max-candidates.
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/tested/test.txt", "none"},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Turkey.txt", "none"},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/UAE.txt", "none"},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Germany.txt", "none"},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Netherlands.txt", "none"},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Finland.txt", "none"},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Poland.txt", "none"},
	{"Argh73/VpnConfigCollector", "https://raw.githubusercontent.com/Argh73/VpnConfigCollector/main/Splitted-By-Country/Sweden.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/T%C3%BCrkiye.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/United_Arab_Emirates.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Germany.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/The_Netherlands.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/France.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/United_Kingdom.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Finland.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Sweden.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Poland.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Italy.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Countries/Spain.txt", "none"},
	// Au1rxx publishes sing-box-verified nodes but its last commit was
	// 2026-10-30; kept because many nodes still pass, harmless if it dies.
	{"Au1rxx/free-vpn-subscriptions", "https://raw.githubusercontent.com/Au1rxx/free-vpn-subscriptions/main/output/by-country/v2ray-base64-TR.txt", "MIT"},
	{"Au1rxx/free-vpn-subscriptions", "https://raw.githubusercontent.com/Au1rxx/free-vpn-subscriptions/main/output/by-country/v2ray-base64-AE.txt", "MIT"},
	{"Au1rxx/free-vpn-subscriptions", "https://raw.githubusercontent.com/Au1rxx/free-vpn-subscriptions/main/output/v2ray-base64.txt", "MIT"},
	{"barry-far/V2ray-Config", "https://raw.githubusercontent.com/barry-far/V2ray-Config/main/Sub1.txt", "MIT"},
	{"barry-far/V2ray-Config", "https://raw.githubusercontent.com/barry-far/V2ray-Config/main/Sub2.txt", "MIT"},
	{"mahdibland/V2RayAggregator", "https://raw.githubusercontent.com/mahdibland/V2RayAggregator/master/sub/sub_merge.txt", "GPL-3.0"},
	{"Surfboardv2ray/TGParse", "https://raw.githubusercontent.com/Surfboardv2ray/TGParse/main/splitted/vless", "none"},
	{"Surfboardv2ray/TGParse", "https://raw.githubusercontent.com/Surfboardv2ray/TGParse/main/splitted/trojan", "none"},
	{"Surfboardv2ray/TGParse", "https://raw.githubusercontent.com/Surfboardv2ray/TGParse/main/splitted/hysteria2", "none"},
	{"MatinGhanbari/v2ray-configs", "https://raw.githubusercontent.com/MatinGhanbari/v2ray-configs/main/subscriptions/v2ray/super-sub.txt", "MIT"},
	{"mahsanet/MahsaFreeConfig", "https://raw.githubusercontent.com/mahsanet/MahsaFreeConfig/main/mtn/sub_1.txt", "none"},
	{"mahsanet/MahsaFreeConfig", "https://raw.githubusercontent.com/mahsanet/MahsaFreeConfig/main/mci/sub_1.txt", "none"},
	{"mahsanet/MahsaFreeConfig", "https://raw.githubusercontent.com/mahsanet/MahsaFreeConfig/main/app/sub.txt", "none"},
	{"ALIILAPRO/v2rayNG-Config", "https://raw.githubusercontent.com/ALIILAPRO/v2rayNG-Config/main/sub.txt", "GPL-3.0"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Protocols/vless.txt", "none"},
	{"SoliSpirit/v2ray-configs", "https://raw.githubusercontent.com/SoliSpirit/v2ray-configs/main/Protocols/trojan.txt", "none"},
	{"MhdiTaheri/V2rayCollector_Py", "https://raw.githubusercontent.com/MhdiTaheri/V2rayCollector_Py/main/sub/Mix/mix.txt", "GPL-3.0"},
	{"Mahdi0024/ProxyCollector", "https://raw.githubusercontent.com/Mahdi0024/ProxyCollector/master/sub/proxies.txt", "none"},
	{"iboxz/free-v2ray-collector", "https://raw.githubusercontent.com/iboxz/free-v2ray-collector/main/main/mix", "none"},
	{"DukeMehdi/FreeList-V2ray-Configs", "https://raw.githubusercontent.com/DukeMehdi/FreeList-V2ray-Configs/main/Configs/Lite-DukeMehdi-Configs.txt", "none"},
	{"NiREvil/vless", "https://raw.githubusercontent.com/NiREvil/vless/main/sub/SSTime", "GPL-3.0"},
}

// ParseSourceList reads one source per line ("URL" or "repo URL [license]");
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
			out = append(out, Source{URL: fields[0], Repo: repoFromURL(fields[0])})
		case len(fields) == 2:
			out = append(out, Source{Repo: fields[0], URL: fields[1]})
		default:
			out = append(out, Source{Repo: fields[0], URL: fields[1], License: fields[2]})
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
