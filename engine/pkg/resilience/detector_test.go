package resilience

import (
	"context"
	"testing"
	"time"
)

// fakeProbes simulates a censorship regime: which addr|sni pairs complete.
type fakeProbes struct {
	tcp      map[string]bool
	tls      map[string]bool
	udp      bool
	quic     bool
	poisoned bool
	domestic bool
}

func (f fakeProbes) TCP(_ context.Context, addr string) bool { return f.tcp[addr] }
func (f fakeProbes) TLS(_ context.Context, addr, sni string) bool {
	return f.tls[addr+"|"+sni]
}
func (f fakeProbes) UDPDNS(context.Context) bool              { return f.udp }
func (f fakeProbes) QUIC(context.Context, string) bool        { return f.quic }
func (f fakeProbes) DNSPoisoned(context.Context) (bool, bool) { return f.poisoned, true }
func (f fakeProbes) Domestic(context.Context) bool            { return f.domestic }

func allForeign(tlsOK bool) (map[string]bool, map[string]bool) {
	tcp, tls := map[string]bool{}, map[string]bool{}
	for _, ep := range DefaultForeign {
		tcp[ep.Addr] = true
		tls[ep.Addr+"|"+ep.SNI] = tlsOK
	}
	return tcp, tls
}

func withCDN(tls map[string]bool, cf, fastly bool) {
	tls[DefaultCloudflare[0].Addr+"|"+DefaultCloudflare[0].SNI] = cf
	tls[DefaultFastly[0].Addr+"|"+DefaultFastly[0].SNI] = fastly
}

func TestDetectorClassifiesEveryRegime(t *testing.T) {
	blocked := DefaultBlockedSNI.Addr + "|" + DefaultBlockedSNI.SNI

	openTCP, openTLS := allForeign(true)
	openTLS[blocked] = true
	withCDN(openTLS, true, true)

	udpTCP, udpTLS := allForeign(true)
	udpTLS[blocked] = true
	withCDN(udpTLS, true, true)

	dpiTCP, dpiTLS := allForeign(true)
	withCDN(dpiTLS, true, true) // blocked SNI is reset

	wlTLS := map[string]bool{}
	withCDN(wlTLS, true, false)

	cases := []struct {
		name string
		p    fakeProbes
		want Mode
		udp  bool
		sni  bool
	}{
		{"open", fakeProbes{tcp: openTCP, tls: openTLS, udp: true, quic: true, domestic: true}, ModeOpen, false, false},
		{"udp blocked", fakeProbes{tcp: udpTCP, tls: udpTLS, domestic: true}, ModeUDPBlocked, true, false},
		{"quic only still counts as udp ok", fakeProbes{tcp: udpTCP, tls: udpTLS, quic: true, domestic: true}, ModeOpen, false, false},
		{"heavy dpi via sni", fakeProbes{tcp: dpiTCP, tls: dpiTLS, udp: true, domestic: true}, ModeHeavyDPI, false, true},
		{"heavy dpi via poisoned dns", fakeProbes{tcp: openTCP, tls: openTLS, udp: true, poisoned: true, domestic: true}, ModeHeavyDPI, false, false},
		{"heavy dpi + udp blocked", fakeProbes{tcp: dpiTCP, tls: dpiTLS, domestic: true}, ModeHeavyDPI, true, true},
		{"whitelist", fakeProbes{tcp: map[string]bool{}, tls: wlTLS, domestic: true}, ModeWhitelist, true, false},
		{"intranet", fakeProbes{tcp: map[string]bool{}, tls: map[string]bool{}, domestic: true}, ModeIntranet, true, false},
		{"offline", fakeProbes{tcp: map[string]bool{}, tls: map[string]bool{}}, ModeUnknown, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := NewDetector(c.p)
			d.Now = func() time.Time { return time.Unix(100, 0) }
			r := d.Detect(context.Background())
			if r.Mode != c.want {
				t.Fatalf("mode = %s, want %s (signals %+v)", r.Mode, c.want, r.Signals)
			}
			if r.UDPBlocked != c.udp || r.SNIFiltering != c.sni {
				t.Fatalf("udp=%v sni=%v, want %v %v", r.UDPBlocked, r.SNIFiltering, c.udp, c.sni)
			}
			if r.TitleFA == "" || r.AdviceFA == "" || r.DetectedAt.Unix() != 100 {
				t.Fatalf("missing description/time: %+v", r)
			}
		})
	}
}

func TestWhitelistNeedsMajorityForeignFailure(t *testing.T) {
	// One flaky foreign host must not flip a normal network into whitelist mode.
	tcp, tls := allForeign(true)
	tls[DefaultForeign[0].Addr+"|"+DefaultForeign[0].SNI] = false
	withCDN(tls, true, true)
	tls[DefaultBlockedSNI.Addr+"|"+DefaultBlockedSNI.SNI] = true
	r := NewDetector(fakeProbes{tcp: tcp, tls: tls, udp: true}).Detect(context.Background())
	if r.Mode != ModeOpen {
		t.Fatalf("mode = %s", r.Mode)
	}
}

func TestIntranetAdviceMentionsSatellite(t *testing.T) {
	r := Classify(Signals{DomesticOK: true, ForeignTLSTotal: 3, ForeignTCPTotal: 3})
	if r.Mode != ModeIntranet || r.AdviceFA != IntranetMessageFA {
		t.Fatalf("unexpected: %+v", r)
	}
	if !containsAll(IntranetMessageFA, "ماهواره", "Starlink", "تونل DNS") {
		t.Fatal("intranet message must list what might still work")
	}
}

func TestQUICVersionNegotiationParsing(t *testing.T) {
	p := BuildQUICVersionProbe()
	if len(p) != 1200 || p[0]&0x80 == 0 {
		t.Fatal("probe must be a padded long-header packet")
	}
	if IsQUICVersionNegotiation(p) {
		t.Fatal("our probe is not a VN packet")
	}
	vn := []byte{0x80, 0, 0, 0, 0, 8, 1, 2, 3, 4, 5, 6, 7, 8, 0, 0, 0, 0, 1}
	if !IsQUICVersionNegotiation(vn) {
		t.Fatal("VN packet not recognised")
	}
}

func TestModeEscalation(t *testing.T) {
	if ModeOpen.Escalate() != ModeHeavyDPI || ModeHeavyDPI.Escalate() != ModeWhitelist || ModeWhitelist.Escalate() != ModeWhitelist {
		t.Fatal("escalation chain broken")
	}
	if !ModeWhitelist.NeedsCleanIPs() || !ModeHeavyDPI.NeedsCleanIPs() || ModeOpen.NeedsCleanIPs() {
		t.Fatal("NeedsCleanIPs wrong")
	}
}

func containsAll(s string, subs ...string) bool {
	for _, x := range subs {
		found := false
		for i := 0; i+len(x) <= len(s); i++ {
			if s[i:i+len(x)] == x {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
