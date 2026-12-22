// Command feedgen aggregates public proxy sources, deduplicates nodes,
// signs feed.v1.json with Ed25519, and outputs the signed feed bundle.
//
// Two-stage use (recommended for CI, keeps the key away from untrusted input):
//
//	feedgen -test -report-only -selected-out selected.json ...   # no key
//	MLZ_FEED_PRIVKEY=... feedgen -sign-selected selected.json -out feed.v1.json
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/parser"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subtest"
)

type canonicalFeed struct {
	Schema      string           `json:"schema"`
	Sequence    int64            `json:"sequence"`
	GeneratedAt time.Time        `json:"generated_at"`
	TTLSeconds  int              `json:"ttl_seconds"`
	Mirrors     []string         `json:"mirrors,omitempty"`
	Nodes       []model.FeedNode `json:"nodes"`
}

// BuildAndSignFeed normalizes parsed nodes and optionally signs the canonical JSON with Ed25519.
func BuildAndSignFeed(nodes []model.Node, privKey ed25519.PrivateKey, now time.Time) model.FeedPayload {
	feedNodes := make([]model.FeedNode, 0, len(nodes))
	for i, n := range nodes {
		weight := n.Weight
		if weight <= 0 || weight > 1 {
			weight = 0.85
		}
		feedNodes = append(feedNodes, model.FeedNode{
			ID:        fmt.Sprintf("node-%03d", i+1),
			Engine:    n.Engine,
			Protocol:  n.Protocol,
			Region:    n.Region,
			Tags:      n.Tags,
			Weight:    weight,
			ConfigURI: n.RawURI,
			Dedicated: n.Dedicated,
		})
	}

	canon := canonicalFeed{
		Schema:      "mlz.feed.v1",
		Sequence:    now.UTC().Unix(),
		GeneratedAt: now.UTC(),
		TTLSeconds:  300,
		Mirrors: []string{
			"https://cdn.jsdelivr.net/gh/hidooch980/mlz-vpn@main/feeds/feed.v1.json",
			"https://raw.githubusercontent.com/hidooch980/mlz-vpn/main/feeds/feed.v1.json",
		},
		Nodes: feedNodes,
	}

	var sigB64 string
	if len(privKey) == ed25519.PrivateKeySize {
		rawCanon, _ := json.Marshal(canon)
		sigB64 = base64.StdEncoding.EncodeToString(ed25519.Sign(privKey, rawCanon))
	}

	return model.FeedPayload{
		Schema:      canon.Schema,
		Sequence:    canon.Sequence,
		GeneratedAt: canon.GeneratedAt,
		TTLSeconds:  canon.TTLSeconds,
		Mirrors:     canon.Mirrors,
		Nodes:       canon.Nodes,
		Signature:   sigB64,
	}
}

// maxFeedNodes caps the published feed size.
const maxFeedNodes = 120

// appendUniqueVerifiedNodes applies the same publish policy used by the tested
// pipeline, then appends unique endpoints without exceeding limit. It returns
// how many nodes the policy removed.
func appendUniqueVerifiedNodes(dst []model.Node, seen map[string]struct{}, nodes []model.Node, limit int) ([]model.Node, int) {
	prepared, st := subtest.Prepare(nodes, 0)
	dropped := st.Insecure + st.IRDomain + st.NoTLS + st.SameIdent + st.WeakCrypto + st.PrivateHost + st.SameHost + st.Unsupported
	for _, n := range prepared {
		if len(dst) >= limit {
			break
		}
		key := subtest.EndpointKey(n)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		dst = append(dst, n)
	}
	return dst, dropped
}

// loadFeedPrivateKey reads MLZ_FEED_PRIVKEY and exits on anything but a valid
// Ed25519 private key. Never publish an unsigned feed: clients reject it
// (fail closed) and a missing CI secret must surface as a failed job, not a
// dead feed.
func loadFeedPrivateKey() ed25519.PrivateKey {
	privB64 := strings.TrimSpace(os.Getenv("MLZ_FEED_PRIVKEY"))
	if privB64 == "" {
		fmt.Fprintf(os.Stderr, "MLZ_FEED_PRIVKEY is required\n")
		os.Exit(1)
	}
	raw, err := base64.StdEncoding.DecodeString(privB64)
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		fmt.Fprintf(os.Stderr, "invalid MLZ_FEED_PRIVKEY\n")
		os.Exit(1)
	}
	return ed25519.PrivateKey(raw)
}

