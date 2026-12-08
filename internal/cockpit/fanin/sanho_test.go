package fanin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func sanhoTestSource(t *testing.T) Source {
	t.Helper()
	gitFixture := podwayTestSource(t)
	ref := anchors.Ref(gitFixture.Resource)
	return Source{
		Key:     Key{Tool: domain.ToolSanho, Stream: "status", Resource: gitFixture.Resource},
		Mode:    "poll",
		CLIRead: "status",
		DataKey: "sanho.status",
		Remote:  true,
		Sanho:   &SanhoSource{Ref: ref, Target: gitFixture.Podway.Target},
	}
}

func decodeSanhoStatus(t *testing.T, body string) contracts.ReadResult {
	t.Helper()
	reg := contracts.ReadRegistration{
		Tool: domain.ToolSanho, ID: "status", Profile: contracts.ProfileSanho, Remote: true,
		Schemas: []string{contracts.SanhoReadSchema("status")},
		Errors: []contracts.ErrorEntry{
			{Code: "not_in_workspace", ExitCode: new(1), ActionClass: contracts.ActionEmpty, Retryable: new(false)},
			{Code: "v1_workspace", ExitCode: new(1), ActionClass: contracts.ActionTargetIncompatible, Retryable: new(false)},
			{Code: "registry_lock_timeout", ExitCode: new(1), ActionClass: contracts.ActionRetry, Retryable: new(true)},
		},
	}
	res, err := contracts.DecodeRead(reg, contracts.ReadInput{Body: []byte(body), ExitCode: new(0)})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestSanhoPollCadenceFocusAndHiddenGating(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		focusedSource := sanhoTestSource(t)
		otherSource := sanhoTestSource(t)
		var focusedCalls, otherCalls atomic.Int32
		const statusBody = `{"project":"demo","canonical":{"head":"abc","empty":false,"fetched_ever":true,"data_age_seconds":5},"siblings":[],"siblings_status":{"known":true,"reason":null}}`
		focusedSource.Sanho.Read = func(_ context.Context, auth func(context.Context) bool) (contracts.ReadResult, error) {
			if !auth(t.Context()) {
				return contracts.ReadResult{}, clirunner.ErrDemand
			}
			focusedCalls.Add(1)
			return decodeSanhoStatus(t, statusBody), nil
		}
		otherSource.Sanho.Read = func(_ context.Context, auth func(context.Context) bool) (contracts.ReadResult, error) {
			if !auth(t.Context()) {
				return contracts.ReadResult{}, clirunner.ErrDemand
			}
			otherCalls.Add(1)
			return decodeSanhoStatus(t, statusBody), nil
		}
		b := fixtureBroker(focusedSource, otherSource)
		defer b.Close()

		viewer := Viewer{
			Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
			WorktreeRef:  focusedSource.Sanho.Ref,
			WorktreeRefs: []anchors.Ref{focusedSource.Sanho.Ref, otherSource.Sanho.Ref},
		}
		sub := subscribe(t, b, viewer, Focused, "")
		defer sub.Close()
		synctest.Wait()
		if focusedCalls.Load() != 1 || otherCalls.Load() != 1 {
			t.Fatalf("initial polls: focused=%d other=%d, want 1/1", focusedCalls.Load(), otherCalls.Load())
		}

		// After 15s: focused polls again, unfocused waits until 60s.
		time.Sleep(15 * time.Second)
		synctest.Wait()
		if focusedCalls.Load() != 2 || otherCalls.Load() != 1 {
			t.Fatalf("at 15s: focused=%d other=%d, want 2/1", focusedCalls.Load(), otherCalls.Load())
		}

		// After another 45s (60s total): focused polled at 0,15,30,45,60 (5); other polled at 0,60 (2).
		time.Sleep(45 * time.Second)
		synctest.Wait()
		if focusedCalls.Load() != 5 || otherCalls.Load() != 2 {
			t.Fatalf("at 60s: focused=%d other=%d, want 5/2", focusedCalls.Load(), otherCalls.Load())
		}

		// Window loses focus -> Visible (both poll at 60s).
		if !b.Focus(sub.ID, viewer, Visible) {
			t.Fatal("failed to transition focus to Visible")
		}
		synctest.Wait()
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if focusedCalls.Load() != 5 || otherCalls.Load() != 2 {
			t.Fatalf("at 90s (Visible): focused=%d other=%d, want 5/2", focusedCalls.Load(), otherCalls.Load())
		}
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if focusedCalls.Load() != 6 || otherCalls.Load() != 3 {
			t.Fatalf("at 120s (Visible): focused=%d other=%d, want 6/3", focusedCalls.Load(), otherCalls.Load())
		}

		// Tab hidden -> zero polls even after 5 minutes.
		if !b.Focus(sub.ID, viewer, Hidden) {
			t.Fatal("failed to transition focus to Hidden")
		}
		synctest.Wait()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if focusedCalls.Load() != 6 || otherCalls.Load() != 3 {
			t.Fatalf("while Hidden: focused=%d other=%d, want 6/3", focusedCalls.Load(), otherCalls.Load())
		}
	})
}

