package fanin

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestGaoriPollReplacesCurrentWithTypedEmpty(t *testing.T) {
	_, schema := contracts.GaoriReadBinding("runs list")
	reg := contracts.ReadRegistration{Tool: domain.ToolGaori, ID: "runs list", Profile: contracts.ProfileGaori, Remote: true,
		Schemas: []string{schema},
		Errors:  []contracts.ErrorEntry{{Code: "config_not_found", ActionClass: contracts.ActionEmpty, ExitCode: new(2), Retryable: new(false)}}}
	body := fmt.Appendf(nil, `{"schema":%q,"tool_version":"v1","source":{"revision":"r"},"data":{"runs":[]}}`, schema)
	current, err := contracts.DecodeRead(reg, contracts.ReadInput{Body: body, ExitCode: new(0)})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := contracts.DecodeRead(reg, contracts.ReadInput{
		Body: []byte(`{"schema":"gaori.error/v1","tool_version":"v1","error":{"code":"config_not_found","retryable":false}}`), ExitCode: new(2),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, emptyAt := range []string{"probe", "snapshot"} {
		t.Run(emptyAt, func(t *testing.T) {
			gitFixture := podwayTestSource(t)
			source := Source{Key: Key{Tool: domain.ToolGaori, Stream: "runs list", Resource: gitFixture.Resource},
				Mode: "poll", CLIRead: "runs list", DataKey: "gaori.runs", Remote: true,
				Gaori: &GaoriSource{Target: gitFixture.Podway.Target}}
			var reads []int
			source.Gaori.Read = func(_ context.Context, p clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
				reads = append(reads, p.Limit)
				if emptyAt == "probe" || p.Limit == 0 {
					return empty, nil
				}
				return current, nil
			}
			b := New(nil, nil)
			defer b.Close()
			node := &worker{source: source}
			state := b.tool(source.Tool)
			key := source.snapshotKey()
			for _, configured := range []bool{false, true} {
				node.marker = ""
				reads = nil
				if configured {
					b.emit(t.Context(), node, "snapshot", Observation{
						Read: &current, Marker: "revision:older", gaoriState: "current", observedAt: time.Unix(1, 0),
					}, false)
				}
				if err := b.pollGaori(t.Context(), node); err != nil {
					t.Fatal(err)
				}
				sub := Subscription{broker: b, ctx: t.Context(), viewer: Viewer{Origin: Remote}}
				frame, ok := sub.project(state.snapshots[key])
				if !ok || frame.State != "empty" || frame.WorktreeRef != gitFixture.Podway.Ref || frame.ObservedAt == nil || frame.Data != nil {
					t.Fatalf("configured=%v: %+v", configured, frame)
				}
				if reads[0] != 1 || (len(reads) == 2) != (emptyAt == "snapshot") {
					t.Fatalf("unexpected reads: %v", reads)
				}
			}
		})
	}
}
