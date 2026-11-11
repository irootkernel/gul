//go:build native_gate_b && !release && darwin

package storage

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
)

func TestNativeM2D4StorageCommitAndLiveActorGets(t *testing.T) {
	ctx := t.Context()
	root, err := os.MkdirTemp("/private/tmp", "gul-m2-d4-storage-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(root, "gul.sqlite")
	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	startNS := NativeM2D4StorageNowNS()
	spec := NativeM2D4StorageSpec{
		Schema:               NativeM2D4StorageSpecSchema,
		ApprovalSHA256:       strings.Repeat("b", 64),
		WarmupEndMonotonicNS: startNS + int64(5*time.Millisecond),
		ClosedSessionPrefix:  "m2-synthetic-closed-",
	}
	specBytes, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "m2-d4-storage-meter-spec.json"), specBytes, 0600); err != nil {
		t.Fatal(err)
	}

	time.Sleep(10 * time.Millisecond)
	token := "fedcba9876543210"
	beforeCommitNS := NativeM2D4StorageNowNS()
	store.nativeM2D4ObserveCommit("subj-1", "sess-01", engine.Batch{
		HistoryOnly:    true,
		TimelineCursor: "12",
		Items: []provider.Item{
			{
				Cursor: "12",
				TurnID: "turn-12",
				Kind:   "assistant",
				Text:   "M2_FINAL " + token,
				At:     time.Now().UTC(),
			},
		},
	})
	store.nativeM2D4ObserveCommit("subj-1", "sess-01", engine.Batch{
		HistoryOnly: false,
		Snapshot: provider.Snapshot{
			Revision: 7,
			TurnID:   "turn-approval",
			Cards:    []provider.Card{{ID: "provider-card-1"}},
			Pending:  1,
			Active:   true,
			At:       time.Now().UTC(),
		},
		EventCursor:    "15",
		TimelineCursor: "12",
	})
	afterCommitNS := NativeM2D4StorageNowNS()

	for i := 0; i < 10; i++ {
		callStart := NativeM2D4StorageNowNS()
		store.nativeM2D4ObserveActorGet("subj-1", "sess-01", callStart, callStart+int64(200*time.Microsecond), nil)
	}

	commitFile, err := os.Open(filepath.Join(root, "m2-d4-storage-commits.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer commitFile.Close()
	var sawItemCommit, sawApprovalCommit bool
	scanner := bufio.NewScanner(commitFile)
	for scanner.Scan() {
		var rec NativeM2D4StorageCommitRecord
		if err := json.Unmarshal(scanner.Bytes(), &rec); err != nil {
			t.Fatal(err)
		}
		if rec.GulCommitNS < beforeCommitNS || rec.GulCommitNS > afterCommitNS {
			t.Fatalf("commit timestamp out of bounds: %d not in [%d, %d]", rec.GulCommitNS, beforeCommitNS, afterCommitNS)
		}
		if rec.HistoryOnly && len(rec.Tokens) == 1 && rec.Tokens[0] == token {
			sawItemCommit = true
		}
		if !rec.HistoryOnly && rec.PendingApprovals == 1 && rec.Revision == 7 {
			if rec.InteractionReferences[engine.OperatorReference("subj-1", "sess-01", "interaction", "provider-card-1")] != "provider-card-1" {
				t.Fatalf("approval commit lacks exact public-to-provider reference: %+v", rec)
			}
			sawApprovalCommit = true
		}
	}
	if !sawItemCommit || !sawApprovalCommit {
		t.Fatalf("expected both item and approval commits: sawItem=%v sawApproval=%v", sawItemCommit, sawApprovalCommit)
	}

	getsBytes, err := os.ReadFile(filepath.Join(root, "m2-d4-live-actor-gets.json"))
	if err != nil {
		t.Fatal(err)
	}
	var getsSummary NativeM2D4LiveActorGetsSummary
	if err := json.Unmarshal(getsBytes, &getsSummary); err != nil {
		t.Fatal(err)
	}
	if getsSummary.LiveGetCalls != 10 || getsSummary.LiveGetWarmCalls != 10 || getsSummary.ClosedSessionGetCalls != 0 {
		t.Fatalf("unexpected live actor gets summary: %+v", getsSummary)
	}
}
