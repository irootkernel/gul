package clirunner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const rejectedPodwayTarget = `{"schema":"podway.error/v2","code":"WORKSPACE_CONTRACT_MISMATCH","exit_code":5,"retryable":false}`
const compactPodwayStatus = `{"schema":"podway.output/v4","workspace":{"uuid":"u","latest_workspace_sequence":1},"generated_at":"now","result":{"schema":"podway.scoped-compact-status-result/v1"}}`

func TestPodwayPollAndMarkerPolicy(t *testing.T) {
	f := newFixture(t, domain.ToolPodway, fixtureSpec{Body: `{"schema":"podway.error/v2","code":"WORKSPACE_BUSY","exit_code":4}`, Exit: 4})
	tool := registerFixture(t, testRunner(), f)
	target := newGitTarget(t)
	allow := func(context.Context) bool { return true }
	for _, id := range []string{contracts.PodwayObserveID, "history dag"} {
		params := ReadParams{}
		if id == "history dag" {
			params = ReadParams{SessionID: "s", DefinitionDigest: "sha256:d"}
		}
		req := Request{ReadID: id, Target: target, Params: params, Authorize: allow, Purpose: PurposePoll}
		if _, err := tool.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrPurpose) {
			t.Fatalf("poll admitted %s: %v", id, err)
		}
		req.Purpose = PurposeMarker
		result, err := tool.Read(t.Context(), req, Snapshot{})
		if failure, ok := result.Read.Failure(); err != nil || !ok || failure.Code != "WORKSPACE_BUSY" {
			t.Fatalf("marker %s: %+v, %v", id, failure, err)
		}
	}
	req := Request{ReadID: "status --compact", Target: target, Authorize: allow, Purpose: PurposeMarker}
	if _, err := tool.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrPurpose) {
		t.Fatalf("marker admitted a compact poll: %v", err)
	}
	if calls := f.events(t, "read"); len(calls) != 2 {
		t.Fatalf("expected two marker reads without immediate retry: %+v", calls)
	}
}

func TestQueuedPodwayReadRechecksTargetAndDemand(t *testing.T) {
	for _, tc := range []struct {
		name    string
		id      string
		purpose Purpose
		change  func(*testing.T, Target)
		want    error
	}{
		{"archive Git reassignment", "archive show", PurposeUserRequest, func(t *testing.T, target Target) {
			foreign := newGitTarget(t)
			gitdir := filepath.Join(target.Root, ".git")
			if err := os.Rename(gitdir, gitdir+".old"); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, gitdir, []byte("gitdir: "+filepath.Join(foreign.Root, ".git")+"\n"))
		}, ErrTarget},
		{"marker inode replacement", contracts.PodwayObserveID, PurposeMarker, func(t *testing.T, target Target) {
			if err := os.Rename(target.Root, target.Root+".old"); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(target.Root + ".old") })
			if err := os.Mkdir(target.Root, 0700); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(target.Root, ".git"), []byte("gitdir: "+filepath.Join(target.Root+".old", ".git")+"\n"))
		}, ErrTarget},
		{"poll demand ended", "status --compact", PurposePoll, func(*testing.T, Target) {}, ErrDemand},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testRunner()
			f := newFixture(t, domain.ToolPodway, fixtureSpec{})
			tool := registerFixture(t, r, f)
			target := newGitTarget(t)
			demand := make(chan struct{})
			req := Request{ReadID: tc.id, Target: target, Purpose: tc.purpose, Authorize: func(context.Context) bool {
				select {
				case <-demand:
					return false
				default:
					return true
				}
			}}
			if tc.id == "archive show" {
				req.Params.SessionID = "s"
			}
			call, err := tool.prepare(req)
			if err != nil {
				t.Fatal(err)
			}
			release, err := r.acquire(t.Context(), domain.ToolPodway, call.root, false)
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan processOutput, 1)
			go func() { done <- tool.execute(t.Context(), call) }()
			tc.change(t, target)
			if tc.want == ErrDemand {
				close(demand)
			}
			release()
			if got := <-done; !errors.Is(got.err, tc.want) || len(f.events(t, "read")) != 0 {
				t.Fatalf("target ran after queue: %+v", got)
			}
		})
	}
}

func TestPodwayHealthIsolatesWorkspaceAndRoot(t *testing.T) {
	f := newFixture(t, domain.ToolPodway, fixtureSpec{Scripted: []fixtureReply{
		{rejectedPodwayTarget, 5}, {compactPodwayStatus, 0}, {compactPodwayStatus, 0}, {compactPodwayStatus, 0},
	}})
	tool := registerFixture(t, testRunner(), f)
	first, sibling := newGitTarget(t), newGitTarget(t)
	otherWorkspace := first
	otherWorkspace.WorkspaceID = "other"
	for _, target := range []Target{first, sibling, otherWorkspace} {
		if _, err := tool.Read(t.Context(), userRead("status --compact", target), Snapshot{}); err != nil {
			t.Fatal(err)
		}
	}
	if tool.Health(sibling) != domain.ToolCompatible || tool.Health(otherWorkspace) != domain.ToolCompatible ||
		tool.Health(first) != domain.ToolTargetIncompatible {
		t.Fatal("a sibling or another workspace cleared the rejection")
	}
	if _, err := tool.Read(t.Context(), userRead("status --compact", first), Snapshot{}); err != nil ||
		tool.Health(first) != domain.ToolCompatible {
		t.Fatalf("a successful read of the same target did not clear the rejection: %v", err)
	}
}

func TestPodwayOlderCompletionCannotClearNewerRejection(t *testing.T) {
	f := newFixture(t, domain.ToolPodway, fixtureSpec{Scripted: []fixtureReply{
		{compactPodwayStatus, 0}, {rejectedPodwayTarget, 5}, {compactPodwayStatus, 0},
	}})
	tool := registerFixture(t, testRunner(), f)
	target := newGitTarget(t)
	req := userRead("status --compact", target)
	call, err := tool.prepare(req)
	if err != nil {
		t.Fatal(err)
	}
	tracked, recordOlder := tool.trackTargetRead(call)
	older := tool.read(t.Context(), tracked, false)
	if older.err != nil || !older.result.HasData() {
		t.Fatalf("older successful read: %+v", older)
	}

	if _, err := tool.Read(t.Context(), req, Snapshot{}); err != nil || tool.Health(target) != domain.ToolTargetIncompatible {
		t.Fatalf("newer read did not record its rejection: %v", err)
	}
	recordOlder(older)
	if health := tool.Health(target); health != domain.ToolTargetIncompatible {
		t.Fatalf("older completion overwrote the newer rejection: %s", health)
	}
	if _, err := tool.Read(t.Context(), req, Snapshot{}); err != nil || tool.Health(target) != domain.ToolCompatible {
		t.Fatalf("latest successful read did not clear the rejection: %v", err)
	}
}
