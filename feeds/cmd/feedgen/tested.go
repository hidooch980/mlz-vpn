package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/parser"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subtest"
)

// testedConfig drives the "strong subscriptions" stage: collect public subs,
// test every server end to end through a real core under a hard per-server
// budget, geolocate the real exit, score, and keep the best per country.
type testedConfig struct {
	enabled       bool
	reportOnly    bool
	defaultSrcs   bool
	sourcesFile   string
	seedFeed      string
	singBox       string
	xray          string
	budget        time.Duration
	concurrency   int
	perCountry    int
	maxCandidates int
	maxNodes      int
	minNodes      int
	minDegraded   int
	allowDegraded bool
	reportPath    string
	selectedOut   string
}

// DegradedTag marks a feed published with fewer servers than -min-nodes.
// Clients may show it to the user; it never replaces the "verified" tag,
// because every published server still passed the full test.
const DegradedTag = "degraded"

func registerTestedFlags(tc *testedConfig) {
	flag.BoolVar(&tc.enabled, "test", false, "test every server end to end and publish only the best per exit country")
	flag.BoolVar(&tc.reportOnly, "report-only", false, "with -test: test and write artifacts without signing a feed (no key needed)")
	flag.BoolVar(&tc.defaultSrcs, "default-sources", false, "with -test: include the built-in list of public GitHub subscription sources")
	flag.StringVar(&tc.sourcesFile, "sources-file", "", "with -test: file with one source per line ('URL' or 'repo URL [license]')")
	flag.StringVar(&tc.seedFeed, "seed-feed", "", "with -test: re-test the servers of this existing feed file too")
	flag.StringVar(&tc.singBox, "singbox", envOr("SINGBOX_BIN", "sing-box"), "sing-box binary used for testing")
	flag.StringVar(&tc.xray, "xray", envOr("XRAY_BIN", "xray"), "Xray-core binary used for XHTTP testing")
	flag.DurationVar(&tc.budget, "budget", probe.ServerTestBudget, "hard per-server test budget (connect + 204 + geo + throughput)")
	flag.IntVar(&tc.concurrency, "concurrency", subtest.DefaultConcurrency, "servers tested in parallel")
	flag.IntVar(&tc.perCountry, "per-country", 8, "servers kept per exit country")
	flag.IntVar(&tc.maxCandidates, "max-candidates", 6000, "cap on servers tested per run (spread across transports)")
	flag.IntVar(&tc.maxNodes, "max-nodes", 200, "cap on servers published")
	flag.IntVar(&tc.minNodes, "min-nodes", 10, "below this many passed servers the feed is tagged degraded (or the run fails without -allow-degraded)")
	flag.IntVar(&tc.minDegraded, "min-degraded", 3, "with -allow-degraded: absolute floor; below it the run fails and the previous feed stays")
	flag.BoolVar(&tc.allowDegraded, "allow-degraded", false, "if fewer than -min-nodes servers pass, publish the ones that did with a \"degraded\" tag instead of failing")
	flag.StringVar(&tc.reportPath, "report", "", "write a JSON run report here")
	flag.StringVar(&tc.selectedOut, "selected-out", "", "write sanitized tested nodes as JSON for a separate signing job")
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

// testReport is the machine-readable summary of one tested run.
type testReport struct {
	GeneratedAt time.Time            `json:"generated_at"`
	BudgetMS    int64                `json:"budget_ms"`
	Collect     subtest.CollectStats `json:"collect"`
	SeedNodes   int                  `json:"seed_nodes"`
	Run         subtest.RunStats     `json:"run"`
	Failures    map[string]int       `json:"failures_by_stage"`
	Countries   []countrySummary     `json:"countries"`
	Selected    []subtest.Result     `json:"selected"`
	PassedByCC  map[string]int       `json:"passed_by_country"`
	Degraded    bool                 `json:"degraded"`
	// ByTransport counts "transport stage" outcomes (stage "ok" = passed)
	// and FailureSamples keeps a few error strings per transport, so a CI
	// run shows whether a whole transport is failing for a tester reason.
	ByTransport    map[string]int      `json:"by_transport"`
	FailureSamples map[string][]string `json:"failure_samples"`
}

type countrySummary struct {
	Country    string         `json:"country"`
	Passed     int            `json:"passed"`
	Kept       int            `json:"kept"`
	BestMS     int            `json:"best_delay_ms"`
	Transports map[string]int `json:"transports"`
}

func runTested(tc testedConfig, legacySources string) ([]model.Node, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()

	for _, bin := range []*string{&tc.singBox, &tc.xray} {
		if p, err := exec.LookPath(*bin); err == nil {
			*bin = p
		}
	}

	var sources []subtest.Source
	if tc.defaultSrcs {
		sources = append(sources, subtest.DefaultSources...)
	}
	sources = append(sources, subtest.ParseSourceList(legacySources)...)
	if tc.sourcesFile != "" {
		raw, err := os.ReadFile(tc.sourcesFile)
		if err != nil {
			return nil, err
		}
		sources = append(sources, subtest.ParseSourceList(string(raw))...)
	}

	var seed []model.Node
	if tc.seedFeed != "" {
		seed = readFeedNodes(tc.seedFeed)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	fetched, srcStats := subtest.Fetch(ctx, client, sources)
	// Seed (previous winners) first so dedupe keeps them and the
	// candidate cap never evicts them.
	all := append(append([]model.Node{}, seed...), fetched...)
	candidates, cst := subtest.Prepare(all, tc.maxCandidates)
	cst.Sources = srcStats

	results, rst := subtest.Run(ctx, subtest.Config{
		SingBoxBin:  tc.singBox,
		XrayBin:     tc.xray,
		Budget:      tc.budget,
		Concurrency: tc.concurrency,
	}, candidates)
	selected := subtest.SelectPerCountry(results, tc.perCountry)
	// Global share caps are shares of the published feed (2026-12-24
	// live feed: 90/126 VLESS because the cap was computed against
	// maxNodes=200), backfilled from the remaining passed pool so
	// enforcing them does not just shrink the feed.
	selected = subtest.CapAndFillFeed(selected, results, tc.maxNodes, tc.perCountry*2)

	degraded := len(selected) < tc.minNodes
	report := buildReport(tc, cst, len(seed), rst, results, selected)
	report.Degraded = degraded
	printSummary(os.Stdout, report)
	if tc.reportPath != "" {
		data, _ := json.MarshalIndent(report, "", "  ")
		if err := os.WriteFile(tc.reportPath, data, 0o644); err != nil {
			return nil, err
		}
	}
	if degraded {
		// Servers that just failed the test are never re-signed as verified.
		// Either publish the thin set honestly, or keep the previous file.
		if !tc.allowDegraded || len(selected) < tc.minDegraded {
			return nil, fmt.Errorf("only %d servers passed; refusing to publish (min %d, degraded floor %d)", len(selected), tc.minNodes, tc.minDegraded)
		}
		fmt.Fprintf(os.Stderr, "only %d servers passed (min %d); publishing them tagged %q\n", len(selected), tc.minNodes, DegradedTag)
	}
	nodes := FeedNodesFromResults(selected, degraded)
	if tc.selectedOut != "" {
		data, err := json.MarshalIndent(nodes, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("marshal selected nodes: %w", err)
		}
		if err := os.WriteFile(tc.selectedOut, data, 0o600); err != nil {
			return nil, fmt.Errorf("write selected nodes: %w", err)
		}
	}
	return nodes, nil
}

// FeedNodesFromResults turns selected results into feed nodes: region is the
// measured exit country, weight the score, tags the transport, and the
// display name is replaced with a clean "🇩🇪 DE-01 reality" label. The raw
// link is sanitized, because that is what the feed actually serializes.
func FeedNodesFromResults(selected []subtest.Result, degraded bool) []model.Node {
	nodes := make([]model.Node, 0, len(selected))
	idx := map[string]int{}
	for _, r := range selected {
		n := r.Node
		idx[r.Country]++
		name := subtest.DisplayName(r.Country, idx[r.Country], r.Transport)
		raw := subtest.SanitizeURI(n.RawURI)
		if renamed, err := subtest.RenameURI(raw, name); err == nil {
			raw = renamed
		}
		n.RawURI = raw
		n.Name = name
		n.Region = r.Country
		n.Weight = min(1, max(0.5, r.Score))
		n.Tags = []string{"verified", r.Transport}
		if degraded {
			n.Tags = append(n.Tags, DegradedTag)
		}
		nodes = append(nodes, n)
	}
	return nodes
}

func readFeedNodes(path string) []model.Node {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var feed model.FeedPayload
	if json.Unmarshal(raw, &feed) != nil {
		return nil
	}
	var out []model.Node
	for _, fn := range feed.Nodes {
		n, err := parser.ParseURI(fn.ConfigURI)
		if err != nil {
			continue
		}
		if fn.Region != "" {
			n.Region = fn.Region
		}
		if fn.Engine != "" {
			n.Engine = fn.Engine
		}
		n.Tags = fn.Tags
		n.Weight = fn.Weight
		out = append(out, n)
	}
	return out
}

func buildReport(tc testedConfig, cst subtest.CollectStats, seed int, rst subtest.RunStats, results, selected []subtest.Result) testReport {
	rep := testReport{
		GeneratedAt:    time.Now().UTC(),
		BudgetMS:       tc.budget.Milliseconds(),
		Collect:        cst,
		SeedNodes:      seed,
		Run:            rst,
		Failures:       map[string]int{},
		Selected:       selected,
		PassedByCC:     map[string]int{},
		ByTransport:    map[string]int{},
		FailureSamples: map[string][]string{},
	}
	for _, r := range results {
		stage := r.Stage
		if r.OK {
			stage = "ok"
		}
		rep.ByTransport[r.Transport+" "+stage]++
		if !r.OK && r.Stage != "predial" && len(rep.FailureSamples[r.Transport]) < 4 {
			rep.FailureSamples[r.Transport] = append(rep.FailureSamples[r.Transport], r.Stage+": "+r.Err)
		}
		if r.OK {
			rep.PassedByCC[r.Country]++
		} else if r.Stage != "" {
			rep.Failures[r.Stage]++
		}
	}
	byCC := map[string]*countrySummary{}
	order := []string{}
	for _, r := range selected {
		cs := byCC[r.Country]
		if cs == nil {
			cs = &countrySummary{Country: r.Country, Passed: rep.PassedByCC[r.Country], BestMS: r.DelayMS, Transports: map[string]int{}}
			byCC[r.Country] = cs
			order = append(order, r.Country)
		}
		cs.Kept++
		cs.Transports[r.Transport]++
		if r.DelayMS < cs.BestMS {
			cs.BestMS = r.DelayMS
		}
	}
	for _, cc := range order {
		rep.Countries = append(rep.Countries, *byCC[cc])
	}
	return rep
}

func printSummary(w io.Writer, rep testReport) {
	ok := 0
	for _, s := range rep.Collect.Sources {
		if s.OK {
			ok++
		}
	}
	fmt.Fprintf(w, "## Strong subscriptions run\n\n")
	if rep.Degraded {
		fmt.Fprintf(w, "> **Degraded:** fewer servers passed than the configured minimum.\n\n")
	}
	fmt.Fprintf(w, "- sources: %d ok / %d\n- parsed: %d, duplicates: %d, unsupported: %d\n",
		ok, len(rep.Collect.Sources), rep.Collect.Parsed, rep.Collect.Duplicates, rep.Collect.Unsupported)
	fmt.Fprintf(w, "- dropped: insecure TLS %d, .ir host/SNI %d, clear-text %d, same operator over cap %d, weak crypto %d, private/reserved host %d, same entry host over cap %d, same source over cap %d\n",
		rep.Collect.Insecure, rep.Collect.IRDomain, rep.Collect.NoTLS, rep.Collect.SameIdent, rep.Collect.WeakCrypto, rep.Collect.PrivateHost, rep.Collect.SameHost, rep.Collect.SameSource)
	fmt.Fprintf(w, "- seed (previous feed): %d, tested: %d, passed (<= %d ms budget): %d, elapsed: %s\n",
		rep.SeedNodes, rep.Run.Tested, rep.BudgetMS, rep.Run.Passed, rep.Run.Elapsed.Round(time.Second))
	stages := make([]string, 0, len(rep.Failures))
	for s := range rep.Failures {
		stages = append(stages, s)
	}
	sort.Strings(stages)
	for _, s := range stages {
		fmt.Fprintf(w, "  - failed at %s: %d\n", s, rep.Failures[s])
	}
	fmt.Fprintf(w, "\n| country | passed | kept | best ms | transports |\n|---|---|---|---|---|\n")
	for _, c := range rep.Countries {
		ts := make([]string, 0, len(c.Transports))
		for t, n := range c.Transports {
			ts = append(ts, fmt.Sprintf("%s×%d", t, n))
		}
		sort.Strings(ts)
		fmt.Fprintf(w, "| %s %s | %d | %d | %d | %s |\n", subtest.FlagEmoji(c.Country), c.Country, c.Passed, c.Kept, c.BestMS, strings.Join(ts, ", "))
	}
}
