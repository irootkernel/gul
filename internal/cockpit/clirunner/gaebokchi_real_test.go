//go:build unix

package clirunner

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/test/acceptance/gaebokchifixture"
)

func TestGaebokchiV011Incompatible(t *testing.T) {
	f := gaebokchifixture.New(t, gaebokchifixture.Complete)
	if _, err := New().Register(t.Context(), f.Registration); !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("pre-EPIC-016 gaebokchi-v0.1.1 must be rejected as incompatible, got %v", err)
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Fatalf("incompatible v0.1.1 probe invoked providers: %v", calls)
	}
}

func TestGaebokchiEPIC016Contract(t *testing.T) {
	for _, tc := range []struct {
		name     string
		scenario gaebokchifixture.Scenario
		exit     int
	}{
		{"complete", gaebokchifixture.Complete, 0},
		{"incomplete", gaebokchifixture.Incomplete, 1},
		{"invalid config", gaebokchifixture.InvalidConfig, 2},
		{"deadline with partial results", gaebokchifixture.SlowCodex, 143},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DOLGORAE_ACTOR_TOKEN", "must-not-reach-provider")
			t.Setenv("AQUARIUM_CONTEXT", "must-not-reach-provider")
			f := gaebokchifixture.NewEPIC016(t, tc.scenario)
			if tc.exit == 143 {
				f.Registration.CLI.DeadlineMillis = 1500
			}
			tool, err := New().Register(t.Context(), f.Registration)
			if err != nil || len(f.Calls(t)) != 0 {
				t.Fatalf("EPIC-016 handshake: %v, provider calls %v", err, f.Calls(t))
			}
			call, err := tool.prepare(userRead("", Target{}))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), tool.deadline)
			defer cancel()
			native := tool.execute(ctx, call)
			if native.exit != tc.exit || (tc.exit == 143) != errors.Is(native.interruption, context.DeadlineExceeded) {
				t.Fatalf("exit=%d cause=%v process=%v stdout=%s stderr=%s", native.exit, native.interruption, native.err, native.stdout, native.stderr)
			}
			decoded := tool.decodeRead(call, native)
			if decoded.err != nil {
				t.Fatal(decoded.err)
			}
			if tc.exit == 2 {
				failure, failed := decoded.result.Failure()
				if !failed || failure.Code != "USAGE_QUERY_FAILED" || failure.Class != contracts.ActionOperatorRepair ||
					failure.Retryable || len(native.stdout) != 0 || len(f.Calls(t)) != 0 {
					t.Fatalf("invalid configuration: %+v stdout=%q calls=%v", failure, native.stdout, f.Calls(t))
				}
				return
			}
			for name, env := range f.ProviderEnvironments(t) {
				for _, entry := range env {
					if strings.HasPrefix(entry, "DOLGORAE_ACTOR_TOKEN=") || strings.HasPrefix(entry, "AQUARIUM_CONTEXT=") {
						t.Fatalf("provider %s received stripped env %q", name, entry)
					}
				}
			}
			calls := f.Calls(t)
			slices.Sort(calls)
			if !slices.Equal(calls, []string{"codex", "grok"}) {
				t.Fatalf("provider calls = %v", calls)
			}
			dto, err := contracts.ProjectCLIRead(decoded.result, true)
			if err != nil {
				t.Fatal(err)
			}
			var usage struct {
				Results []struct {
					Provider    string
					Status      string
					UsedPercent *float64 `json:"used_percent"`
					Period      *string  `json:"period"`
					ResetAt     *string  `json:"reset_at"`
				}
			}
			if err := json.Unmarshal(dto, &usage); err != nil || len(usage.Results) != 2 {
				t.Fatalf("usage projection %s: %v", dto, err)
			}
			codex, grok := usage.Results[0], usage.Results[1]
			if codex.Provider != "codex" || grok.Provider != "grok" {
				t.Fatalf("unexpected providers: %s", dto)
			}
			switch tc.exit {
			case 0:
				if codex.Status != "ok" || codex.UsedPercent == nil || *codex.UsedPercent != 37 ||
					codex.Period == nil || *codex.Period != "weekly" || codex.ResetAt == nil || *codex.ResetAt != "2026-09-26T08:36:14Z" ||
					grok.Status != "ok" || grok.UsedPercent == nil || *grok.UsedPercent != 33 ||
					grok.Period == nil || *grok.Period != "weekly" || grok.ResetAt == nil || *grok.ResetAt != "2026-09-26T15:52:30Z" {
					t.Fatalf("complete EPIC-016 usage: %s", dto)
				}
			case 1:
				if codex.Status == "ok" || codex.UsedPercent != nil || codex.ResetAt != nil ||
					grok.Status != "not_measured" || grok.UsedPercent != nil {
					t.Fatalf("incomplete EPIC-016 usage: %s", dto)
				}
			case 143:
				if decoded.result.KeepSnapshot() || codex.Status != "cancelled" || codex.UsedPercent != nil || codex.ResetAt != nil ||
					grok.Status != "ok" || grok.UsedPercent == nil || *grok.UsedPercent != 33 ||
					grok.Period == nil || *grok.Period != "weekly" || grok.ResetAt == nil || *grok.ResetAt != "2026-09-26T15:52:30Z" {
					t.Fatalf("deadline discarded the grace document: %s", dto)
				}
			}
		})
	}
}
