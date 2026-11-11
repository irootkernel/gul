package storage

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/rootkernel/gul/internal/engine"
)

func stagedImage(id string) engine.Attachment {
	return engine.Attachment{ID: id, MediaType: "image/jpeg", ByteLength: 100, SHA256: strings.Repeat("a", 64), Detail: "auto", RelativeName: id + ".jpg"}
}
func TestAttachmentDiscardNonmemberLeavesRevisionAndReferences(t *testing.T) {
	s, _ := openTestStore(t)
	observationBinding(t, s)
	r := s.Engine()
	draft, _, err := r.StageDraftAttachment(t.Context(), "owner", "session", 0, stagedImage("kept"))
	if err != nil {
		t.Fatal(err)
	}
	_, tombstones, err := r.DiscardDraftAttachment(t.Context(), "owner", "session", draft.Revision, "absent")
	if !errors.Is(err, engine.ErrNotFound) || len(tombstones) != 0 {
		t.Fatal(err, tombstones)
	}
	current, err := r.GetDraft(t.Context(), "owner", "session")
	if err != nil || current.Revision != draft.Revision || len(current.Attachments) != 1 || current.Attachments[0].ID != "kept" {
		t.Fatal(current, err)
	}
}

func TestAttachmentStageCASIsAtomicWithDraftCleanup(t *testing.T) {
	s, _ := openTestStore(t)
	observationBinding(t, s)
	r := s.Engine()
	ctx := t.Context()
	base, _, err := r.SaveDraftWithAttachments(ctx, "owner", "session", 0, "keep this text", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	var staged, saved engine.Draft
	var stageErr, saveErr error
	go func() {
		defer wg.Done()
		staged, _, stageErr = r.StageDraftAttachment(ctx, "owner", "session", base.Revision, stagedImage("image"))
	}()
	go func() {
		defer wg.Done()
		saved, _, saveErr = r.SaveDraftWithAttachments(ctx, "owner", "session", base.Revision, "other client", nil, true)
	}()
	wg.Wait()
	if stageErr != nil || saveErr != nil || staged.Conflict == saved.Conflict {
		t.Fatal(staged, saved, stageErr, saveErr)
	}
	current, err := r.GetDraft(ctx, "owner", "session")
	if err != nil {
		t.Fatal(err)
	}
	var rows, tombstones int
	if err := s.reader.QueryRow("SELECT COUNT(*),COALESCE(SUM(tombstoned),0) FROM session_attachments WHERE attachment_id='image'").Scan(&rows, &tombstones); err != nil {
		t.Fatal(err)
	}
	if !staged.Conflict {
		if current.Content != "keep this text" || len(current.Attachments) != 1 || rows != 1 || tombstones != 0 {
			t.Fatal(current, rows, tombstones)
		}
	} else if rows != 0 || len(current.Attachments) != 0 {
		t.Fatal("CAS rejection leaked staged metadata", current, rows)
	}
}
func TestAttachmentDiscardPreservesUnresolvedOwnershipAndEnforcesLimit(t *testing.T) {
	s, _ := openTestStore(t)
	observationBinding(t, s)
	r := s.Engine()
	ctx := t.Context()
	draft, _, err := r.StageDraftAttachment(ctx, "owner", "session", 0, stagedImage("shared"))
	if err != nil || draft.Conflict || draft.Content != "" || len(draft.Attachments) != 1 {
		t.Fatal(draft, err)
	}
	// Existing pending attempt ownership survives removing the editable ref.
	seedV2Submit(t, s)
	if _, err := s.writer.Exec("INSERT INTO submit_attempt_attachments(subject_id,session_id,attempt_id,ordinal,attachment_id) VALUES('owner','session','modern',0,'shared')"); err != nil {
		t.Fatal(err)
	}
	discarded, tomb, err := r.DiscardDraftAttachment(ctx, "owner", "session", draft.Revision, "shared")
	if err != nil || discarded.Conflict || len(discarded.Attachments) != 0 || len(tomb) != 0 {
		t.Fatal(discarded, tomb, err)
	}
	for i := 0; i < 8; i++ {
		discarded, _, err = r.StageDraftAttachment(ctx, "owner", "session", discarded.Revision, stagedImage(fmt.Sprintf("image-%d", i)))
		if err != nil || discarded.Conflict {
			t.Fatal(i, err)
		}
	}
	if _, _, err := r.StageDraftAttachment(ctx, "owner", "session", discarded.Revision, stagedImage("ninth")); err == nil {
		t.Fatal("ninth draft attachment admitted")
	}
	stale, _, err := r.DiscardDraftAttachment(ctx, "owner", "session", 0, "shared")
	if err != nil || !stale.Conflict || len(stale.Attachments) != 8 {
		t.Fatal("stale discard changed refs", stale, err)
	}
}
