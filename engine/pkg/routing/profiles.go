package routing

import "strings"

// Competitor-gap wave: streaming and P2P routing profiles.
//
// Streaming: known streaming domains are forced through the tunnel (and
// resolved through the tunnel) even when a domestic-direct or geosite
// rule might otherwise send them direct, so geo-restricted catalogues see
// one consistent foreign exit for both DNS and media traffic.
//
// P2P: BitTorrent protocol traffic and UDP (DHT, uTP, tracker announces)
// go through the tunnel instead of leaking direct or being dropped by
// the TUN QUIC guard. Private/LAN destinations stay direct.

// StreamingSuffixes are the major streaming services and their media CDNs.
var StreamingSuffixes = []string{
	"netflix.com",
	"nflxvideo.net",
	"nflximg.net",
	"nflxext.com",
	"youtube.com",
	"googlevideo.com",
	"ytimg.com",
	"disneyplus.com",
	"dssott.com",
	"max.com",
	"hbomax.com",
	"hbo.com",
	"amazonvideo.com",
	"primevideo.com",
	"aiv-cdn.net",
	"hulu.com",
	"peacocktv.com",
	"paramountplus.com",
	"tv.apple.com",
	"spotify.com",
	"scdn.co",
	"twitch.tv",
	"ttvnw.net",
	"vimeo.com",
	"dailymotion.com",
	"crunchyroll.com",
	"discoveryplus.com",
	"espn.com",
	"bbc.co.uk",
	"itv.com",
	"channel4.com",
	"stan.com.au",
}

// StreamingRouteRule forces streaming domains through the proxy outbound.
func StreamingRouteRule(proxyTag string) RouteRule {
	return RouteRule{
		DomainSuffix: streamingSuffixes(),
		Outbound:     proxyTag,
	}
}

// StreamingDNSRule resolves streaming domains through the encrypted
// in-tunnel resolver so the catalogue region matches the exit IP.
func StreamingDNSRule() DNSRule {
	return DNSRule{
		DomainSuffix: streamingSuffixes(),
		Server:       "dns-remote",
	}
}

func streamingSuffixes() []string {
	out := make([]string, 0, len(StreamingSuffixes))
	for _, s := range StreamingSuffixes {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// P2PTrackerSuffixes are well-known public tracker domains whose DNS and
// announces must not leak outside the tunnel in the P2P profile.
var P2PTrackerSuffixes = []string{
	"opentrackr.org",
	"openbittorrent.com",
	"publicbt.com",
	"torrentproject.org",
	"tracker.bt4g.com",
}

// P2PRouteRules routes BitTorrent and UDP through the tunnel. The
// private-IP direct rule comes first so LAN peers/services stay local;
// the caller must also lift the TUN UDP/443 QUIC reject in this profile
// (see cores.BuildSingBoxConfig), otherwise DHT/uTP on 443 and QUIC
// trackers die before these rules are reached.
func P2PRouteRules(proxyTag string) []RouteRule {
	return []RouteRule{
		{IPIsPrivate: true, Outbound: "direct"},
		{Protocol: "bittorrent", Outbound: proxyTag},
		{DomainSuffix: append([]string(nil), P2PTrackerSuffixes...), Outbound: proxyTag},
		{Network: []string{"udp"}, Outbound: proxyTag},
	}
}

// P2PDNSRule resolves tracker domains through the tunnel resolver.
func P2PDNSRule() DNSRule {
	return DNSRule{
		DomainSuffix: append([]string(nil), P2PTrackerSuffixes...),
		Server:       "dns-remote",
	}
}
