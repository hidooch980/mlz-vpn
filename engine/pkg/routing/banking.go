package routing

// Wave 1.3.0 banking profile: domestic banking/payment domains always go
// direct (banks block foreign exit IPs), everything else uses the tunnel.
// The .ir suffix rules already cover most of these; the explicit list is
// defence in depth for when the geosite-ir rule-set is unavailable and
// for the payment domains that live on non-.ir TLDs. Suffix matching
// covers www./api./cdn. subdomains.

// BankingDirectSuffixes lists Iranian bank and payment-gateway domains
// that must never exit through the tunnel in the banking profile.
var BankingDirectSuffixes = []string{
	// Payment gateways / PSPs (some on non-.ir TLDs).
	"shaparak.ir",
	"shepa.com",
	"zarinpal.com",
	"idpay.ir",
	"pay.ir",
	"nextpay.org",
	"vandar.io",
	"zibal.ir",
	"payping.ir",
	"asanpardakht.ir",
	"pec.ir",
	"fanap.ir",
	// Banks.
	"bmi.ir",          // Bank Melli
	"bankmellat.ir",   // Mellat
	"bsi.ir",          // Saderat
	"tejaratbank.ir",  // Tejarat
	"banksepah.ir",    // Sepah
	"postbank.ir",     // Post Bank
	"refah-bank.ir",   // Refah
	"bankday.ir",      // Day
	"parsian-bank.ir", // Parsian
	"enbank.ir",       // Eghtesad Novin
	"shahr-bank.ir",   // Shahr
	"bankpasargad.ir", // Pasargad
	"samanbank.ir",    // Saman
	"karafarinbank.ir",
	"sinabank.ir",
	"tourismbank.ir",
	"qmb.ir", // Mehr Iran
	"resalatbank.ir",
	"ivbb.ir", // Tose'e Ta'avon
	"ttbank.ir",
	"bank-maskan.ir",
	"keshavarzi.ir",
	"edbi.ir", // Export Development
	"bki.ir",  // Keshavarzi alt
	"ayandehbank.ir",
	"middleeastbank.ir",
	"khavarmianebank.ir",
	"iran-zamin.ir",
	"sarmayehbank.ir",
	// Core domestic services a banking session typically touches.
	"my.gov.ir",
	"cbi.ir", // Central Bank
	"shetab.ir",
	"sejam.ir",
	"csdiran.ir",
}

// BankingRouteRule is the direct rule inserted before the proxy final in
// the banking profile.
func BankingRouteRule() RouteRule {
	return RouteRule{
		DomainSuffix: append([]string(nil), BankingDirectSuffixes...),
		Outbound:     "direct",
	}
}

// BankingDNSRule resolves banking domains with the domestic resolver so
// the bank sees a domestic lookup as well as a domestic connection.
func BankingDNSRule() DNSRule {
	return DNSRule{
		DomainSuffix: append([]string(nil), BankingDirectSuffixes...),
		Server:       "dns-iran-direct",
	}
}