func TestSanhoPollMarkerDedupAndBackoffOnSiblingsAndLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := sanhoTestSource(t)
		responses := []string{
			// 1: initial healthy status
			`{"project":"demo","canonical":{"head":"abc","empty":false,"fetched_ever":true,"data_age_seconds":1},"siblings":[],"siblings_status":{"known":true,"reason":null}}`,
			// 2: only data_age_seconds changed -> deduplicated, no new frame!
			`{"project":"demo","canonical":{"head":"abc","empty":false,"fetched_ever":true,"data_age_seconds":16},"siblings":[],"siblings_status":{"known":true,"reason":null}}`,
			// 3: siblings_status degraded -> emits snapshot AND triggers 30s backoff!
			`{"project":"demo","canonical":{"head":"abc","empty":false,"fetched_ever":true,"data_age_seconds":31},"siblings":[],"siblings_status":{"known":false,"reason":"registry_unreadable"}}`,
			// 4: registry_lock_timeout error -> emits stale retaining previous snapshot AND backs off 60s!
			`{"error":{"code":"registry_lock_timeout","message":"locked"}}`,
			// 5: recovered via backup -> emits current snapshot AND resets backoff to 15s!
			`{"project":"demo","canonical":{"head":"abc","empty":false,"fetched_ever":true,"data_age_seconds":91},"siblings":[],"siblings_status":{"known":true,"reason":"registry_backup"}}`,
		}
		var calls atomic.Int32
		source.Sanho.Read = func(_ context.Context, auth func(context.Context) bool) (contracts.ReadResult, error) {
			if !auth(t.Context()) {
				return contracts.ReadResult{}, clirunner.ErrDemand
			}
			idx := int(calls.Add(1)) - 1
			if idx >= len(responses) {
				idx = len(responses) - 1
			}
			return decodeSanhoStatus(t, responses[idx]), nil
		}
		b := fixtureBroker(source)
		defer b.Close()

		viewer := Viewer{
			Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
			WorktreeRef: source.Sanho.Ref, WorktreeRefs: []anchors.Ref{source.Sanho.Ref},
		}
		sub := subscribe(t, b, viewer, Focused, "")
		defer sub.Close()
		synctest.Wait()

		// Initial snapshot (#1).
		f1 := nextFrame(t, sub, "snapshot")
		if f1.State != "current" || f1.WorktreeRef != source.Sanho.Ref || f1.ObservedAt == nil {
			t.Fatalf("frame 1: %+v", f1)
		}

		// At +15s: poll #2 runs (age-only change -> NO frame emitted).
		time.Sleep(15 * time.Second)
		synctest.Wait()
		if calls.Load() != 2 {
			t.Fatalf("calls at 15s = %d, want 2", calls.Load())
		}

		// At +30s: poll #3 runs (siblings_status.known=false -> frame emitted + 30s backoff).
		time.Sleep(15 * time.Second)
		synctest.Wait()
		if calls.Load() != 3 {
			t.Fatalf("calls at 30s = %d, want 3", calls.Load())
		}
		f3 := nextFrame(t, sub, "snapshot")
		ss, _ := f3.Data["siblings_status"].(map[string]any)
		if f3.State != "current" || ss["known"] != false || ss["reason"] != "registry_unreadable" {
			t.Fatalf("frame 3 (degraded siblings): %+v", f3)
		}

		// At +45s (15s after degraded): backoff holds -> still 3 calls!
		time.Sleep(15 * time.Second)
		synctest.Wait()
		if calls.Load() != 3 {
			t.Fatalf("expected backoff after siblings_status.known=false, calls=%d", calls.Load())
		}

		// At +60s (30s after degraded): poll #4 runs (registry_lock_timeout -> stale frame + 60s backoff).
		time.Sleep(15 * time.Second)
		synctest.Wait()
		if calls.Load() != 4 {
			t.Fatalf("calls at 60s = %d, want 4", calls.Load())
		}
		f4 := nextFrame(t, sub, "snapshot")
		if f4.State != "stale" || f4.Error == nil || f4.Error.Code != "registry_lock_timeout" || f4.Data == nil {
			t.Fatalf("frame 4 (lock timeout stale): %+v", f4)
		}

		// At +90s (30s after lock timeout): still backing off (needs 60s)!
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if calls.Load() != 4 {
			t.Fatalf("expected 60s backoff after registry_lock_timeout, calls=%d", calls.Load())
		}

		// At +120s (60s after lock timeout): poll #5 runs (recovered with registry_backup -> resets backoff to 15s).
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if calls.Load() != 5 {
			t.Fatalf("calls at 120s = %d, want 5", calls.Load())
		}
		f5 := nextFrame(t, sub, "snapshot")
		ss5, _ := f5.Data["siblings_status"].(map[string]any)
		if f5.State != "current" || ss5["known"] != true || ss5["reason"] != "registry_backup" {
			t.Fatalf("frame 5 (recovered): %+v", f5)
		}

		// At +135s (15s after recovery): backoff reset -> poll #6 runs!
		time.Sleep(15 * time.Second)
		synctest.Wait()
		if calls.Load() != 6 {
			t.Fatalf("expected backoff reset to 15s after recovery, calls=%d", calls.Load())
		}
	})
}

