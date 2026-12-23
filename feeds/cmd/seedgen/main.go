// Command seedgen refreshes the embedded bootstrap seeds
// (engine/pkg/subscription/seeds.go) from the current signed feed.
// Release builds run it before compiling so the installer never ships
// stale seeds: if the feed is older than -max-age it refuses and the
// release keeps the previous seeds with a loud warning instead.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// feedPublicKey is the pinned client feed key (public, not a secret).
const feedPublicKey = "6ZcGl3tK1+MmN/ix3C14i//iC8kyBWt7vagvP7NfWm8="

type feedNode struct {
	ID        string  `json:"id"`
	Engine    string  `json:"engine"`
	Protocol  string  `json:"protocol"`
	Region    string  `json:"region"`
	Weight    float64 `json:"weight"`
	ConfigURI string  `json:"config_uri"`
}

type feed struct {
	GeneratedAt time.Time  `json:"generated_at"`
	Nodes       []feedNode `json:"nodes"`
}

// pickSeeds chooses up to n diverse sing-box nodes: round-robin across
// protocols, unique host, highest weight first inside each protocol.
func pickSeeds(nodes []feedNode, n int) []feedNode {
	byProto := map[string][]feedNode{}
	var protos []string
	for _, nd := range nodes {
		if nd.Engine != "" && nd.Engine != "sing-box" {
			continue
		}
		// Seeds must keep TLS verification on (seeds_test enforces it).
		low := strings.ToLower(nd.ConfigURI)
		if strings.Contains(low, "allowinsecure=1") || strings.Contains(low, "insecure=1") ||
			strings.Contains(low, "skip-cert-verify") || strings.Contains(low, "security=none") {
			continue
		}
		if _, ok := byProto[nd.Protocol]; !ok {
			protos = append(protos, nd.Protocol)
		}
		byProto[nd.Protocol] = append(byProto[nd.Protocol], nd)
	}
	sort.Strings(protos)
	for _, p := range protos {
		sort.SliceStable(byProto[p], func(i, j int) bool { return byProto[p][i].Weight > byProto[p][j].Weight })
	}
	seenHost := map[string]bool{}
	var out []feedNode
	for len(out) < n {
		progressed := false
		for _, p := range protos {
			if len(out) >= n {
				break
			}
			for len(byProto[p]) > 0 {
				nd := byProto[p][0]
				byProto[p] = byProto[p][1:]
				host := nd.ConfigURI
				if u, err := url.Parse(nd.ConfigURI); err == nil && u.Host != "" {
					host = u.Hostname()
				}
				if seenHost[host] {
					continue
				}
				seenHost[host] = true
				out = append(out, nd)
				progressed = true
				break
			}
		}
		if !progressed {
			break
		}
	}
	return out
}

func render(seeds []feedNode, generated time.Time) string {
	var b strings.Builder
	b.WriteString("package subscription\n\n")
	b.WriteString("// Bootstrap seeds: refreshed automatically at release time by\n")
	b.WriteString("// feeds/cmd/seedgen from the same-day signed feed, so the installer\n")
	b.WriteString("// never ships stale seeds. SeedsExpireAt is the honest freshness\n")
	b.WriteString("// bound shown in diagnostics; a verified feed replaces them.\n")
	b.WriteString("const (\n")
	fmt.Fprintf(&b, "\tSeedsGeneratedAt = %q\n", generated.UTC().Format("2006-01-02"))
	fmt.Fprintf(&b, "\tSeedsExpireAt    = %q\n", generated.UTC().AddDate(0, 0, 30).Format("2006-01-02"))
	b.WriteString(")\n\n")
	b.WriteString("// EmbeddedSeeds returns the bootstrap pool used when no signed feed has\n")
	b.WriteString("// been fetched yet, and merged in when the feed is stale.\n")
	b.WriteString("func EmbeddedSeeds() []model.FeedNode {\n\treturn []model.FeedNode{\n")
	for _, s := range seeds {
		fmt.Fprintf(&b, "\t\t{ID: %q, Engine: \"sing-box\", Protocol: %q, Region: %q, ConfigURI: %q},\n",
			"seed-"+s.ID, s.Protocol, s.Region, s.ConfigURI)
	}
	b.WriteString("\t}\n}\n")
	return b.String()
}

func main() {
	feedPath := flag.String("feed", "feed.v1.json", "signed feed path")
	outPath := flag.String("out", "../engine/pkg/subscription/seeds.go", "seeds.go output path")
	maxAge := flag.Duration("max-age", 24*time.Hour, "refuse feeds older than this")
	count := flag.Int("count", 13, "number of seeds")
	flag.Parse()

	raw, err := os.ReadFile(*feedPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "seedgen:", err)
		os.Exit(1)
	}
	var f feed
	if err := json.Unmarshal(raw, &f); err != nil {
		fmt.Fprintln(os.Stderr, "seedgen:", err)
		os.Exit(1)
	}
	// Seeds are trusted by the client, so the feed signature is verified
	// with the same pinned public key the client uses (wave 2.8.0).
	var payload model.FeedPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		fmt.Fprintln(os.Stderr, "seedgen:", err)
		os.Exit(1)
	}
	if err := subscription.VerifyFeedSignature(feedPublicKey, &payload); err != nil {
		fmt.Fprintln(os.Stderr, "seedgen: feed signature verification failed:", err)
		os.Exit(2)
	}
	if f.GeneratedAt.After(time.Now().Add(10 * time.Minute)) {
		fmt.Fprintln(os.Stderr, "seedgen: feed generated_at is in the future; keeping previous seeds")
		os.Exit(2)
	}
	if age := time.Since(f.GeneratedAt); age > *maxAge {
		fmt.Fprintf(os.Stderr, "seedgen: feed is %s old (max %s); keeping previous seeds\n", age.Round(time.Minute), *maxAge)
		os.Exit(2)
	}
	seeds := pickSeeds(f.Nodes, *count)
	if len(seeds) < 3 {
		fmt.Fprintf(os.Stderr, "seedgen: only %d usable seeds in feed; keeping previous seeds\n", len(seeds))
		os.Exit(2)
	}
	// seeds.go needs the model import; render() writes the body, add import.
	body := render(seeds, f.GeneratedAt)
	body = strings.Replace(body, "package subscription\n",
		"package subscription\n\nimport \"github.com/mlz-vpn/mlz-vpn/engine/pkg/model\"\n", 1)
	if err := os.WriteFile(*outPath, []byte(body), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "seedgen:", err)
		os.Exit(1)
	}
	fmt.Printf("seedgen: wrote %d seeds from feed generated %s\n", len(seeds), f.GeneratedAt.UTC().Format(time.RFC3339))
}
