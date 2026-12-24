package routing

// Competitor-gap wave: built-in ad/tracker/malware DNS blocking, the
// NetShield / R.O.B.E.R.T. / DNS-blocklist equivalent, inside the sing-box
// config itself (no extra core, no server dependency).
//
// The built-in list is a curated starter set of well-known advertising,
// tracking and cryptomining suffixes — deliberately conservative so it
// does not break domestic Iranian services, banks or payment SDKs. Full
// coverage comes from the optional local rule-set files the release may
// ship beside geosite-ir.srs (see cores.availableRuleSets): when
// geosite-category-ads-all.srs or mlz-adblock.srs exists in the rule-set
// directory it is referenced by the same reject rules; when it does not,
// the built-in suffixes still block. Nothing is downloaded at runtime and
// no remote rule-set URL is ever trusted.
//
// Default choice (orchestrator): ON, with a persisted opt-out. Reasons:
// competitor parity is the point of this wave; blocking saves the user's
// metered Iranian mobile data and battery; and the conservative list
// avoids the false positives that make aggressive lists break apps.
// A user who hits a breakage can turn it off and the choice persists.

// AdBlockSuffixes are advertising/tracking domain suffixes rejected at
// DNS level (and, via AdBlockRouteRule, at route level for sniffed SNI).
var AdBlockSuffixes = []string{
	// Google ads / analytics.
	"doubleclick.net",
	"googlesyndication.com",
	"googleadservices.com",
	"googletagservices.com",
	"google-analytics.com",
	"analytics.google.com",
	"googletagmanager.com",
	"adservice.google.com",
	"2mdn.net",
	// Major ad exchanges / SSPs.
	"amazon-adsystem.com",
	"adnxs.com",
	"rubiconproject.com",
	"pubmatic.com",
	"openx.net",
	"criteo.com",
	"criteo.net",
	"taboola.com",
	"outbrain.com",
	"adsrvr.org",
	"bidswitch.net",
	"casalemedia.com",
	"smartadserver.com",
	"teads.tv",
	"spotxchange.com",
	"sharethrough.com",
	"adform.net",
	"yieldmo.com",
	"triplelift.com",
	"indexexchange.com",
	"lijit.com",
	"sovrn.com",
	"revcontent.com",
	"mgid.com",
	"advertising.com",
	"ads.yahoo.com",
	// Mobile ad networks.
	"adcolony.com",
	"applovin.com",
	"unityads.unity3d.com",
	"chartboost.com",
	"vungle.com",
	"inmobi.com",
	"smaato.net",
	"tapjoy.com",
	// Social / search ad + measurement endpoints (not the services
	// themselves: facebook.com, tiktok.com etc. stay reachable).
	"connect.facebook.net",
	"ads.linkedin.com",
	"snap.licdn.com",
	"ads.twitter.com",
	"analytics.twitter.com",
	"static.ads-twitter.com",
	"ads.tiktok.com",
	"analytics.tiktok.com",
	"bat.bing.com",
	"ads.pinterest.com",
	// Analytics / session-recording trackers.
	"scorecardresearch.com",
	"quantserve.com",
	"moatads.com",
	"hotjar.com",
	"fullstory.com",
	"mouseflow.com",
	"clarity.ms",
	"mixpanel.com",
	"amplitude.com",
	"segment.io",
	// Mobile attribution trackers.
	"appsflyer.com",
	"adjust.com",
	"kochava.com",
	"singular.net",
}

// MalwareBlockSuffixes are known cryptomining / malvertising suffixes.
// This is a small, high-confidence set; a maintained malware rule-set
// file (mlz-adblock.srs) is the scalable path and is picked up
// automatically when shipped.
var MalwareBlockSuffixes = []string{
	"coinhive.com",
	"coinimp.com",
	"authedmine.com",
	"cryptoloot.pro",
	"crypto-loot.com",
	"minero.cc",
	"webminepool.com",
	"coinblind.com",
	"jsecoin.com",
	"monerominer.rocks",
}

// AdBlockRuleSetTags names the optional local rule-set files (without the
// .srs extension) that extend the built-in lists when present in the
// rule-set directory. geosite-category-ads-all is the standard
// SagerNet sing-geosite category; mlz-adblock is an MLZ-maintained set.
var AdBlockRuleSetTags = []string{"geosite-category-ads-all", "mlz-adblock"}

// AdBlockDNSRules returns the DNS reject rules for the built-in lists,
// plus one reject rule referencing whichever optional rule-sets are
// actually available. These rules must be evaluated before every other
// DNS rule so a blocked domain is refused even if a domestic-direct or
// split-tunnel rule would otherwise resolve it.
func AdBlockDNSRules(availableRuleSets []string) []DNSRule {
	rules := []DNSRule{
		{Action: "reject", DomainSuffix: append([]string(nil), AdBlockSuffixes...)},
		{Action: "reject", DomainSuffix: append([]string(nil), MalwareBlockSuffixes...)},
	}
	if len(availableRuleSets) > 0 {
		rules = append(rules, DNSRule{
			Action:  "reject",
			RuleSet: append([]string(nil), availableRuleSets...),
		})
	}
	return rules
}

// AdBlockRouteRules is the route-level twin: connections whose sniffed
// SNI / DNS-mapped domain is blocked are rejected even if the app
// resolved the name itself (own DoH) or cached it from before the VPN
// started. Insert after the sniff/hijack-dns rules.
func AdBlockRouteRules(availableRuleSets []string) []RouteRule {
	rules := []RouteRule{
		{Action: "reject", DomainSuffix: append([]string(nil), AdBlockSuffixes...)},
		{Action: "reject", DomainSuffix: append([]string(nil), MalwareBlockSuffixes...)},
	}
	if len(availableRuleSets) > 0 {
		rules = append(rules, RouteRule{
			Action:  "reject",
			RuleSet: append([]string(nil), availableRuleSets...),
		})
	}
	return rules
}
