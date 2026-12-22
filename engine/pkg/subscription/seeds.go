package subscription

import "github.com/mlz-vpn/mlz-vpn/engine/pkg/model"

// Bootstrap seeds (wave 2.1.0): picked 2026-12-22 from the then-current
// signed feed (generated 2026-12-22T02:45Z), diverse protocols/regions,
// TLS verification kept on. They are public, short-lived endpoints used
// only until the first signed feed arrives, then replaced by it. Refresh
// them every release; SeedsExpireAt is the honest freshness bound shown
// in diagnostics.
const (
	SeedsGeneratedAt = "2026-12-22"
	SeedsExpireAt    = "2027-01-21"
)

// EmbeddedSeeds returns the bootstrap pool used when no signed feed has
// ever been accepted (first launch offline or a long CI outage).
func EmbeddedSeeds() []model.FeedNode {
	return []model.FeedNode{
		{ID: "seed-node-041", Engine: "sing-box", Protocol: "vless", Region: "US", ConfigURI: "vless://1b4b11d5-4c2d-4533-9a55-636757cdee94@195.211.98.43:443?encryption=none&flow=xtls-rprx-vision&fp=chrome&headerType=none&host=%2F&pbk=xPnpkXu5qfwIArlHKvJsqKJnGdGbJK1tT2GzWMyLohA&security=reality&sid=9c56fddf237e8eaf&sni=www.cloudflare.com&type=tcp#%F0%9F%87%BA%F0%9F%87%B8%20US-01%20reality"},
		{ID: "seed-node-042", Engine: "sing-box", Protocol: "vless", Region: "US", ConfigURI: "vless://4b0f681b-16c7-449e-a9f3-e2fda6690633@121.127.34.133:443?encryption=none&flow=xtls-rprx-vision&fp=chrome&headerType=none&host=%2F&pbk=QLR3FNBXTQ2Qx3jI29Vukzt1oyVWaEMZ6FI-Ch9711s&security=reality&sid=1008dc7c&sni=addons.mozilla.org&type=tcp#%F0%9F%87%BA%F0%9F%87%B8%20US-02%20reality"},
		{ID: "seed-node-063", Engine: "sing-box", Protocol: "vless", Region: "CA", ConfigURI: "vless://652c1a22-1b2a-42f0-8b01-16de5ca99da3@178.93.212.133:52014?flow=xtls-rprx-vision&fp=chrome&headerType=none&path=%2F&pbk=JUkCK2CiHZ92Em3r49FEwQ8HXflDOnPXYWnrSmDG22s&security=reality&sid=d4b7e8c1a9f2b3e5&sni=cloudflare.com&type=tcp#%F0%9F%87%A8%F0%9F%87%A6%20CA-01%20reality"},
		{ID: "seed-node-043", Engine: "sing-box", Protocol: "vless", Region: "US", ConfigURI: "vless://a33f9fb8-51bb-46d0-8d3a-6b54fdc15943@207.244.243.12:443?alpn=h3&flow=xtls-rprx-vision&fp=chrome&pbk=7pnL_m6XftDfRH5Lue-2zI1a0XWg-xcQd5F8m5lqChg&security=reality&sid=d5f348390b201e86&sni=www.cloudflare.com&type=tcp#%F0%9F%87%BA%F0%9F%87%B8%20US-03%20reality"},
		{ID: "seed-node-002", Engine: "sing-box", Protocol: "trojan", Region: "DE", ConfigURI: "trojan://bpb-trojan@104.26.4.57:443?alpn=h3&fp=chrome&path=%2Ftr%3Fed%3D2560&sni=kargar001.pages.dev&type=ws#%F0%9F%87%A9%F0%9F%87%AA%20DE-02%20ws-tls"},
		{ID: "seed-node-015", Engine: "sing-box", Protocol: "hysteria2", Region: "NL", ConfigURI: "hysteria2://04920673-035c-410d-94e4-5b1469d3fb6f@171.22.183.158:42848?sni=171.22.183.158#%F0%9F%87%B3%F0%9F%87%B1%20NL-07%20hysteria2"},
		{ID: "seed-node-163", Engine: "sing-box", Protocol: "shadowsocks", Region: "MX", ConfigURI: "ss://YWVzLTI1Ni1nY206WlJwZ2FCZUd4dEVOSVhndmhwa1pCS3o5R25XUlMyZFljeDlPK2EyaXdOND0@151.242.20.27:19999#%F0%9F%87%B2%F0%9F%87%BD%20MX-01%20shadowsocks"},
		{ID: "seed-node-129", Engine: "sing-box", Protocol: "hysteria2", Region: "AT", ConfigURI: "hysteria2://0eb8aa8e7d845ff385fb1f6307c8a95a@62.60.239.64:8443?sni=vienna.allgoodvpn.su#%F0%9F%87%A6%F0%9F%87%B9%20AT-03%20hysteria2"},
		{ID: "seed-node-157", Engine: "sing-box", Protocol: "hysteria2", Region: "KR", ConfigURI: "hysteria2://C0DD7bgChaltqnh%2FT2az6ijM@193.122.106.29:20000?obfs=salamander&obfs-password=C0DD7bgChaltqnh%2FT2az6ijM&sni=hy2-kr.whuiy.xyz#%F0%9F%87%B0%F0%9F%87%B7%20KR-01%20hysteria2"},
		{ID: "seed-node-085", Engine: "sing-box", Protocol: "hysteria2", Region: "JP", ConfigURI: "hysteria2://vn6ur865fuguzrhm@156.231.116.252:10646?obfs=salamander&obfs-password=bstvav34c52yyiry&sni=156.231.116.252#%F0%9F%87%AF%F0%9F%87%B5%20JP-07%20hysteria2"},
		{ID: "seed-node-034", Engine: "sing-box", Protocol: "shadowsocks", Region: "GB", ConfigURI: "ss://YWVzLTI1Ni1nY206WlJwZ2FCZUd4dEVOSVhndmhwa1pCS3o5R25XUlMyZFljeDlPK2EyaXdOND0@38.114.120.78:19999#%F0%9F%87%AC%F0%9F%87%A7%20GB-02%20shadowsocks"},
		{ID: "seed-node-032", Engine: "sing-box", Protocol: "shadowsocks", Region: "FR", ConfigURI: "ss://YWVzLTI1Ni1nY206WlJwZ2FCZUd4dEVOSVhndmhwa1pCS3o5R25XUlMyZFljeDlPK2EyaXdOND0@79.127.169.139:19999#%F0%9F%87%AB%F0%9F%87%B7%20FR-08%20shadowsocks"},
		{ID: "seed-node-048", Engine: "sing-box", Protocol: "tuic", Region: "US", ConfigURI: "tuic://4aa8b639-21ab-45df-acf3-1b9f9a605e35:alvin9999.com@198.247.124.153:33556?alpn=h3&congestion_control=cubic&servername=quick2.634570.xyz&sni=quick2.634570.xyz&udp=true&udp_relay_mode=native#%F0%9F%87%BA%F0%9F%87%B8%20US-08%20tuic"},
	}
}
