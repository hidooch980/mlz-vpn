package cores

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Psiphon network identity used by open-source Psiphon integrations
// (Hiddify, Oblivion/warp-plus). The server list is signed by Psiphon Inc.;
// the tunnel core refuses lists that do not verify against this key.
const (
	psiphonPropagationChannelID = "FFFFFFFFFFFFFFFF"
	psiphonSponsorID            = "FFFFFFFFFFFFFFFF"
	psiphonRemoteServerListURL  = "https://s3.amazonaws.com//psiphon/web/mjr4-p23r-puwl/server_list_compressed"
	psiphonServerListPublicKey  = "MIICIDANBgkqhkiG9w0BAQEFAAOCAg0AMIICCAKCAgEAt7Ls+/39r+T6zNW7GiVpJfzq/xvL9SBH" +
		"5rIFnk0RXYEYavax3WS6HOD35eTAqn8AniOwiH+DOkvgSKF2caqk/y1dfq47Pdymtwzp9ikpB1C5" +
		"OfAysXzBiwVJlCdajBKvBZDerV1cMvRzCKvKwRmvDmHgphQQ7WfXIGbRbmmk6opMBh3roE42Kcot" +
		"LFtqp0RRwLtcBRNtCdsrVsjiI1Lqz/lH+T61sGjSjQ3CHMuZYSQJZo/KrvzgQXpkaCTdbObxHqb6" +
		"/+i1qaVOfEsvjoiyzTxJADvSytVtcTjijhPEV6XskJVHE1Zgl+7rATr/pDQkw6DPCNBS1+Y6fy7G" +
		"stZALQXwEDN/qhQI9kWkHijT8ns+i1vGg00Mk/6J75arLhqcodWsdeG/M/moWgqQAnlZAGVtJI1O" +
		"geF5fsPpXu4kctOfuZlGjVZXQNW34aOzm8r8S0eVZitPlbhcPiR4gT/aSMz/wd8lZlzZYsje/Jr8" +
		"u/YtlwjjreZrGRmG8KMOzukV3lLmMppXFMvl4bxv6YFEmIuTsOhbLTwFgh7KYNjodLj/LsqRVfwz" +
		"31PgWQFTEPICV7GCvgVlPRxnofqKSjgTWI4mxDhBpVcATvaoBl1L/6WLbFvBsoAUBItWwctO2xal" +
		"KxF5szhGm8lccoc5MZr8kfE0uxMgsxz4er68iCID+rsCAQM="
)

// PsiphonOptions configures the Psiphon console client sidecar.
type PsiphonOptions struct {
	SocksPort      int
	DataDir        string
	EgressRegion   string
	EstablishLimit int // seconds
}

// BuildPsiphonConfig renders the JSON config consumed by
// psiphon-tunnel-core's ConsoleClient (-config). Only the local SOCKS proxy is
// enabled, bound to loopback; sing-box chains into it as its outbound.
func BuildPsiphonConfig(o PsiphonOptions) ([]byte, error) {
	if o.SocksPort <= 0 || o.SocksPort > 65535 {
		return nil, fmt.Errorf("psiphon needs a valid local socks port")
	}
	if strings.TrimSpace(o.DataDir) == "" {
		return nil, fmt.Errorf("psiphon needs a data directory")
	}
	limit := o.EstablishLimit
	if limit <= 0 {
		limit = 75
	}
	cfg := map[string]any{
		"PropagationChannelId": psiphonPropagationChannelID,
		"SponsorId":            psiphonSponsorID,
		"RemoteServerListURLs": []map[string]any{{
			// TransferURL.URL is base64 in Psiphon's config schema.
			"URL":               base64.StdEncoding.EncodeToString([]byte(psiphonRemoteServerListURL)),
			"OnlyAfterAttempts": 0,
			"SkipVerify":        false,
		}},
		"RemoteServerListSignaturePublicKey": psiphonServerListPublicKey,
		"DataRootDirectory":                  o.DataDir,
		"LocalSocksProxyPort":                o.SocksPort,
		"DisableLocalHTTPProxy":              true,
		"EstablishTunnelTimeoutSeconds":      limit,
		"ClientPlatform":                     "Windows_mlz-vpn",
		"EmitDiagnosticNotices":              false,
	}
	if region := strings.ToUpper(strings.TrimSpace(o.EgressRegion)); region != "" {
		cfg["EgressRegion"] = region
	}
	return json.MarshalIndent(cfg, "", "  ")
}