func TestSanhoPollStatesAndPrivacyAcrossLocalAndRemote(t *testing.T) {
	privateBody := `{"project":"demo","workspace_id":"demo:/Users/alice/secret","canonical":{"head":"abc","empty":false,"fetched_ever":true,"data_age_seconds":0,"publication_url":"https://secret.invalid/docs.git"},"siblings":[{"workspace_id":"demo:/Users/alice/sib","actor_email":"alice@secret.invalid","base_commit":"111"}],"siblings_status":{"known":false,"reason":"failed at /Users/alice/sanho/state.json"}}`
	for _, tc := range []struct {
		name      string
		body      string
		err       error
		wantState string
		wantCode  string
	}{
		{"current privacy scrubbed", privateBody, nil, "current", ""},
		{"empty not_in_workspace", `{"error":{"code":"not_in_workspace","message":"private"}}`, nil, "empty", ""},
		{"target_incompatible v1_workspace", `{"error":{"code":"v1_workspace","message":"private"}}`, nil, "target_incompatible", "v1_workspace"},
		{"target_missing ErrTarget", "", clirunner.ErrTarget, "target_missing", "target_missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := sanhoTestSource(t)
			source.Sanho.Read = func(context.Context, func(context.Context) bool) (contracts.ReadResult, error) {
				if tc.err != nil {
					if errors.Is(tc.err, clirunner.ErrTarget) {
						_ = os.Rename(filepath.Join(source.Sanho.Target.Root, ".git"), filepath.Join(source.Sanho.Target.Root, "gone-git"))
					}
					return contracts.ReadResult{}, tc.err
				}
				return decodeSanhoStatus(t, tc.body), nil
			}
			b := New(nil, nil)
			defer b.Close()
			node := &worker{source: source}
			_ = b.pollSanho(t.Context(), node)
			state := b.tool(domain.ToolSanho)
			cached := state.snapshots[source.snapshotKey()]
			for _, origin := range []Origin{Local, Remote} {
				sub := Subscription{broker: b, ctx: t.Context(), viewer: Viewer{Origin: origin}}
				frame, ok := sub.project(cached)
				if !ok || frame.State != tc.wantState || frame.WorktreeRef != source.Sanho.Ref || frame.ObservedAt == nil {
					t.Fatalf("%s frame: ok=%v %+v", origin, ok, frame)
				}
				if tc.wantCode != "" && (frame.Error == nil || frame.Error.Code != tc.wantCode) {
					t.Fatalf("%s error: %+v want %q", origin, frame.Error, tc.wantCode)
				}
				if tc.wantState == "current" {
					raw, _ := json.Marshal(frame.Data)
					text := string(raw)
					for _, leak := range []string{"workspace_id", "actor_email", "publication_url", "alice@secret.invalid", "/Users/alice"} {
						if strings.Contains(text, leak) {
							t.Fatalf("%s frame leaked %q: %s", origin, leak, text)
						}
					}
					if !strings.Contains(text, `"siblings_status"`) {
						t.Fatalf("%s frame omitted siblings_status: %s", origin, text)
					}
				}
			}
		})
	}
	_ = fmt.Sprintf // keep fmt available if needed
}

