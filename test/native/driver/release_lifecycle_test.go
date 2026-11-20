package main

import (
	"runtime/debug"
	"testing"

	"github.com/rootkernel/gul/internal/gateway"
)

func TestReleaseLifecycleRefusesFaultBuildsAndOtherRuntimeTuples(t *testing.T) {
	for _, test := range []struct {
		tags string
		ok   bool
	}{
		{"release", true},
		{"", false},
		{"native_gate_b", false},
		{"release,native_gate_b", false},
		{"native_gate_b release", false},
		{"not_release", false},
	} {
		info := &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "-tags", Value: test.tags}}}
		if err := checkReleaseLifecycleBuild(info); (err == nil) != test.ok {
			t.Fatalf("build tags %q: %v", test.tags, err)
		}
	}
	images := map[string]image{
		"h3":        {SHA256: gateway.Codex169SHA256},
		"codex":     {SHA256: "739cda86e15d30a6e2b40cf8dcbbfb988aaf48b305b27065573bb8e9fd41d002"},
		"companion": {SHA256: "10feae2abe764bcf2273e241ace67aecc360eb8c28a82a2988bf1d8498a9bacf"},
	}
	if _, err := selectFunctionalCase(functionalRequestSchema, []string{releaseLifecycleCase}); err != nil {
		t.Fatal(err)
	}
	if _, err := functionalDevelopmentCandidate(releaseLifecycleCase, gateway.Codex169Candidate, gateway.Codex169Commit, images); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []string{"", gateway.FixedH3Candidate, gateway.CurrentQualificationCandidate, gateway.NativeSpecialistCandidate} {
		if _, err := functionalDevelopmentCandidate(releaseLifecycleCase, candidate, gateway.Codex169Commit, images); err == nil {
			t.Fatal("release lifecycle escaped its explicit tuple", candidate)
		}
	}
	for _, name := range []string{"h3", "codex", "companion"} {
		original := images[name]
		images[name] = image{SHA256: "wrong"}
		if _, err := functionalDevelopmentCandidate(releaseLifecycleCase, gateway.Codex169Candidate, gateway.Codex169Commit, images); err == nil {
			t.Fatal("mixed release lifecycle images admitted", name)
		}
		images[name] = original
	}
}