// Tor Browser 16.0.3 built-in bridges (tor/pluggable_transports/pt_config.json
// of the pinned expert bundle). Snowflake is listed first: it is domain-fronted
// through a CDN and is the most reliable Tor transport in Iran; obfs4 bridges
// are the fallback when WebRTC/STUN is blocked.
var (
	TorSnowflakeBridges = []string{
		"snowflake 192.0.2.3:80 2B280B23E1107BB62ABFC40DDCC8824814F80A72 fingerprint=2B280B23E1107BB62ABFC40DDCC8824814F80A72 url=https://1098762253.rsc.cdn77.org/ fronts=app.datapacket.com,www.datapacket.com ice=stun:stun.epygi.com:3478,stun:stun.uls.co.za:3478,stun:stun.voipgate.com:3478,stun:stun.mixvoip.com:3478,stun:stun.telnyx.com:3478,stun:stun.hot-chilli.net:3478,stun:stun.fitauto.ru:3478,stun:stun.m-online.net:3478 utls-imitate=hellorandomizedalpn",
		"snowflake 192.0.2.4:80 8838024498816A039FCBBAB14E6F40A0843051FA fingerprint=8838024498816A039FCBBAB14E6F40A0843051FA url=https://1098762253.rsc.cdn77.org/ fronts=app.datapacket.com,www.datapacket.com ice=stun:stun.epygi.com:3478,stun:stun.uls.co.za:3478,stun:stun.voipgate.com:3478,stun:stun.mixvoip.com:3478,stun:stun.telnyx.com:3478,stun:stun.hot-chilli.net:3478,stun:stun.fitauto.ru:3478,stun:stun.m-online.net:3478 utls-imitate=hellorandomizedalpn",
	}
	TorObfs4Bridges = []string{
		"obfs4 37.218.245.14:38224 D9A82D2F9C2F65A18407B1D2B764F130847F8B5D cert=bjRaMrr1BRiAW8IE9U5z27fQaYgOhX1UCmOpg2pFpoMvo6ZgQMzLsaTzzQNTlm7hNcb+Sg iat-mode=0",
		"obfs4 209.148.46.65:443 74FAD13168806246602538555B5521A0383A1875 cert=ssH+9rP8dG2NLDN2XuFw63hIO/9MNNinLmxQDpVa+7kTOa9/m+tGWT1SmSYpQ9uTBGa6Hw iat-mode=0",
		"obfs4 146.57.248.225:22 10A6CD36A537FCE513A322361547444B393989F0 cert=K1gDtDAIcUfeLqbstggjIw2rtgIKqdIhUlHp82XRqNSq/mtAjp1BIC9vHKJ2FAEpGssTPw iat-mode=0",
		"obfs4 45.145.95.6:27015 C5B7CD6946FF10C5B3E89691A7D3F2C122D2117C cert=TD7PbUO0/0k6xYHMPW3vJxICfkMZNdkRrb63Zhl5j9dW3iRGiCx0A7mPhe5T2EDzQ35+Zw iat-mode=0",
		"obfs4 51.222.13.177:80 5EDAC3B810E12B01F6FD8050D2FD3E277B289A08 cert=2uplIpLQ0q9+0qMFrK5pkaYRDOe460LL9WHBvatgkuRr/SL31wBOEupaMMJ6koRE6Ld0ew iat-mode=0",
		"obfs4 212.83.43.95:443 BFE712113A72899AD685764B211FACD30FF52C31 cert=ayq0XzCwhpdysn5o0EyDUbmSOx3X/oTEbzDMvczHOdBJKlvIdHHLJGkZARtT4dcBFArPPg iat-mode=1",
		"obfs4 212.83.43.74:443 39562501228A4D5E27FCA4C0C81A01EE23AE3EE4 cert=PBwr+S8JTVZo6MPdHnkTwXJPILWADLqfMGoVvhZClMq/Urndyd42BwX9YFJHZnBB3H0XCw iat-mode=1",
	}
)

// TorOptions configures the Tor sidecar.
type TorOptions struct {
	SocksPort int
	DataDir   string
	// LyrebirdPath is the pluggable-transport binary as Tor should exec it.
	// Tor splits ClientTransportPlugin on whitespace and has no quoting, so on
	// Windows (install paths with spaces) the runner passes the bare file
	// name and starts tor.exe from the cores directory instead.
	LyrebirdPath string
	Snowflake    []string
	Obfs4        []string
}

// BuildTorrc renders a client-only torrc that reaches Tor exclusively through
// Snowflake/obfs4 bridges served by lyrebird, exposing SOCKS on loopback.
func BuildTorrc(o TorOptions) (string, error) {
	if o.SocksPort <= 0 || o.SocksPort > 65535 {
		return "", fmt.Errorf("tor needs a valid local socks port")
	}
	if strings.TrimSpace(o.DataDir) == "" {
		return "", fmt.Errorf("tor needs a data directory")
	}
	if strings.TrimSpace(o.LyrebirdPath) == "" || strings.ContainsAny(o.LyrebirdPath, " \t\r\n") {
		return "", fmt.Errorf("tor pluggable transport path must be non-empty and contain no whitespace")
	}
	snowflake := o.Snowflake
	if snowflake == nil {
		snowflake = TorSnowflakeBridges
	}
	obfs4 := o.Obfs4
	if obfs4 == nil {
		obfs4 = TorObfs4Bridges
	}
	if len(snowflake)+len(obfs4) == 0 {
		return "", fmt.Errorf("tor needs at least one bridge")
	}
	var b strings.Builder
	line := func(k, v string) { b.WriteString(k + " " + v + "\n") }
	line("SocksPort", "127.0.0.1:"+strconv.Itoa(o.SocksPort))
	line("DataDirectory", torQuote(o.DataDir))
	line("ClientOnly", "1")
	line("AvoidDiskWrites", "1")
	line("UseBridges", "1")
	line("Log", "notice stdout")
	line("ClientTransportPlugin", "snowflake exec "+o.LyrebirdPath)
	line("ClientTransportPlugin", "obfs4 exec "+o.LyrebirdPath)
	for _, br := range append(append([]string{}, snowflake...), obfs4...) {
		br = strings.TrimSpace(br)
		if br == "" || strings.ContainsAny(br, "\r\n") {
			return "", fmt.Errorf("invalid tor bridge line")
		}
		line("Bridge", br)
	}
	return b.String(), nil
}

// torQuote renders a torrc string value; quoted values accept C escapes, so
// Windows paths with spaces and backslashes survive.
func torQuote(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(v) + `"`
}
