package fanin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func gaoriTestSource(t *testing.T) Source {
	t.Helper()
	gitFixture := podwayTestSource(t)
	return Source{Key: Key{Tool: domain.ToolGaori, Stream: "runs list", Resource: gitFixture.Resource},
		Mode: "poll", CLIRead: "runs list", DataKey: "gaori.runs", Remote: true,
		Gaori: &GaoriSource{Target: gitFixture.Podway.Target}}
}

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
			source := gaoriTestSource(t)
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
				if !ok || frame.State != "empty" || string(frame.WorktreeRef) != source.Resource || frame.ObservedAt == nil || frame.Data != nil {
					t.Fatalf("configured=%v: %+v", configured, frame)
				}
				if reads[0] != 1 || (len(reads) == 2) != (emptyAt == "snapshot") {
					t.Fatalf("unexpected reads: %v", reads)
				}
			}
		})
	}
}

func TestGaoriPollFailureSnapshotAndRecovery(t *testing.T) {
	_, schema := contracts.GaoriReadBinding("runs list")
	reg := contracts.ReadRegistration{Tool: domain.ToolGaori, ID: "runs list", Profile: contracts.ProfileGaori, Remote: true,
		Schemas: []string{schema},
		Errors: []contracts.ErrorEntry{
			{Code: "BUSY", ActionClass: contracts.ActionRetry, ExitCode: new(2), Retryable: new(true)},
			{Code: "TARGET", ActionClass: contracts.ActionTargetIncompatible, ExitCode: new(2), Retryable: new(false)},
		}}
	decode := func(body string, exit int) contracts.ReadResult {
		t.Helper()
		read, err := contracts.DecodeRead(reg, contracts.ReadInput{Body: []byte(body), ExitCode: &exit})
		if err != nil {
			t.Fatal(err)
		}
		return read
	}
	const list = `{"schema":%q,"tool_version":"v1","source":{"revision":%q},"data":{"runs":[]}}`
	current := decode(fmt.Sprintf(list, schema, "r"), 0)
	changed := decode(fmt.Sprintf(list, schema, "next"), 0)
	busy := decode(`{"schema":"gaori.error/v1","tool_version":"v1","error":{"code":"BUSY","retryable":true}}`, 2)
	incompatible := decode(`{"schema":"gaori.error/v1","tool_version":"v1","error":{"code":"TARGET","retryable":false}}`, 2)
	for _, tc := range []struct {
		state string
		read  contracts.ReadResult
		err   error
	}{
		{state: "target_missing", err: clirunner.ErrTarget},
		{state: "target_incompatible", read: incompatible, err: pollFailure("TARGET")},
		{state: "stale", read: busy, err: pollFailure("BUSY")},
	} {
		for _, failureAt := range []int{1, 0} {
			t.Run(fmt.Sprintf("%s/limit=%d", tc.state, failureAt), func(t *testing.T) {
				source := gaoriTestSource(t)
				var reads []int
				source.Gaori.Read = func(_ context.Context, p clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
					reads = append(reads, p.Limit)
					if p.Limit != failureAt {
						return changed, nil
					}
					if errors.Is(tc.err, clirunner.ErrTarget) {
						root := source.Gaori.Target.Root
						if err := os.Rename(filepath.Join(root, ".git"), filepath.Join(root, "retired-git")); err != nil {
							t.Fatal(err)
						}
						return contracts.ReadResult{}, tc.err
					}
					return tc.read, nil
				}
				b := New(nil, nil)
				defer b.Close()
				node := &worker{source: source}
				oldTime := time.Unix(1, 0)
				b.emit(t.Context(), node, "snapshot", Observation{
					Read: &current, Marker: "revision:r", gaoriState: "current", observedAt: oldTime,
				}, false)
				if err := b.pollGaori(t.Context(), node); !errors.Is(err, tc.err) {
					t.Fatalf("poll = %v, want %v", err, tc.err)
				}
				wantReads := []int{1}
				if failureAt == 0 {
					wantReads = append(wantReads, 0)
				}
				if !slices.Equal(reads, wantReads) {
					t.Fatalf("unexpected reads: %v", reads)
				}
				state, key := b.tool(source.Tool), source.snapshotKey()
				item := state.snapshots[key]
				var wantRead *contracts.ReadResult
				if tc.state == "stale" {
					wantRead = &current
				}
				if item.value.Read != wantRead || item.value.Marker != "" || node.marker != "" {
					t.Fatalf("failure retained wrong read or marker: %+v, marker %q", item.value, node.marker)
				}
				sub := Subscription{broker: b, ctx: t.Context(), viewer: Viewer{Origin: Remote}}
				frame, ok := sub.project(item)
				if !ok || frame.State != tc.state || string(frame.WorktreeRef) != source.Resource ||
					frame.ObservedAt == nil || (frame.Data != nil) != (wantRead != nil) {
					t.Fatalf("failure snapshot: %+v", frame)
				}
				if tc.state != "stale" {
					if !frame.ObservedAt.After(oldTime) {
						t.Fatalf("target failure time = %v, want after %v", frame.ObservedAt, oldTime)
					}
					return
				}
				if !frame.ObservedAt.Equal(oldTime) {
					t.Fatalf("stale time = %v, want cached time %v", frame.ObservedAt, oldTime)
				}

				reads = nil
				source.Gaori.Read = func(_ context.Context, p clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
					reads = append(reads, p.Limit)
					return current, nil
				}
				if err := b.pollGaori(t.Context(), node); err != nil {
					t.Fatal(err)
				}
				recovered := state.snapshots[key]
				frame, ok = sub.project(recovered)
				if !slices.Equal(reads, []int{1, 0}) || !ok || frame.State != "current" ||
					frame.ObservedAt == nil || !frame.ObservedAt.After(oldTime) || frame.Data == nil ||
					recovered.seq <= item.seq || node.marker != "revision:r" {
					t.Fatalf("same-revision recovery: %+v, reads %v, marker %q", frame, reads, node.marker)
				}
			})
		}
	}
}