func TestSanhoCursorReconnectFreshSnapshotEvictsStaleBaseline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := sanhoTestSource(t)
		var reads atomic.Int32
		source.Sanho.Read = func(context.Context, func(context.Context) bool) (contracts.ReadResult, error) {
			if reads.Add(1) == 1 {
				return decodeSanhoStatus(t, `{"project":"demo","canonical":{"head":"old-head","empty":false,"fetched_ever":true,"data_age_seconds":1},"siblings":[],"siblings_status":{"known":true,"reason":null}}`), nil
			}
			return decodeSanhoStatus(t, `{"project":"demo","canonical":{"head":"new-head","empty":false,"fetched_ever":true,"data_age_seconds":1},"siblings":[],"siblings_status":{"known":true,"reason":null}}`), nil
		}
		b := fixtureBroker(source)
		defer b.Close()

		viewer := Viewer{
			Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
			WorktreeRef: source.Sanho.Ref, WorktreeRefs: []anchors.Ref{source.Sanho.Ref},
		}
		// Keep first open so the broker retains the cached "old-head" snapshot when reconnected subscribes.
		first := subscribe(t, b, viewer, Focused, "")
		defer first.Close()
		synctest.Wait()
		f1 := nextFrame(t, first, "snapshot")
		if f1.Cursor == "" {
			t.Fatalf("missing cursor on first Sanho snapshot: %+v", f1)
		}

		// Reconnect with the cursor of "old-head": seed() MUST place "old-head" in reconnected.baselines.
		reconnected := subscribe(t, b, viewer, Focused, f1.Cursor)
		defer reconnected.Close()
		b.mu.Lock()
		seededBaselines := len(reconnected.baselines)
		b.mu.Unlock()
		if seededBaselines != 1 {
			t.Fatalf("expected 1 cached baseline on cursor reconnect, got %d", seededBaselines)
		}

		// Wait for the next 15s poll to enqueue "new-head" BEFORE draining reconnected.Next().
		time.Sleep(15 * time.Second)
		synctest.Wait()
		if reads.Load() < 2 {
			t.Fatalf("expected second poll before drain, reads=%d", reads.Load())
		}

		// Enqueue of "new-head" must have evicted the stale "old-head" baseline.
		b.mu.Lock()
		remainingBaselines := len(reconnected.baselines)
		b.mu.Unlock()
		if remainingBaselines != 0 {
			t.Fatalf("stale Sanho baseline was not evicted on fresh snapshot enqueue: %d remaining", remainingBaselines)
		}
		f2 := nextFrame(t, reconnected, "snapshot")
		raw2, _ := json.Marshal(f2.Data)
		if !strings.Contains(string(raw2), `"new-head"`) {
			t.Fatalf("expected fresh new-head frame, got %s", raw2)
		}
	})
}