// readSelectedNodes loads the output of a -report-only -selected-out run.
// Every RawURI is parsed again and the complete publish policy is re-applied,
// so a tampered artifact cannot smuggle a clear-text, .ir, insecure, unsupported
// or overrepresented-operator node past the signer. A mismatch is rejected
// instead of silently changing what the test job selected.
func readSelectedNodes(path string, minNodes int) ([]model.Node, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var nodes []model.Node
	if err := json.Unmarshal(raw, &nodes); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	reparsed := make([]model.Node, 0, len(nodes))
	for _, n := range nodes {
		re, err := parser.ParseURI(n.RawURI)
		if err != nil {
			return nil, fmt.Errorf("selected node %q has an unparsable URI: %w", n.Name, err)
		}
		// Preserve measurements produced by the no-secret test job. Security-
		// relevant protocol/address/params come only from the reparsed URI.
		re.Name = n.Name
		re.Region = n.Region
		re.Engine = n.Engine
		re.Tags = append([]string(nil), n.Tags...)
		re.Weight = n.Weight
		reparsed = append(reparsed, re)
	}
	prepared, st := subtest.Prepare(reparsed, 0)
	if len(prepared) != len(reparsed) {
		return nil, fmt.Errorf("selected artifact violates publish policy (insecure=%d, ir_domain=%d, no_tls=%d, same_identity=%d, weak_crypto=%d, private_host=%d, same_host=%d, unsupported=%d, duplicates=%d)", st.Insecure, st.IRDomain, st.NoTLS, st.SameIdent, st.WeakCrypto, st.PrivateHost, st.SameHost, st.Unsupported, st.Duplicates)
	}
	if len(prepared) < minNodes {
		return nil, fmt.Errorf("only %d selected nodes; refusing to sign (min %d)", len(prepared), minNodes)
	}
	return prepared, nil
}

func main() {
	sourcesFlag := flag.String("sources", "", "comma-separated URLs of upstream open-source proxy lists")
	outPath := flag.String("out", "feed.v1.json", "output signed feed path")
	signSelected := flag.String("sign-selected", "", "sign the nodes written by a previous -report-only -selected-out run; nothing is fetched or executed")
	signMin := flag.Int("sign-min-nodes", 3, "with -sign-selected: refuse to sign fewer nodes than this")
	dedicatedFile := flag.String("dedicated-file", "", "wave 2.0.0: owner-supplied file of MLZ dedicated server URIs (one per line, or a JSON array of URI strings); merged and marked dedicated at sign time only. Contains credentials: never commit it")
	var tc testedConfig
	registerTestedFlags(&tc)
	flag.Parse()

	// Stage 2 of the two-stage pipeline: the only mode that holds the key
	// while doing nothing else.
	if *signSelected != "" {
		nodes, err := readSelectedNodes(*signSelected, *signMin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "sign-selected: %v\n", err)
			os.Exit(1)
		}
		nodes = mergeDedicated(nodes, *dedicatedFile)
		writeFeed(nodes, loadFeedPrivateKey(), *outPath)
		return
	}

	// Stage 1: test with no key in the environment.
	if tc.enabled && tc.reportOnly {
		if _, err := runTested(tc, *sourcesFlag); err != nil {
			fmt.Fprintf(os.Stderr, "tested pipeline: %v\n", err)
			os.Exit(1)
		}
		return
	}

	// Wave 2.5.0: public sources (primary/strict/raw alike) may only enter
	// the feed through the tested pipeline. Scraping -sources and signing
	// them untested is refused; the legacy path below remains only for a
	// dedicated-only feed from the owner's own file.
	if strings.TrimSpace(*sourcesFlag) != "" && !tc.enabled {
		fmt.Fprintf(os.Stderr, "-sources without -test would publish untested public nodes; refusing (use -test -default-sources)\n")
		os.Exit(1)
	}

	privKey := loadFeedPrivateKey()

	if tc.enabled {
		nodes, err := runTested(tc, *sourcesFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tested pipeline: %v\n", err)
			os.Exit(1)
		}
		writeFeed(nodes, privKey, *outPath)
		return
	}

	var allNodes []model.Node
	seen := make(map[string]struct{})
	client := &http.Client{Timeout: 10 * time.Second}

	for _, src := range strings.Split(*sourcesFlag, ",") {
		src = strings.TrimSpace(src)
		if src == "" {
			continue
		}
		resp, err := client.Get(src)
		if err != nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				resp.Body.Close()
			}
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()

		var dropped int
		allNodes, dropped = appendUniqueVerifiedNodes(allNodes, seen, parser.ParseSubscriptionText(string(body)), maxFeedNodes)
		if dropped > 0 {
			fmt.Fprintf(os.Stderr, "dropped %d nodes that violate the feed publish policy from %s\n", dropped, src)
		}
	}

	allNodes = mergeDedicated(allNodes, *dedicatedFile)
	if len(allNodes) < 3 {
		// Keep the previously published signed feed instead of replacing a
		// working feed with an empty one when upstream sources are unreachable.
		fmt.Fprintf(os.Stderr, "only %d nodes scraped; refusing to publish\n", len(allNodes))
		os.Exit(1)
	}

	writeFeed(allNodes, privKey, *outPath)
}