func TestGaoriReconnectSeedsOnlyValidCursorBaselines(t *testing.T) {
	source := gaoriTestSource(t)
	_, schema := contracts.GaoriReadBinding("runs list")
	body := fmt.Appendf(nil, `{"schema":%q,"tool_version":"v1","source":{"revision":"r"},"data":{"runs":[]}}`, schema)
	current, err := contracts.DecodeRead(contracts.ReadRegistration{Tool: source.Tool, ID: source.CLIRead,
		Profile: contracts.ProfileGaori, Remote: true, Schemas: []string{schema}}, contracts.ReadInput{Body: body, ExitCode: new(0)})
	if err != nil {
		t.Fatal(err)
	}
	source.Gaori.Read = func(context.Context, clirunner.ReadParams, func(context.Context) bool) (contracts.ReadResult, error) {
		return current, nil
	}
	synctest.Test(t, func(t *testing.T) {
		b := fixtureBroker(source)
		defer b.Close()
		viewer := Viewer{Origin: Remote, PrincipalRef: "owner", Tool: domain.ToolGaori}
		first := subscribe(t, b, viewer, Visible, "")
		original := nextFrame(t, first, "snapshot")
		if original.Cursor == "" || original.ObservedAt == nil {
			t.Fatalf("initial snapshot: %+v", original)
		}
		valid := subscribe(t, b, viewer, Visible, original.Cursor)
		baseline := nextFrame(t, valid, "snapshot")
		if baseline.Cursor != "" || baseline.WorktreeRef != original.WorktreeRef || baseline.State != "current" ||
			baseline.ObservedAt == nil || !baseline.ObservedAt.Equal(*original.ObservedAt) || baseline.Data == nil {
			t.Fatalf("cached baseline: %+v", baseline)
		}

		b.mu.Lock()
		for _, installed := range first.sources {
			item := b.tool(source.Tool).snapshots[installed.snapshotKey()]
			for range replayLimit + 1 {
				b.publish(item)
			}
		}
		b.mu.Unlock()
		expired := subscribe(t, b, viewer, Visible, original.Cursor)
		if frame := nextFrame(t, expired, "resync"); frame.Tool != domain.ToolGaori || frame.Cursor != "" || frame.Data != nil {
			t.Fatalf("expired cursor: %+v", frame)
		}
		b.mu.Lock()
		baselineCount := len(expired.baselines)
		b.mu.Unlock()
		if baselineCount != 0 {
			t.Fatalf("expired cursor seeded %d cached baselines", baselineCount)
		}
	})
}

func TestGaoriReconnectAfterResyncReplaysUpdateAndSeedsSibling(t *testing.T) {
	changed, sibling := gaoriTestSource(t), gaoriTestSource(t)
	hold := func(ctx context.Context, _ clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
		<-ctx.Done()
		return contracts.ReadResult{}, ctx.Err()
	}
	changed.Gaori.Read, sibling.Gaori.Read = hold, hold
	synctest.Test(t, func(t *testing.T) {
		b := fixtureBroker(changed, sibling)
		defer b.Close()
		viewer := Viewer{Origin: Remote, PrincipalRef: "owner", Tool: domain.ToolGaori}
		first := subscribe(t, b, viewer, Visible, "")

		observed := time.Unix(1, 0).UTC()
		var update entry
		b.mu.Lock()
		b.invalidate(domain.ToolGaori, nil, true)
		era := b.tool(domain.ToolGaori).resyncEpoch
		for _, source := range first.sources {
			item := entry{source: source, kind: "snapshot", era: era,
				value: Observation{gaoriState: "empty", observedAt: observed}}
			b.publish(item)
			if source.Resource == changed.Resource {
				update = item
			}
		}
		b.mu.Unlock()

		nextFrame(t, first, "resync")
		nextFrame(t, first, "snapshot")
		cursor := nextFrame(t, first, "snapshot").Cursor
		if cursor == "" {
			t.Fatal("post-resync snapshots did not supply a cursor")
		}
		update.value.gaoriState = "target_incompatible"
		update.value.observedAt = observed.Add(time.Second)
		b.mu.Lock()
		b.publish(update)
		b.mu.Unlock()

		reconnected := subscribe(t, b, viewer, Visible, cursor)
		replay := nextFrame(t, reconnected, "snapshot")
		baseline := nextFrame(t, reconnected, "snapshot")
		if string(replay.WorktreeRef) != changed.Resource || replay.State != "target_incompatible" ||
			replay.Cursor == "" || replay.Cursor == cursor ||
			string(baseline.WorktreeRef) != sibling.Resource || baseline.State != "empty" ||
			baseline.Cursor != "" || baseline.ObservedAt == nil || !baseline.ObservedAt.Equal(observed) {
			t.Fatalf("replay or sibling baseline: %+v %+v", replay, baseline)
		}
	})
}