func TestSanhoCancelDoesNotTriggerBackoffAndRefocusUses15sCadence(t *testing.T) {
	t.Run("cancel mid-poll does not record backoff", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			source := sanhoTestSource(t)
			var reads atomic.Int32
			started := make(chan struct{}, 1)
			source.Sanho.Read = func(ctx context.Context, _ func(context.Context) bool) (contracts.ReadResult, error) {
				if reads.Add(1) == 1 {
					started <- struct{}{}
					<-ctx.Done()
					return contracts.ReadResult{}, ctx.Err()
				}
				return decodeSanhoStatus(t, `{"project":"demo","canonical":{"head":"fresh","empty":false,"fetched_ever":true,"data_age_seconds":0},"siblings":[],"siblings_status":{"known":true,"reason":null}}`), nil
			}
			b := fixtureBroker(source)
			defer b.Close()

			viewer := Viewer{
				Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
				WorktreeRef: source.Sanho.Ref, WorktreeRefs: []anchors.Ref{source.Sanho.Ref},
			}
			sub1 := subscribe(t, b, viewer, Focused, "")
			<-started
			sub1.Close()
			synctest.Wait()

			// Re-subscribing immediately must NOT be delayed by a bogus cancel backoff.
			sub2 := subscribe(t, b, viewer, Focused, "")
			defer sub2.Close()
			synctest.Wait()
			if reads.Load() != 2 {
				t.Fatalf("expected immediate second poll after cancel without backoff, reads=%d", reads.Load())
			}
			f := nextFrame(t, sub2, "snapshot")
			if f.State != "current" {
				t.Fatalf("expected current snapshot after reconnect, got %+v", f)
			}
		})
	})

	t.Run("unfocused to focused resubscribe recalculates 15s cadence", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			source := sanhoTestSource(t)
			otherRef := sanhoTestSource(t).Sanho.Ref
			var reads atomic.Int32
			source.Sanho.Read = func(context.Context, func(context.Context) bool) (contracts.ReadResult, error) {
				n := reads.Add(1)
				return decodeSanhoStatus(t, fmt.Sprintf(`{"project":"demo","canonical":{"head":"h-%d","empty":false,"fetched_ever":true,"data_age_seconds":0},"siblings":[],"siblings_status":{"known":true,"reason":null}}`, n)), nil
			}
			b := fixtureBroker(source)
			defer b.Close()

			// Subscribe with source unfocused (otherRef is focused -> 60s cadence for source).
			unfocusedViewer := Viewer{
				Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
				WorktreeRef: otherRef, WorktreeRefs: []anchors.Ref{otherRef, source.Sanho.Ref},
			}
			sub1 := subscribe(t, b, unfocusedViewer, Focused, "")
			synctest.Wait()
			_ = nextFrame(t, sub1, "snapshot")
			if reads.Load() != 1 {
				t.Fatalf("initial unfocused poll reads=%d, want 1", reads.Load())
			}

			// At +20s, switch focus to source (close old Watch and open focused Watch on source).
			time.Sleep(20 * time.Second)
			sub1.Close()
			synctest.Wait()
			focusedViewer := Viewer{
				Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
				WorktreeRef: source.Sanho.Ref, WorktreeRefs: []anchors.Ref{otherRef, source.Sanho.Ref},
			}
			sub2 := subscribe(t, b, focusedViewer, Focused, "")
			defer sub2.Close()
			synctest.Wait()
			// Since 20s >= 15s focused cadence, it MUST poll immediately rather than waiting 40s more!
			if reads.Load() != 2 {
				t.Fatalf("expected immediate poll on refocus after 20s (15s cadence), reads=%d", reads.Load())
			}
			f2 := nextFrame(t, sub2, "snapshot")
			raw2, _ := json.Marshal(f2.Data)
			if !strings.Contains(string(raw2), `"h-2"`) {
				t.Fatalf("expected h-2 after refocus, got %s", raw2)
			}
		})
	})
}

