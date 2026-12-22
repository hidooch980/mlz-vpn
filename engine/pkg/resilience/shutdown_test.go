package resilience

import (
	"strings"
	"testing"
)

func planIDs(mode Mode) []string {
	steps := ShutdownPlan(mode)
	ids := make([]string, len(steps))
	for i, s := range steps {
		ids[i] = s.ID
	}
	return ids
}

func TestShutdownPlanOrderPerMode(t *testing.T) {
	generic := []string{StepRealityStealth, StepCDNCleanIP, StepByeDPIChain,
		StepTorBridges, StepConjure, StepDNSTunnel, StepPsiphonWARP}
	for _, mode := range []Mode{ModeOpen, ModeUDPBlocked, ModeHeavyDPI, ModeUnknown, ""} {
		got := planIDs(mode)
		if strings.Join(got, ",") != strings.Join(generic, ",") {
			t.Fatalf("mode %q plan = %v, want %v", mode, got, generic)
		}
	}
	if got := planIDs(ModeWhitelist); got[0] != StepCDNCleanIP {
		t.Fatalf("whitelist must lead with CDN clean IP, got %v", got)
	}
	intranet := planIDs(ModeIntranet)
	if intranet[0] != StepDNSTunnel {
		t.Fatalf("intranet must try the DNS tunnel first, got %v", intranet)
	}
	// The DNS tunnel precedes the generic Psiphon/WARP fallback in every
	// severe mode.
	for _, mode := range []Mode{ModeWhitelist, ModeIntranet} {
		ids := planIDs(mode)
		dns, fb := -1, -1
		for i, id := range ids {
			if id == StepDNSTunnel {
				dns = i
			}
			if id == StepPsiphonWARP {
				fb = i
			}
		}
		if dns < 0 || fb < 0 || dns > fb {
			t.Fatalf("mode %s: DNS tunnel (%d) must precede generic fallback (%d)", mode, dns, fb)
		}
	}
}

func TestShutdownPlanStepsAreHonestAndComplete(t *testing.T) {
	for _, mode := range []Mode{ModeOpen, ModeUDPBlocked, ModeHeavyDPI, ModeWhitelist, ModeIntranet, ModeUnknown} {
		steps := ShutdownPlan(mode)
		if len(steps) != 7 {
			t.Fatalf("mode %s: %d steps, want 7", mode, len(steps))
		}
		seen := map[string]bool{}
		for _, s := range steps {
			if s.ID == "" || s.TitleFA == "" || s.DetailFA == "" || s.RequirementFA == "" {
				t.Fatalf("mode %s: incomplete step %+v", mode, s)
			}
			if seen[s.ID] {
				t.Fatalf("mode %s: duplicate step %s", mode, s.ID)
			}
			seen[s.ID] = true
			// Sidecar steps must declare their binary requirement; the
			// in-core steps must not invent one.
			switch s.ID {
			case StepByeDPIChain, StepTorBridges, StepConjure, StepDNSTunnel, StepPsiphonWARP:
				if !s.RequiresBinary || !s.RequiresServer {
					t.Fatalf("step %s must declare binary+server requirement: %+v", s.ID, s)
				}
				if !strings.Contains(s.RequirementFA, "adapter-ready") {
					t.Fatalf("step %s requirement must be labelled adapter-ready: %q", s.ID, s.RequirementFA)
				}
			case StepRealityStealth, StepCDNCleanIP:
				if s.RequiresBinary || !s.RequiresServer {
					t.Fatalf("step %s runs in-core but needs a feed server: %+v", s.ID, s)
				}
			}
		}
	}
	// Fresh slice per call: mutating one plan must not affect the next.
	a := ShutdownPlan(ModeIntranet)
	a[0].TitleFA = "mutated"
	if ShutdownPlan(ModeIntranet)[0].TitleFA == "mutated" {
		t.Fatal("ShutdownPlan must return a fresh slice")
	}
}

func TestShutdownPlanFA(t *testing.T) {
	fa := ShutdownPlanFA(ModeIntranet)
	for _, want := range []string{"تونل DNS", "adapter-ready", "فقط تونل DNS شانس واقعی دارد"} {
		if !strings.Contains(fa, want) {
			t.Fatalf("intranet plan FA missing %q:\n%s", want, fa)
		}
	}
	// Numbered in plan order: DNS tunnel is step 1 in intranet.
	if !strings.Contains(fa, "\n1. تونل DNS") {
		t.Fatalf("intranet plan must number the DNS tunnel first:\n%s", fa)
	}
	wl := ShutdownPlanFA(ModeWhitelist)
	if !strings.Contains(wl, "\n1. سرور پشت CDN") {
		t.Fatalf("whitelist plan must number CDN clean IP first:\n%s", wl)
	}
}
