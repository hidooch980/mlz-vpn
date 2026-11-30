package resilience

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Probes abstracts the cheap network probes used for classification so unit
// tests can fake every censorship regime deterministically.
type Probes interface {
	// TCP returns true when a TCP connection to addr succeeds.
	TCP(ctx context.Context, addr string) bool
	// TLS returns true when a TLS handshake with sni completes on addr.
	TLS(ctx context.Context, addr, sni string) bool
	// UDPDNS returns true when a foreign UDP/53 resolver answers.
	UDPDNS(ctx context.Context) bool
	// QUIC returns true when a QUIC endpoint answers a version-negotiation probe.
	QUIC(ctx context.Context, addr string) bool
	// DNSPoisoned reports whether the system resolver hijacks a filtered name.
	DNSPoisoned(ctx context.Context) (poisoned bool, checked bool)
	// Domestic returns true when a domestic Iranian host answers.
	Domestic(ctx context.Context) bool
}

// Endpoint pairs a literal IP:port with the SNI used for the TLS probe. Literal
// IPs avoid depending on the (often poisoned) local resolver.
type Endpoint struct {
	Addr string
	SNI  string
}

// Default probe targets. Foreign endpoints are public DoH anycast IPs (not
// CDN-fronted), so they fail in whitelist mode while CDN edges still work.
var (
	DefaultForeign = []Endpoint{
		{Addr: "8.8.8.8:443", SNI: "dns.google"},
		{Addr: "9.9.9.9:443", SNI: "dns.quad9.net"},
		{Addr: "94.140.14.14:443", SNI: "dns.adguard-dns.com"},
	}
	// Same Google anycast IP with a filtered SNI: a reset here while the
	// innocuous SNI above completes is the SNI-DPI signature.
	DefaultBlockedSNI = Endpoint{Addr: "8.8.8.8:443", SNI: "www.youtube.com"}
	DefaultCloudflare = []Endpoint{
		{Addr: "104.16.132.229:443", SNI: "www.cloudflare.com"},
		{Addr: "1.1.1.1:443", SNI: "one.one.one.one"},
	}
	DefaultFastly = []Endpoint{
		{Addr: "151.101.1.140:443", SNI: "www.fastly.com"},
		{Addr: "146.75.0.0:443", SNI: "www.fastly.com"},
	}
	DefaultQUIC = "1.1.1.1:443"
)

// Detector runs all probes concurrently with a hard deadline.
type Detector struct {
	Probes     Probes
	Foreign    []Endpoint
	BlockedSNI Endpoint
	Cloudflare []Endpoint
	Fastly     []Endpoint
	QUICAddr   string
	Timeout    time.Duration
	Now        func() time.Time
}

// NewDetector returns a detector wired to live probes and default endpoints.
func NewDetector(p Probes) *Detector {
	if p == nil {
		p = NewLiveProbes()
	}
	return &Detector{
		Probes:     p,
		Foreign:    DefaultForeign,
		BlockedSNI: DefaultBlockedSNI,
		Cloudflare: DefaultCloudflare,
		Fastly:     DefaultFastly,
		QUICAddr:   DefaultQUIC,
		Timeout:    7 * time.Second,
		Now:        time.Now,
	}
}

// Detect probes the network and classifies it. It never blocks longer than Timeout.
func (d *Detector) Detect(ctx context.Context) Result {
	timeout := d.Timeout
	if timeout <= 0 {
		timeout = 7 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var (
		mu sync.Mutex
		wg sync.WaitGroup
		s  Signals
	)
	run := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}
	s.ForeignTCPTotal = len(d.Foreign)
	s.ForeignTLSTotal = len(d.Foreign)
	for _, ep := range d.Foreign {
		ep := ep
		run(func() {
			tcp := d.Probes.TCP(ctx, ep.Addr)
			tlsOK := tcp && d.Probes.TLS(ctx, ep.Addr, ep.SNI)
			mu.Lock()
			if tcp {
				s.ForeignTCPOK++
			}
			if tlsOK {
				s.ForeignTLSOK++
			}
			mu.Unlock()
		})
	}
	if d.BlockedSNI.Addr != "" {
		run(func() {
			ok := d.Probes.TLS(ctx, d.BlockedSNI.Addr, d.BlockedSNI.SNI)
			mu.Lock()
			s.BlockedSNITried, s.BlockedSNIOK = true, ok
			mu.Unlock()
		})
	}
	anyTLS := func(eps []Endpoint, set func(bool)) {
		run(func() {
			ok := false
			for _, ep := range eps {
				if d.Probes.TLS(ctx, ep.Addr, ep.SNI) {
					ok = true
					break
				}
			}
			mu.Lock()
			set(ok)
			mu.Unlock()
		})
	}
	anyTLS(d.Cloudflare, func(ok bool) { s.CloudflareOK = ok })
	anyTLS(d.Fastly, func(ok bool) { s.FastlyOK = ok })
	run(func() {
		ok := d.Probes.UDPDNS(ctx)
		mu.Lock()
		s.UDPDNSOK = ok
		mu.Unlock()
	})
	if d.QUICAddr != "" {
		run(func() {
			ok := d.Probes.QUIC(ctx, d.QUICAddr)
			mu.Lock()
			s.QUICOK = ok
			mu.Unlock()
		})
	}
	run(func() {
		p, c := d.Probes.DNSPoisoned(ctx)
		mu.Lock()
		s.DNSPoisoned, s.DNSChecked = p, c
		mu.Unlock()
	})
	run(func() {
		ok := d.Probes.Domestic(ctx)
		mu.Lock()
		s.DomesticOK = ok
		mu.Unlock()
	})
	wg.Wait()

	r := Classify(s)
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	r.DetectedAt = now()
	return r
}

