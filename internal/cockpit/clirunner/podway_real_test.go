//go:build unix

package clirunner

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/podwayfixture"
)

func TestPodwayV0219Contract(t *testing.T) {
	f := podwayfixture.Open(t)
	worktree := filepath.Join(f.Root, "repo")
	f.NewRepository(t, worktree)
	f.Init(t, worktree)
	fixture := f.Seed(t, worktree)
	session, groupID, groupDigest := fixture.ID, fixture.GroupID, fixture.GroupDigest
	attempt := &PodwayAttempt{
		BaseDigest: fixture.BaseDigest, Node: fixture.Node, AttemptID: fixture.AttemptID,
		GroupExecutionID: groupID, GroupDigest: groupDigest,
	}
	reg := f.Registration()
	f.Pod(t, worktree, nil, "set", "result", podwayfixture.ItemCanary, "--idempotency-key", "result")

	tool, err := New().Register(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	target := bindPodwayTarget(t, Target{Root: worktree, WorkspaceID: "fixture"})
	read := func(id, schema string, params ReadParams, remote bool) Result {
		t.Helper()
		got, err := tool.Read(t.Context(), Request{ReadID: id, Target: target,
			Params: params, Remote: remote, Purpose: PurposeUserRequest}, Snapshot{})
		if failure, failed := got.Read.Failure(); failed || err != nil || got.Read.Metadata().Schema != schema || got.Snapshot.Data == nil {
			body, stderr := got.LocalDiagnostics()
			t.Fatalf("%s: err=%v failure=%+v schema=%q native=%s stderr=%s", id, err, failure, got.Read.Metadata().Schema, body, stderr)
		}
		if remote {
			if raw, err := got.ProjectRemote(); err != nil || bytes.Contains(raw, []byte(f.Root)) {
				t.Fatalf("%s remote projection: %s, %v", id, raw, err)
			}
		}
		return got
	}
	read("status --compact", "podway.scoped-compact-status-result/v1", ReadParams{}, true)
	read(contracts.PodwayObserveID, "podway.observation-result/v8", ReadParams{}, true)
	dag := read("history dag", "podway.successor-history-dag-result/v1",
		ReadParams{SessionID: session, DefinitionDigest: groupDigest, ExecutionID: groupID}, true)
	if !bytes.Contains(dag.Snapshot.Data, []byte(`"graph":`)) {
		t.Fatalf("assembled DAG missing: %s", dag.Snapshot.Data)
	}
	read("history attempts", "podway.successor-history-attempts-result/v1",
		ReadParams{SessionID: session, DefinitionDigest: groupDigest, ExecutionID: groupID}, true)
	read("history blockers", "podway.successor-history-blockers-result/v1", ReadParams{SessionID: session, Attempt: attempt}, true)
	read("history goal-revisions", "podway.successor-goal-revision-history-result/v1", ReadParams{SessionID: session}, true)
	item := read("history item", "podway.successor-history-item-result/v1", ReadParams{SessionID: session, Attempt: attempt, ItemID: "result"}, false)
	if !bytes.Contains(item.Snapshot.Data, []byte(podwayfixture.ItemCanary)) {
		t.Fatalf("Mac-local item missing its value: %s", item.Snapshot.Data)
	}
	read("group list", "podway.successor-group-list-result/v1", ReadParams{SessionID: session}, true)
	read("group show", "podway.successor-group-show-result/v1", ReadParams{SessionID: session, ExecutionID: groupID}, true)
	read("group prior-work", "podway.successor-history-prior-work-result/v1",
		ReadParams{SessionID: session, ExecutionID: groupID, DefinitionDigest: groupDigest}, true)
	f.Archive(t, worktree)
	read("archive list", "podway.session-archive-list-result/v2", ReadParams{}, true)
	archived := read("archive show", "podway.successor-session-archive-show-result/v1", ReadParams{SessionID: session}, true)
	if !bytes.Contains(archived.Snapshot.Data, []byte(session)) {
		t.Fatalf("archive does not identify session %s", session)
	}
}

func TestPodwayGenerationTwoArgv(t *testing.T) {
	f := newFixture(t, domain.ToolPodway, fixtureSpec{})
	tool := registerFixture(t, testRunner(), f)
	target := newPodwayTarget(t)
	attempt := &PodwayAttempt{BaseDigest: "sha256:base", Node: "work", AttemptID: "attempt", GroupExecutionID: "group", GroupDigest: "sha256:group"}
	const scoped = `{"session":"s","base_digest":"sha256:base","scope":{"definition_digest":"sha256:group","group_execution_id":"group","kind":"group"},"node":"work","attempt":"attempt"}`
	cases := []struct {
		id     string
		params ReadParams
		args   []string
	}{
		{"status --compact", ReadParams{}, []string{"status", "--compact"}},
		{contracts.PodwayObserveID, ReadParams{}, []string{"observe"}},
		{"history dag", ReadParams{SessionID: "s", ExecutionID: "group", DefinitionDigest: "sha256:group", Archived: true},
			[]string{"history", "dag", "--session", "s", "--group-execution", "group", "--definition-digest", "sha256:group", "--archived"}},
		{"history attempts", ReadParams{SessionID: "s", DefinitionDigest: "sha256:base", Cursor: "cursor", Limit: 64},
			[]string{"history", "attempts", "--session", "s", "--definition-digest", "sha256:base", "--page-token", "cursor", "--limit", "64"}},
		{"history blockers", ReadParams{SessionID: "s", Attempt: attempt}, []string{"history", "blockers", "--session", "s", "--attempt", scoped, "--limit", "32"}},
		{"history goal-revisions", ReadParams{SessionID: "s"}, []string{"history", "goal-revisions", "--session", "s", "--limit", "32"}},
		{"history item", ReadParams{SessionID: "s", Attempt: attempt, ItemID: "result"},
			[]string{"history", "item", "--session", "s", "--attempt", scoped, "--item", "result"}},
		{"group list", ReadParams{SessionID: "s"}, []string{"group", "list", "--session", "s", "--limit", "32"}},
		{"group show", ReadParams{SessionID: "s", ExecutionID: "group"}, []string{"group", "show", "--session", "s", "--execution", "group", "--limit", "32"}},
		{"group prior-work", ReadParams{SessionID: "s", ExecutionID: "group", DefinitionDigest: "sha256:group"},
			[]string{"group", "prior-work", "--session", "s", "--execution", "group", "--definition-digest", "sha256:group", "--limit", "32"}},
		{"archive list", ReadParams{}, []string{"archive", "list"}},
		{"archive show", ReadParams{SessionID: "s"}, []string{"archive", "show", "--session-id", "s"}},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			call, err := tool.prepare(Request{ReadID: tc.id, Target: target, Params: tc.params, Purpose: PurposeUserRequest})
			want := append(append([]string{"--contract-generation", "2"}, tc.args...), "--json", "--worktree", target.Root)
			if err != nil || !slices.Equal(call.argv, want) {
				t.Fatalf("argv=%q want=%q err=%v", call.argv, want, err)
			}
			if slices.Contains(tc.args, "--limit") {
				for _, limit := range []int{-1, 65} {
					params := tc.params
					params.Limit = limit
					if _, err := tool.prepare(Request{ReadID: tc.id, Target: target, Params: params, Purpose: PurposeUserRequest}); !errors.Is(err, ErrRead) {
						t.Fatalf("accepted row limit %d: %v", limit, err)
					}
				}
			}
		})
	}
}