func TestSanhoResetMarkerAllowsExplicitToSteadyConvergence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := sanhoTestSource(t)
		var reads atomic.Int32
		source.Sanho.Read = func(context.Context, func(context.Context) bool) (contracts.ReadResult, error) {
			reads.Add(1)
			return decodeSanhoStatus(t, `{"project":"demo","canonical":{"head":"steady-A","empty":false,"fetched_ever":true,"data_age_seconds":5},"siblings":[],"siblings_status":{"known":true,"reason":null}}`), nil
		}
		b := fixtureBroker(source)
		defer b.Close()

		viewer := Viewer{
			Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
			WorktreeRef: source.Sanho.Ref, WorktreeRefs: []anchors.Ref{source.Sanho.Ref},
		}
		sub := subscribe(t, b, viewer, Focused, "")
		defer sub.Close()
		synctest.Wait()
		f1 := nextFrame(t, sub, "snapshot")
		if f1.State != "current" {
			t.Fatalf("initial frame: %+v", f1)
		}

		// Steady unchanged poll #2 emits zero duplicate frames.
		time.Sleep(15 * time.Second)
		synctest.Wait()
		if reads.Load() != 2 {
			t.Fatalf("poll #2 reads=%d, want 2", reads.Load())
		}
		b.mu.Lock()
		queuedAfterSteady := len(sub.queue)
		b.mu.Unlock()
		if queuedAfterSteady != 0 {
			t.Fatalf("unchanged steady poll emitted %d duplicate frames", queuedAfterSteady)
		}

		// Explicit status Invoke observed transient state B -> clears poller dedup marker.
		b.ResetSanhoMarker(source.Sanho.Target.WorkspaceID, source.Sanho.Target.Git, "current:transient-B")

		// Next steady poll #3 returning steady-A MUST emit so the UI converges back to A.
		time.Sleep(15 * time.Second)
		synctest.Wait()
		if reads.Load() != 3 {
			t.Fatalf("poll #3 reads=%d, want 3", reads.Load())
		}
		f3 := nextFrame(t, sub, "snapshot")
		raw3, _ := json.Marshal(f3.Data)
		if f3.State != "current" || !strings.Contains(string(raw3), `"steady-A"`) {
			t.Fatalf("expected convergence frame steady-A, got %+v (%s)", f3, raw3)
		}
	})
}

