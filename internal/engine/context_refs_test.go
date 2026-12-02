package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/workspace"
)

type countingWorkspaceStore struct {
	*memMetaStore
	reads int
}

func (store *countingWorkspaceStore) WorkspaceByID(ctx context.Context, subject, id string) (workspace.Attachment, error) {
	store.reads++
	return store.memMetaStore.WorkspaceByID(ctx, subject, id)
}

func TestListContextRefUsesWireGrammar(t *testing.T) {
	const ref = "aq:git:commit:abc123"
	workspacePath := t.TempDir()
	var calls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/capabilities", func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(dolgoraev2.Capabilities{
			APIVersion: "v2", ContextRefs: &dolgoraev2.ContextRefsCapabilities{Supported: true},
		})
	})
	mux.HandleFunc("GET /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if got := r.URL.Query().Get("context_ref"); got != ref {
			t.Errorf("forwarded context_ref = %q, want %q", got, ref)
		}
		_ = json.NewEncoder(w).Encode(dolgoraev2.ListSessionsResponse{Sessions: []dolgoraev2.SessionSnapshot{
			{SessionID: "match", Workspace: workspacePath, ContextRefs: []string{ref}},
			{SessionID: "other", Workspace: workspacePath, ContextRefs: []string{"aq:git:commit:abc1234"}},
		}})
	})
	client := dolgoraev2.NewClient(startMockDolgorae(t, mux))
	t.Cleanup(client.CloseIdleConnections)
	eng := New(newMemMetaStore(workspacePath), client, nil, "")
	for _, rejected := range []string{"aq:git:commit:abc/123", "aq:haepari:lock-request:private", "aq:gaori:run:ghp_fixturecredential"} {
		if _, err := eng.List(t.Context(), "owner", ListParams{ContextRef: rejected}); !errors.Is(err, ErrInvalid) || calls.Load() != 0 {
			t.Fatalf("invalid context_ref %q reached provider or got wrong error: calls=%d, err=%v", rejected, calls.Load(), err)
		}
	}
	rows, err := eng.List(t.Context(), "owner", ListParams{ContextRef: ref})
	if err != nil || calls.Load() != 2 || len(rows) != 1 || rows[0].ID != "match" {
		t.Fatalf("exact wire ref filter: rows=%+v, calls=%d, err=%v", rows, calls.Load(), err)
	}
}

func TestCreationGitAnchorFailuresPreserveBaseline(t *testing.T) {
	gitDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "git", "-C", gitDir, "init", "-q", "-b", "main")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("temporary git init: %v: %s", err, out)
	}
	// An existing branch ref pointing to a missing object is broken, not unborn.
	if err := os.WriteFile(filepath.Join(gitDir, ".git", "refs", "heads", "main"), []byte(strings.Repeat("a", 40)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeBin := t.TempDir()
	if err := os.WriteFile(filepath.Join(fakeBin, "git"), []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	var posted atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req["context_refs"] != nil || r.Header.Get("Aquarium-Context") != "" {
			t.Errorf("baseline request should omit both context carriers: %v", err)
		}
		posted.Add(1)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(dolgoraev2.SessionSnapshot{SessionID: "baseline", Workspace: gitDir, Driver: "codex-app"})
	})
	client := dolgoraev2.NewClient(startMockDolgorae(t, mux))
	t.Cleanup(client.CloseIdleConnections)
	for _, tc := range []struct{ name, path, inode string }{
		{"wrong inode", os.Getenv("PATH"), "1"},
		{"missing Git", t.TempDir(), ""},
		{"timed out Git", fakeBin, ""},
		{"broken HEAD", os.Getenv("PATH"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", tc.path)
			var log bytes.Buffer
			prior := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			t.Cleanup(func() { slog.SetDefault(prior) })
			store := &countingWorkspaceStore{memMetaStore: newMemMetaStore(gitDir)}
			entry := store.ws["ws-1"]
			entry.FileInode = tc.inode
			store.ws[entry.ID] = entry
			eng := New(store, client, nil, "")
			params := CreateParams{WorkspaceID: entry.ID, Access: "read_only"}
			before := posted.Load()
			result, err := eng.CreateSession(t.Context(), "owner", params)
			if err != nil || result.Summary.ID != "baseline" || len(result.Summary.ContextRefs) != 0 || posted.Load() != before+1 || store.reads != 1 {
				t.Fatalf("baseline result=%+v err=%v POST count=%d workspace reads=%d", result.Summary, err, posted.Load()-before, store.reads)
			}
			if !strings.Contains(log.String(), "Session Git anchors unavailable") || strings.Contains(log.String(), gitDir) {
				t.Fatalf("expected a static anchor diagnostic: %s", log.String())
			}
			params.AnchorTaskID = "E19-T1"
			if _, err := eng.CreateSession(t.Context(), "owner", params); !errors.Is(err, ErrCreationPreflight) || !errors.Is(err, ErrInvalid) || posted.Load() != before+1 || store.reads != 2 {
				t.Fatalf("required anchor should fail before POST: %v", err)
			}
		})
	}
}

func TestCreationRefsReserveExplicitRoadmapSlots(t *testing.T) {
	var explicit []anchors.Ref
	for i := range 13 {
		explicit = append(explicit, anchors.Ref(fmt.Sprintf("aq:gaori:run:run-%d", i)))
	}
	repo := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	worktree := anchors.Ref("aq:git:worktree:" + strings.Repeat("b", 64))
	head := anchors.Ref("aq:git:commit:" + strings.Repeat("c", 40))
	task, epic := anchors.Ref("aq:aquarium:task:E19-T1"), anchors.Ref("aq:aquarium:epic:E19")
	git := []anchors.Ref{repo, worktree, head, task, epic}
	roadmap := []anchors.Ref{task, epic}
	got := mergeCreationRefs(explicit, git, roadmap)
	if !slices.Equal(got, append(explicit, repo, task, epic)) {
		t.Fatalf("required refs were not reserved in order: %v", got)
	}
	if got := mergeCreationRefs(append(explicit, "aq:gaori:run:extra"), git, roadmap); got != nil {
		t.Fatalf("oversized explicit request was truncated: %v", got)
	}
	if got := mergeCreationRefs(append(explicit, repo), git, roadmap); !slices.Equal(got[13:], []anchors.Ref{repo, task, epic}) {
		t.Fatalf("duplicate required repo should retain its explicit slot: %v", got)
	}
}
