package router

import "testing"

func TestDefaultMatrixAndCrossModelVerifier(t *testing.T) {
	m := Default()
	want := map[string]string{
		"scout":    "gemini-4-carbon-low",
		"builder":  "claude-opus-5-5-medium",
		"planner":  "gemini-4-neon-high",
		"verifier": "gemini-4-neon-high", // builder is claude-* -> gemini verifier
	}
	for name, id := range want {
		r, ok := m.Get(name)
		if !ok || r.Primary.ID() != id {
			t.Errorf("%s = %s, want %s", name, r.Primary.ID(), id)
		}
	}
	if r, _ := m.Get("scout"); len(r.Chain()) != 2 || r.Chain()[1].ID() != "gemini-4-hydrogen-low" {
		t.Errorf("scout fallback chain wrong: %+v", r.Chain())
	}

	gem := FromConfig(map[string]string{"role.builder.model": "gemini-4-neon", "role.builder.effort": "high"})
	if v, _ := gem.Get("verifier"); v.Primary.ID() != "claude-opus-5-5-medium" {
		t.Errorf("gemini builder should get a claude verifier, got %s", v.Primary.ID())
	}
	pinned := FromConfig(map[string]string{"role.verifier.model": "gemini-4-carbon", "role.verifier.effort": "high"})
	if v, _ := pinned.Get("verifier"); v.Auto || v.Primary.ID() != "gemini-4-carbon-high" {
		t.Errorf("explicit verifier override ignored: %+v", v)
	}
}

func TestFromConfigFallbackParsingAndCandidates(t *testing.T) {
	m := FromConfig(map[string]string{
		"role.scout.fallback": "gemini-pro-orchestrator, claude-sonnet-5-5:low",
	})
	r, _ := m.Get("SCOUT")
	chain := r.Chain()
	if len(chain) != 3 || chain[1].ID() != "gemini-pro-orchestrator" || chain[2].ID() != "claude-sonnet-5-5-low" {
		t.Fatalf("parsed chain = %+v", chain)
	}
	avail := map[string]bool{"gemini-pro-orchestrator": true, "claude-sonnet-5-5-low": true}
	got := Candidates(chain, func(id string) bool { return avail[id] })
	if len(got) != 2 || got[0].Model != "gemini-pro-orchestrator" {
		t.Fatalf("failover candidates = %+v", got)
	}
	if len(Candidates(chain, nil)) != 3 {
		t.Fatalf("nil availability keeps the chain")
	}
	if _, ok := m.Get("nope"); ok {
		t.Fatalf("unknown role should not resolve")
	}
}
