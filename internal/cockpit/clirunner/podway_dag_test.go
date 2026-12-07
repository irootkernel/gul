//go:build unix

package clirunner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestPodwayDAGAssemblesAndRestarts(t *testing.T) {
	const definition = "sha256:definition"
	const front = `{"definition_digest":"sha256:definition","entry":"🧭",`
	const back = `"nodes":[],"edges":[]}`
	token := "sha256:" + strings.Repeat("a", 64) + ":" + strings.Repeat("b", 16)
	stale := fixtureReply{`{"schema":"podway.error/v2","code":"HISTORY_PAGE_TOKEN_STALE","exit_code":4,"retryable":true}`, 4}
	page := func(data string, sequence, revision, offset int, changes map[string]any) fixtureReply {
		result := map[string]any{
			"schema": "podway.successor-history-dag-result/v1", "workspace": "workspace", "session": "session",
			"session_location": "current", "session_revision": revision, "detail": map[string]any{
				"scope": map[string]string{"kind": "base"}, "definition_digest": definition,
				"projection_digest": contracts.RawDigest([]byte(front + back)), "encoding": "canonical_json",
			},
			"offset": offset, "size": utf8.RuneCountInString(data), "total": utf8.RuneCountInString(front + back),
			"data": data, "unit": "unicode_scalar", "truncated": offset == 0, "next_page_token": nil,
		}
		if offset == 0 {
			result["next_page_token"] = token
		}
		for key, value := range changes {
			result[key] = value
		}
		return fixtureReply{fmt.Sprintf(`{"schema":"podway.output/v4","workspace":{"uuid":"workspace","latest_workspace_sequence":%d},"generated_at":"now","result":%s}`,
			sequence, jsonValue(t, result)), 0}
	}
	offset := utf8.RuneCountInString(front)
	first, last := page(front, 40, 5, 0, nil), page(back, 41, 5, offset, nil)
	for _, tc := range []struct {
		name    string
		replies []fixtureReply
		want    string
	}{
		{"assembled despite unrelated sequence change", []fixtureReply{first, last}, "complete"},
		{"stale restarts from page one", []fixtureReply{first, stale, first, last}, "complete"},
		{"second stale returns refresh", []fixtureReply{first, stale, first, stale}, "refresh"},
		{"session revision drift", []fixtureReply{first, page(back, 41, 6, offset, nil)}, "invalid"},
		{"workspace differs from envelope", []fixtureReply{page(front, 40, 5, 0, map[string]any{"workspace": "other"})}, "invalid"},
		{"wrong first session", []fixtureReply{page(front, 40, 5, 0, map[string]any{"session": "other"})}, "invalid"},
		{"wrong first location", []fixtureReply{page(front, 40, 5, 0, map[string]any{"session_location": "archived"})}, "invalid"},
		{"byte count instead of rune count", []fixtureReply{page(front, 40, 5, 0, map[string]any{"size": len(front)})}, "invalid"},
		{"offset gap", []fixtureReply{first, page(back, 41, 5, offset+1, nil)}, "invalid"},
		{"total drift", []fixtureReply{first, page(back, 41, 5, offset, map[string]any{"total": 999})}, "invalid"},
		{"final token", []fixtureReply{first, page(back, 41, 5, offset, map[string]any{"next_page_token": token})}, "invalid"},
		{"digest mismatch", []fixtureReply{first, page(back, 41, 5, offset, map[string]any{"data": strings.Replace(back, "edges", "other", 1)})}, "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, domain.ToolPodway, fixtureSpec{Scripted: append([]fixtureReply{{rejectedPodwayTarget, 5}}, tc.replies...)})
			tool := registerFixture(t, testRunner(), f)
			target := newGitTarget(t)
			if _, err := tool.Read(t.Context(), userRead("status --compact", target), Snapshot{}); err != nil ||
				tool.Health(target) != domain.ToolTargetIncompatible {
				t.Fatalf("fixture target rejection: %v", err)
			}
			req := userRead("history dag", target)
			req.Purpose, req.Authorize = PurposeMarker, func(context.Context) bool { return true }
			req.Params = ReadParams{SessionID: "session", DefinitionDigest: definition, Cursor: "caller-token"}
			previous := Snapshot{Data: json.RawMessage(`{"old":true}`)}
			if _, err := tool.Read(t.Context(), req, previous); !errors.Is(err, ErrRead) || len(f.events(t, "read")) != 1 {
				t.Fatalf("caller token reached the producer: %v", err)
			}
			req.Params.Cursor = ""
			got, err := tool.Read(t.Context(), req, previous)
			switch tc.want {
			case "complete":
				raw, projectErr := got.ProjectRemote()
				if err != nil || projectErr != nil || !strings.Contains(string(raw), `"entry":"🧭"`) || got.Read.Metadata().NextCursor != nil {
					t.Fatalf("assembled graph=%s err=%v projection=%v", raw, err, projectErr)
				}
			case "refresh":
				failure, ok := got.Read.Failure()
				if !ok || failure.Class != contracts.ActionRefresh || failure.Retryable || err != nil {
					t.Fatalf("stale failure=%+v err=%v", failure, err)
				}
			default:
				if !errors.Is(err, contracts.ErrIncompatible) {
					t.Fatalf("bad page accepted: %v", err)
				}
			}
			if tc.want != "complete" && string(got.Snapshot.Data) != string(previous.Data) {
				t.Fatalf("partial graph replaced snapshot: %s", got.Snapshot.Data)
			}
			health := domain.ToolTargetIncompatible
			if tc.want == "complete" {
				health = domain.ToolCompatible
			}
			if got := tool.Health(target); got != health {
				t.Fatalf("DAG assembly changed rejection early: %s, want %s", got, health)
			}
			events := f.events(t, "read")[1:]
			if len(events) != len(tc.replies) {
				t.Fatalf("read invocations=%+v", events)
			}
			for i, event := range events {
				hasToken := slices.Contains(event.Argv, token)
				if hasToken != (i%2 == 1) {
					t.Fatalf("unexpected continuation argv %q", event.Argv)
				}
			}
		})
	}
}
