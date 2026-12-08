//go:build unix

package clirunner

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/test/acceptance/gaebokchifixture"
)

func TestGaebokchiV011Contract(t *testing.T) {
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
			f := gaebokchifixture.New(t, tc.scenario)
			if tc.exit == 143 {
				f.Registration.CLI.DeadlineMillis = 1500
			}
			tool, err := New().Register(t.Context(), f.Registration)
			if err != nil || len(f.Calls(t)) != 0 {
				t.Fatalf("identity probe: %v, provider calls %v", err, f.Calls(t))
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
			calls := f.Calls(t)
			slices.Sort(calls)
			if !slices.Equal(calls, []string{"codex", "grok"}) {
				t.Fatalf("provider calls = %v", calls)
			}
			var bare map[string]json.RawMessage
			if err := json.Unmarshal(native.stdout, &bare); err != nil || len(bare) != 1 || bare["results"] == nil {
				t.Fatalf("native document is not bare results: %q (%v)", native.stdout, err)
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
					Period      *string
					ResetAt     *string `json:"reset_at"`
				}
			}
			if err := json.Unmarshal(dto, &usage); err != nil || len(usage.Results) != 2 {
				t.Fatalf("usage projection %s: %v", dto, err)
			}
			codex, grok := usage.Results[0], usage.Results[1]
			if codex.Provider != "codex" || grok.Provider != "grok" || codex.Period != nil || grok.Period != nil ||
				codex.ResetAt != nil || grok.ResetAt != nil {
				t.Fatalf("unexpected providers or reporting window: %s", dto)
			}
			switch tc.exit {
			case 0:
				if codex.Status != "ok" || codex.UsedPercent == nil || *codex.UsedPercent != 37 ||
					grok.Status != "ok" || grok.UsedPercent == nil || *grok.UsedPercent != 33 {
					t.Fatalf("complete usage: %s", dto)
				}
			case 1:
				if codex.Status == "ok" || codex.UsedPercent != nil || grok.Status != "not_measured" || grok.UsedPercent != nil {
					t.Fatalf("incomplete usage: %s", dto)
				}
			case 143:
				if decoded.result.KeepSnapshot() || codex.Status != "cancelled" || codex.UsedPercent != nil ||
					grok.Status != "ok" || grok.UsedPercent == nil || *grok.UsedPercent != 33 {
					t.Fatalf("deadline discarded the grace document: %s", dto)
				}
			}
		})
	}
}