// LiveProbes performs real network probes. UDP-DNS, DNS-poisoning and domestic
// checks are delegated to the existing diagnostics prober when supplied so the
// engine keeps a single implementation of those heuristics.
type LiveProbes struct {
	DialTimeout time.Duration
	// Optional delegates (wired to diagnostics.LiveProber by the orchestrator).
	UDPDelegate      func(ctx context.Context) bool
	PoisonDelegate   func(ctx context.Context) (bool, error)
	DomesticDelegate func(ctx context.Context) bool
}

// NewLiveProbes returns probes with conservative timeouts.
func NewLiveProbes() *LiveProbes {
	return &LiveProbes{DialTimeout: 3 * time.Second}
}

func (l *LiveProbes) dialer() *net.Dialer {
	t := l.DialTimeout
	if t <= 0 {
		t = 3 * time.Second
	}
	return &net.Dialer{Timeout: t}
}

func (l *LiveProbes) TCP(ctx context.Context, addr string) bool {
	c, err := l.dialer().DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func (l *LiveProbes) TLS(ctx context.Context, addr, sni string) bool {
	return tlsHandshake(ctx, l.dialer(), addr, sni) == nil
}

// tlsHandshake completes a ClientHello/ServerHello exchange. Certificates are
// not verified: this is a reachability signal only and no data is sent.
func tlsHandshake(ctx context.Context, d *net.Dialer, addr, sni string) error {
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer raw.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	} else {
		_ = raw.SetDeadline(time.Now().Add(4 * time.Second))
	}
	c := tls.Client(raw, &tls.Config{ServerName: sni, InsecureSkipVerify: true, NextProtos: []string{"h2", "http/1.1"}}) //nolint:gosec // reachability probe only
	return c.HandshakeContext(ctx)
}

func (l *LiveProbes) UDPDNS(ctx context.Context) bool {
	if l.UDPDelegate != nil {
		return l.UDPDelegate(ctx)
	}
	return udpDNSProbe(ctx, "1.1.1.1:53")
}

func udpDNSProbe(ctx context.Context, addr string) bool {
	c, err := (&net.Dialer{Timeout: 2500 * time.Millisecond}).DialContext(ctx, "udp", addr)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	q := []byte{0x4d, 0x4c, 0x01, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0,
		7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 3, 'c', 'o', 'm', 0, 0, 1, 0, 1}
	if _, err := c.Write(q); err != nil {
		return false
	}
	buf := make([]byte, 512)
	n, err := c.Read(buf)
	return err == nil && n >= 12
}

// QUIC sends a 1200-byte long-header packet with a reserved version
// (0x?a?a?a?a). RFC 9000 servers answer with a Version Negotiation packet,
// which proves UDP/443 round-trips without implementing a QUIC handshake.
func (l *LiveProbes) QUIC(ctx context.Context, addr string) bool {
	c, err := (&net.Dialer{Timeout: 2500 * time.Millisecond}).DialContext(ctx, "udp", addr)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2500 * time.Millisecond))
	pkt := BuildQUICVersionProbe()
	if _, err := c.Write(pkt); err != nil {
		return false
	}
	buf := make([]byte, 1500)
	n, err := c.Read(buf)
	return err == nil && IsQUICVersionNegotiation(buf[:n])
}

// BuildQUICVersionProbe returns a padded Initial-shaped packet with a
// greasing version so servers reply with Version Negotiation.
func BuildQUICVersionProbe() []byte {
	pkt := make([]byte, 1200)
	pkt[0] = 0xc0 // long header, fixed bit
	copy(pkt[1:5], []byte{0x1a, 0x2a, 0x3a, 0x4a})
	pkt[5] = 8 // DCID length
	_, _ = rand.Read(pkt[6:14])
	pkt[14] = 8 // SCID length
	_, _ = rand.Read(pkt[15:23])
	return pkt
}

// IsQUICVersionNegotiation reports whether b is a QUIC Version Negotiation packet.
func IsQUICVersionNegotiation(b []byte) bool {
	return len(b) >= 7 && b[0]&0x80 != 0 && b[1] == 0 && b[2] == 0 && b[3] == 0 && b[4] == 0
}

func (l *LiveProbes) DNSPoisoned(ctx context.Context) (bool, bool) {
	if l.PoisonDelegate != nil {
		p, err := l.PoisonDelegate(ctx)
		return p && err == nil, err == nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, "www.youtube.com")
	if err != nil {
		return false, false
	}
	for _, ip := range ips {
		if ip.IP.IsPrivate() || strings.HasPrefix(ip.IP.String(), "10.10.34.") {
			return true, true
		}
	}
	return false, true
}

func (l *LiveProbes) Domestic(ctx context.Context) bool {
	if l.DomesticDelegate != nil {
		return l.DomesticDelegate(ctx)
	}
	client := &http.Client{Timeout: 4 * time.Second}
	for _, u := range []string{"https://www.aparat.com", "https://dns.shecan.ir"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
		if err != nil {
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		resp.Body.Close()
		if resp.StatusCode < 500 {
			return true
		}
	}
	return false
}