func TestSanhoCursorlessResyncEpochBehavior(t *testing.T) {
	t.Run("cursorless subscription after epoch bump receives no spurious initial resync", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			source := sanhoTestSource(t)
			source.Sanho.Read = func(context.Context, func(context.Context) bool) (contracts.ReadResult, error) {
				return decodeSanhoStatus(t, `{"project":"demo","canonical":{"head":"post-epoch","empty":false,"fetched_ever":true,"data_age_seconds":1},"siblings":[],"siblings_status":{"known":true,"reason":null}}`), nil
			}
			b := fixtureBroker(source)
			defer b.Close()

			// Simulate Settings save / registration refresh bumping resyncEpoch > 0 before Watch opens.
			b.Refresh(domain.ToolSanho)
			synctest.Wait()

			viewer := Viewer{
				Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
				WorktreeRef: source.Sanho.Ref, WorktreeRefs: []anchors.Ref{source.Sanho.Ref},
			}
			sub := subscribe(t, b, viewer, Focused, "")
			defer sub.Close()
			synctest.Wait()

			f, err := sub.Next()
			if err != nil {
				t.Fatalf("Next: %v", err)
			}
			if f.Type != "snapshot" || f.State != "current" {
				t.Fatalf("expected initial snapshot without spurious resync, got %+v", f)
			}
		})
	})

	t.Run("disablement before first snapshot still delivers real resync", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			source := sanhoTestSource(t)
			var active atomic.Bool
			active.Store(true)
			release := make(chan struct{})
			source.Sanho.Read = func(ctx context.Context, _ func(context.Context) bool) (contracts.ReadResult, error) {
				select {
				case <-release:
					return decodeSanhoStatus(t, `{"project":"demo","canonical":{"head":"late","empty":false,"fetched_ever":true,"data_age_seconds":1},"siblings":[],"siblings_status":{"known":true,"reason":null}}`), nil
				case <-ctx.Done():
					return contracts.ReadResult{}, ctx.Err()
				}
			}
			b := New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
				if (tool == "" || tool == domain.ToolSanho) && active.Load() {
					return []Source{source}, nil
				}
				return nil, nil
			}, nil)
			defer b.Close()

			viewer := Viewer{
				Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
				WorktreeRef: source.Sanho.Ref, WorktreeRefs: []anchors.Ref{source.Sanho.Ref},
			}
			sub := subscribe(t, b, viewer, Focused, "")
			defer sub.Close()
			synctest.Wait()

			// Disable Sanho before any snapshot has been produced.
			active.Store(false)
			b.Refresh(domain.ToolSanho)
			synctest.Wait()
			close(release)

			f, err := sub.Next()
			if err != nil {
				t.Fatalf("Next: %v", err)
			}
			if f.Type != "resync" || f.Tool != domain.ToolSanho {
				t.Fatalf("expected real resync on pre-snapshot disablement, got %+v", f)
			}
		})
	})

	t.Run("hidden cursorless subscription skips spurious resync yet delivers real disablement resync", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			source := sanhoTestSource(t)
			var active atomic.Bool
			active.Store(true)
			source.Sanho.Read = func(context.Context, func(context.Context) bool) (contracts.ReadResult, error) {
				return decodeSanhoStatus(t, `{"project":"demo","canonical":{"head":"hidden-ok","empty":false,"fetched_ever":true,"data_age_seconds":1},"siblings":[],"siblings_status":{"known":true,"reason":null}}`), nil
			}
			b := New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
				if (tool == "" || tool == domain.ToolSanho) && active.Load() {
					return []Source{source}, nil
				}
				return nil, nil
			}, nil)
			defer b.Close()

			// Bump epoch > 0 before subscribing Hidden.
			b.Refresh(domain.ToolSanho)
			synctest.Wait()

			viewer := Viewer{
				Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
				WorktreeRef: source.Sanho.Ref, WorktreeRefs: []anchors.Ref{source.Sanho.Ref},
			}
			sub := subscribe(t, b, viewer, Hidden, "")
			defer sub.Close()
			synctest.Wait()

			// Disabling Sanho while hidden must deliver resync once focused.
			active.Store(false)
			b.Refresh(domain.ToolSanho)
			synctest.Wait()
			if !b.Focus(sub.ID, viewer, Focused) {
				t.Fatalf("Focus returned false")
			}
			synctest.Wait()

			f, err := sub.Next()
			if err != nil {
				t.Fatalf("Next: %v", err)
			}
			if f.Type != "resync" || f.Tool != domain.ToolSanho {
				t.Fatalf("expected resync after hidden disablement, got %+v", f)
			}
		})
	})
}

