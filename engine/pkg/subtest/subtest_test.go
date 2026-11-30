package subtest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/parser"
)

const uuid = "11111111-1111-1111-1111-111111111111"

func mustParse(t *testing.T, raw string) model.Node {
	t.Helper()
	n, err := parser.ParseURI(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return n
}

func TestParseSubscriptionBase64AndPlain(t *testing.T) {
	plain := strings.Join([]string{
		"vless://" + uuid + "@a.example.com:443?security=reality&pbk=AbC-xYz_123&sid=Ab12&sni=www.apple.com&type=tcp#A",
		"trojan://pw@b.example.com:443?sni=b.example.com#B",
		"hysteria2://pw@c.example.com:8443?sni=c.example.com#C",
		"tuic://" + uuid + ":pw@d.example.com:443?congestion_control=bbr#D",
		"ss://YWVzLTI1Ni1nY206cHc@1.2.3.4:8388#E",
		"not a uri",
	}, "\n")
	for name, body := range map[string]string{
		"plain":  plain,
		"base64": base64.StdEncoding.EncodeToString([]byte(plain)),
	} {
		nodes := parser.ParseSubscriptionText(body)
		if len(nodes) != 5 {
			t.Fatalf("%s: want 5 nodes, got %d", name, len(nodes))
		}
	}
}

func TestParserPreservesCaseSensitiveValues(t *testing.T) {
	n := mustParse(t, "vless://"+uuid+"@a.example.com:443?Security=REALITY&pbk=AbC-xYz_123&sid=Ab12&serviceName=GrpcSvc&type=grpc&path=/MixedCase#A")
	if n.Params["pbk"] != "AbC-xYz_123" || n.Params["sid"] != "Ab12" || n.Params["path"] != "/MixedCase" {
		t.Fatalf("case-sensitive values altered: %+v", n.Params)
	}
	if n.Params["security"] != "reality" || n.Params["servicename"] != "GrpcSvc" {
		t.Fatalf("keys should be lowercased and enums normalized: %+v", n.Params)
	}
}

func TestDedupeByEndpoint(t *testing.T) {
	nodes := []model.Node{
		mustParse(t, "trojan://pw@A.example.com:443#one"),
		mustParse(t, "trojan://other@a.example.com:443?sni=x#two"), // same endpoint
		mustParse(t, "trojan://pw@a.example.com:8443#three"),       // other port
		mustParse(t, "vless://"+uuid+"@a.example.com:443#four"),    // other protocol
	}
	out, dups := Dedupe(nodes)
	if len(out) != 3 || dups != 1 || out[0].Name != "one" {
		t.Fatalf("dedupe: got %d nodes, %d dups, first %q", len(out), dups, out[0].Name)
	}
}

func TestInsecureFilter(t *testing.T) {
	cases := map[string]bool{
		"hysteria2://pw@a.example.com:443?insecure=1&sni=a":                   true,
		"vless://" + uuid + "@a.example.com:443?security=tls&allowInsecure=1": true,
		"trojan://pw@a.example.com:443?allowInsecure=true":                    true,
		"trojan://pw@a.example.com:443?skip-cert-verify=true":                 true,
		"hysteria2://pw@a.example.com:443?insecure=0&sni=a":                   false,
		"vless://" + uuid + "@a.example.com:443?security=reality&pbk=k&sni=a": false,
	}
	var nodes []model.Node
	for raw, want := range cases {
		n := mustParse(t, raw)
		if got := IsInsecureTLS(n); got != want {
			t.Errorf("IsInsecureTLS(%q) = %v, want %v", raw, got, want)
		}
		n.Port = 1000 + len(nodes) // distinct endpoints so dedupe keeps all
		nodes = append(nodes, n)
	}
	kept, st := Prepare(nodes, 0)
	if st.Insecure != 4 || len(kept) != 2 {
		t.Fatalf("Prepare kept %d, dropped %d insecure", len(kept), st.Insecure)
	}
}

func TestTransportClassification(t *testing.T) {
	cases := map[string]string{
		"vless://" + uuid + "@a.example.com:443?security=reality&pbk=k&type=tcp":       "reality",
		"vless://" + uuid + "@a.example.com:443?security=reality&pbk=k&type=xhttp":     "xhttp-reality",
		"vless://" + uuid + "@a.example.com:443?security=tls&type=xhttp":               "xhttp",
		"vless://" + uuid + "@a.example.com:443?security=tls&type=ws&host=cdn.example": "ws-tls",
		"vless://" + uuid + "@a.example.com:443?security=tls&type=grpc":                "grpc-tls",
		"vless://" + uuid + "@a.example.com:80?type=ws":                                "ws",
		"trojan://pw@a.example.com:443":                                                "tcp-tls",
		"hysteria2://pw@a.example.com:443":                                             "hysteria2",
		"ss://YWVzLTI1Ni1nY206cHc@1.2.3.4:8388":                                        "shadowsocks",
	}
	for raw, want := range cases {
		if got := Transport(mustParse(t, raw)); got != want {
			t.Errorf("Transport(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestPrepareCapKeepsEveryFamily(t *testing.T) {
	var nodes []model.Node
	for i := 0; i < 50; i++ {
		nodes = append(nodes, model.Node{Protocol: "vless", Address: "r.example", Port: 1000 + i, Params: map[string]string{"security": "reality"}})
	}
	nodes = append(nodes,
		model.Node{Protocol: "hysteria2", Address: "h.example", Port: 443},
		model.Node{Protocol: "shadowsocks", Address: "s.example", Port: 443},
	)
	kept, _ := Prepare(nodes, 6)
	fam := map[string]int{}
	for _, n := range kept {
		fam[Family(Transport(n))]++
	}
	if len(kept) != 6 || fam["udp"] != 1 || fam["other"] != 1 || fam["reality"] != 4 {
		t.Fatalf("cap should round-robin families, got %v", fam)
	}
}

func TestScoreOrdering(t *testing.T) {
	base := Result{OK: true, Attempts: 3, Successes: 3, DelayMS: 300, ThroughputKBps: 800}
	fast := base
	fast.DelayMS = 100
	flaky := base
	flaky.Successes = 2
	reality, ss := base, base
	reality.Transport, ss.Transport = "reality", "shadowsocks"
	if Score(fast) <= Score(base) {
		t.Error("lower latency must score higher")
	}
	if Score(flaky) >= Score(base) {
		t.Error("fewer successful attempts must score lower")
	}
	if Score(reality) <= Score(ss) {
		t.Error("Reality must outrank shadowsocks at equal measurements")
	}
	slow := base
	slow.ThroughputKBps = 20
	if Score(slow) >= Score(base) {
		t.Error("lower throughput must score lower")
	}
	if Score(Result{Attempts: 3}) != 0 {
		t.Error("zero successes must score 0")
	}
}

func res(cc, transport, ip string, score float64) Result {
	return Result{OK: true, Country: cc, Transport: transport, ExitIP: ip, Score: score, Endpoint: cc + transport + ip}
}

func TestSelectPerCountry(t *testing.T) {
	results := []Result{
		res("US", "reality", "1.0.0.1", 0.90),
		res("DE", "reality", "2.0.0.1", 0.95),
		res("DE", "reality", "2.0.0.2", 0.94),
		res("DE", "reality", "2.0.0.3", 0.93),
		res("DE", "shadowsocks", "2.0.0.4", 0.50), // only "other" family: must be kept
		res("DE", "hysteria2", "2.0.0.5", 0.60),   // only "udp" family: must be kept
		res("DE", "reality", "2.0.0.1", 0.92),     // same exit IP as the best (2 allowed)
		res("DE", "reality", "2.0.0.1", 0.91),     // third on one exit IP: dropped
		res("IR", "reality", "5.0.0.1", 0.99),     // Iranian exit: excluded
		res("ZZ", "reality", "9.0.0.1", 0.10),
		res("ZZ", "reality", "9.0.0.2", 0.20),
		res("YY", "reality", "8.0.0.1", 0.30),
		{OK: false, Country: "DE", Transport: "reality", Score: 1},
	}
	out := SelectPerCountry(results, 4)
	var order []string
	perCC := map[string][]Result{}
	for _, r := range out {
		if len(order) == 0 || order[len(order)-1] != r.Country {
			order = append(order, r.Country)
		}
		perCC[r.Country] = append(perCC[r.Country], r)
	}
	if got := strings.Join(order, ","); got != "DE,US,ZZ,YY" {
		t.Fatalf("country order = %s (preferred first, then by count)", got)
	}
	de := perCC["DE"]
	if len(de) != 4 {
		t.Fatalf("DE should keep 4, got %d", len(de))
	}
	fams := map[string]bool{}
	ipCount := map[string]int{}
	for i, r := range de {
		fams[Family(r.Transport)] = true
		ipCount[r.ExitIP]++
		if i > 0 && de[i-1].Score < r.Score {
			t.Fatal("country list must be sorted best first")
		}
	}
	if !fams["udp"] || !fams["other"] || !fams["reality"] {
		t.Fatalf("DE must keep a spread of transports, got %v", fams)
	}
	for ip, c := range ipCount {
		if c > MaxPerExitIP {
			t.Fatalf("exit IP %s used %d times", ip, c)
		}
	}
	if _, ok := perCC["IR"]; ok {
		t.Fatal("Iranian exits must be excluded")
	}
}

func TestParseTrace(t *testing.T) {
	ip, loc, err := ParseTrace(strings.NewReader("fl=1\nip=203.0.113.9\nts=1\nloc=de\ncolo=FRA\n"))
	if err != nil || ip != "203.0.113.9" || loc != "DE" {
		t.Fatalf("got %q %q %v", ip, loc, err)
	}
	if _, _, err := ParseTrace(strings.NewReader("ip=203.0.113.9\nloc=XX\n")); err == nil {
		t.Fatal("unknown location must be rejected")
	}
}

func TestRenameURI(t *testing.T) {
	got, err := RenameURI("trojan://pw@a.example.com:443?sni=a#%40SomeChannel", DisplayName("DE", 1, "tcp-tls"))
	if err != nil {
		t.Fatal(err)
	}
	n := mustParse(t, got)
	if n.Name != "🇩🇪 DE-01 tcp-tls" {
		t.Fatalf("renamed name = %q", n.Name)
	}
	if n.Params["sni"] != "a" || n.Params["password"] != "pw" {
		t.Fatalf("rename must not touch params: %+v", n.Params)
	}
	raw, _ := json.Marshal(map[string]any{"v": "2", "ps": "@ad", "add": "v.example.com", "port": "443", "id": uuid, "net": "ws", "tls": "tls"})
	vm, err := RenameURI("vmess://"+base64.StdEncoding.EncodeToString(raw), "🇳🇱 NL-02 ws-tls")
	if err != nil {
		t.Fatal(err)
	}
	vn := mustParse(t, vm)
	if vn.Name != "🇳🇱 NL-02 ws-tls" || vn.Address != "v.example.com" || vn.Params["uuid"] != uuid {
		t.Fatalf("vmess rename broke the node: %+v", vn)
	}
}

// A SOCKS5 server that accepts the handshake and then never answers must
// not hold a server's test beyond the configured budget.
func TestTestOneEnforcesBudget(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				buf := make([]byte, 64)
				_, _ = c.Read(buf)
				_, _ = c.Write([]byte{5, 0}) // no auth, then hang forever
				time.Sleep(time.Minute)
				c.Close()
			}(c)
		}
	}()
	cfg := Config{Budget: 600 * time.Millisecond}.withDefaults()
	r := Result{Attempts: cfg.Attempts}
	start := time.Now()
	testOne(context.Background(), cfg, ln.Addr().(*net.TCPAddr).Port, &r)
	if elapsed := time.Since(start); elapsed > cfg.Budget+400*time.Millisecond {
		t.Fatalf("test took %v, budget %v", elapsed, cfg.Budget)
	}
	if r.OK {
		t.Fatal("hung server must fail")
	}
}

func TestRunWithoutCoreBinaryFailsClosed(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	n := model.Node{Protocol: "trojan", Address: "127.0.0.1", Port: port, Params: map[string]string{"password": "pw"}}
	results, st := Run(context.Background(), Config{SingBoxBin: "", Budget: time.Second}, []model.Node{n})
	if st.Passed != 0 || results[0].OK || results[0].Stage != "core" {
		t.Fatalf("missing core must fail closed: %+v %+v", st, results[0])
	}
}