// maxDedicatedNodes caps MLZ-operated entries so a bad file cannot flood
// the feed or crowd out the public pool.
const maxDedicatedNodes = 20

// loadDedicatedNodes parses the owner-supplied dedicated-server file:
// either one config URI per line (# comments allowed) or a JSON array of
// URI strings. Every entry must pass the same publish policy as public
// nodes (TLS, no .ir ingress, supported protocol); a violating entry is
// an error, never silently published or silently dropped. The file holds
// live credentials and must never be committed (docs/DEDICATED-SERVER-FA.md).
func loadDedicatedNodes(path string) ([]model.Node, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var uris []string
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(raw, &uris); err != nil {
			return nil, fmt.Errorf("parse dedicated file as JSON array: %w", err)
		}
	} else {
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			uris = append(uris, line)
		}
	}
	if len(uris) > maxDedicatedNodes {
		return nil, fmt.Errorf("dedicated file has %d entries, cap is %d", len(uris), maxDedicatedNodes)
	}
	nodes := make([]model.Node, 0, len(uris))
	for _, uri := range uris {
		n, err := parser.ParseURI(strings.TrimSpace(uri))
		if err != nil {
			return nil, fmt.Errorf("dedicated entry has an unparsable URI: %w", err)
		}
		n.Dedicated = true
		if n.Weight <= 0 || n.Weight > 1 {
			n.Weight = 0.95
		}
		nodes = append(nodes, n)
	}
	prepared, st := subtest.Prepare(nodes, 0)
	if len(prepared) != len(nodes) {
		return nil, fmt.Errorf("dedicated entries violate publish policy (insecure=%d, ir_domain=%d, no_tls=%d, same_identity=%d, weak_crypto=%d, private_host=%d, same_host=%d, unsupported=%d, duplicates=%d)",
			st.Insecure, st.IRDomain, st.NoTLS, st.SameIdent, st.WeakCrypto, st.PrivateHost, st.SameHost, st.Unsupported, st.Duplicates)
	}
	// Prepare may rebuild nodes; re-assert the dedicated mark.
	for i := range prepared {
		prepared[i].Dedicated = true
	}
	return prepared, nil
}

// mergeDedicated prepends dedicated nodes (they sort first in the feed and
// get the client-side ranking bonus). Empty path = no dedicated servers,
// which is today's honest state. A bad file fails the sign run loudly.
func mergeDedicated(nodes []model.Node, path string) []model.Node {
	if strings.TrimSpace(path) == "" {
		return nodes
	}
	dedicated, err := loadDedicatedNodes(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "dedicated-file: %v\n", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "merged %d dedicated MLZ server(s) into the feed\n", len(dedicated))
	return append(dedicated, nodes...)
}

func writeFeed(allNodes []model.Node, privKey ed25519.PrivateKey, outPath string) {
	final := BuildAndSignFeed(allNodes, privKey, time.Now().UTC())
	encoded, err := json.MarshalIndent(final, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal failed: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(outPath, encoded, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write failed: %v\n", err)
		os.Exit(1)
	}
}