func TestSanhoConsecutiveRefreshPreservesNotice(t *testing.T) {
	t.Run("hidden consecutive incompatible then disablement delivers resync on refocus", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			source := sanhoTestSource(t)
			source.Sanho.Read = func(context.Context, func(context.Context) bool) (contracts.ReadResult, error) {
				return decodeSanhoStatus(t, `{"project":"demo","canonical":{"head":"initial","empty":false,"fetched_ever":true,"data_age_seconds":1},"siblings":[],"siblings_status":{"known":true,"reason":null}}`), nil
			}
			var mode atomic.Int32 // 0=active, 1=incompatible, 2=disabled/error
			b := New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
				if tool != "" && tool != domain.ToolSanho {
					return nil, nil
				}
				switch mode.Load() {
				case 0:
					return []Source{source}, nil
				case 1:
					return nil, contracts.ErrIncompatible
				default:
					return nil, ErrSelection
				}
			}, nil)
			defer b.Close()

			viewer := Viewer{
				Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
				WorktreeRef: source.Sanho.Ref, WorktreeRefs: []anchors.Ref{source.Sanho.Ref},
			}
			sub := subscribe(t, b, viewer, Focused, "")
			defer sub.Close()
			synctest.Wait()

			f, err := sub.Next()
			if err != nil || f.Type != "snapshot" || f.State != "current" {
				t.Fatalf("expected initial snapshot, got %+v err=%v", f, err)
			}

			// Hide tab, swap to incompatible (v0.2.10), then disable before tab returns.
			if !b.Focus(sub.ID, viewer, Hidden) {
				t.Fatal("Focus(Hidden) returned false")
			}
			mode.Store(1)
			b.Refresh(domain.ToolSanho)
			synctest.Wait()
			mode.Store(2)
			b.Refresh(domain.ToolSanho)
			synctest.Wait()

			if !b.Focus(sub.ID, viewer, Focused) {
				t.Fatal("Focus(Focused) returned false")
			}
			synctest.Wait()

			f2, err := sub.Next()
			if err != nil {
				t.Fatalf("Next after refocus: %v", err)
			}
			if f2.Type != "resync" || f2.Tool != domain.ToolSanho {
				t.Fatalf("expected preserved resync after consecutive hidden refreshes, got %+v", f2)
			}
		})
	})

	t.Run("overlapping second refresh during in-flight first resolve delivers notice", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			source := sanhoTestSource(t)
			source.Sanho.Read = func(context.Context, func(context.Context) bool) (contracts.ReadResult, error) {
				return decodeSanhoStatus(t, `{"project":"demo","canonical":{"head":"initial","empty":false,"fetched_ever":true,"data_age_seconds":1},"siblings":[],"siblings_status":{"known":true,"reason":null}}`), nil
			}
			var resolveCount atomic.Int32
			firstStarted := make(chan struct{})
			releaseFirst := make(chan struct{})
			b := New(func(ctx context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
				if tool != "" && tool != domain.ToolSanho {
					return nil, nil
				}
				n := resolveCount.Add(1)
				switch n {
				case 1:
					return []Source{source}, nil
				case 2:
					close(firstStarted)
					select {
					case <-releaseFirst:
					case <-ctx.Done():
					}
					return nil, contracts.ErrIncompatible
				default:
					return nil, contracts.ErrIncompatible
				}
			}, nil)
			defer b.Close()

			viewer := Viewer{
				Tool: domain.ToolSanho, Origin: Remote, PrincipalRef: "owner", Workspace: "ws",
				WorktreeRef: source.Sanho.Ref, WorktreeRefs: []anchors.Ref{source.Sanho.Ref},
			}
			sub := subscribe(t, b, viewer, Focused, "")
			defer sub.Close()
			synctest.Wait()

			f, err := sub.Next()
			if err != nil || f.Type != "snapshot" || f.State != "current" {
				t.Fatalf("expected initial snapshot, got %+v err=%v", f, err)
			}

			// First Refresh removes source and blocks inside resolve; second Refresh arrives mid-resolve.
			b.Refresh(domain.ToolSanho)
			<-firstStarted
			b.Refresh(domain.ToolSanho)
			synctest.Wait()
			close(releaseFirst)

			f2, err := sub.Next()
			if err != nil {
				t.Fatalf("Next after overlapping refresh: %v", err)
			}
			if f2.Type != "incompatible" || f2.Tool != domain.ToolSanho {
				t.Fatalf("expected incompatible notice after overlapping refresh, got %+v", f2)
			}
		})
	})
}
