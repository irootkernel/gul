package composition

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
)

func TestV2AdoptionPreservesUnknownSubmitMaterialAndOriginalScope(t *testing.T) {
	r, db, p, b, selected, _ := adoptionV2Fixture(t)
	ctx := t.Context()
	if err := db.Engine().RecordCreationMode(ctx, "owner", b.ID, "can_edit"); err != nil {
		t.Fatal(err)
	}
	snap, err := provider.ProjectionFromRunV2(p.run, provider.Bound{Binding: b})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Engine().Commit(ctx, "owner", b.ID, engine.Batch{BindingID: b.ControllerBindingID, Snapshot: snap, Health: "READY", EventCursor: "7"}); err != nil {
		t.Fatal(err)
	}
	draft, err := r.Reads.SaveDraft(ctx, "owner", b.ID, 0, "original immutable request")
	if err != nil {
		t.Fatal(err)
	}
	meta, err := db.Presentation().ControllerCredential(ctx, "owner", b.ControllerBindingID)
	if err != nil {
		t.Fatal(err)
	}
	carrier, err := r.Controllers.Resolve(ctx, "owner", b.ControllerBindingID)
	if err != nil {
		t.Fatal(err)
	}
	original := &pb.SubmitTurnRequest{Run: &pb.RunRef{RunId: b.RunID}, Controller: &pb.ControllerCarrierRef{ExpectedControllerId: carrier.ControllerID, ExpectedControllerGeneration: carrier.Generation}, IdempotencyKey: "original-key", Message: draft.Content, WriteIntent: pb.WriteIntent_WRITE_INTENT_WRITE, ExpectedStateRevision: 7}
	rel, digest, err := r.Reads.V2Store.WriteSubmitTurn("old-submit", original)
	if err != nil {
		t.Fatal(err)
	}
	material, err := os.ReadFile(filepath.Join(r.Reads.V2Store.Root, rel))
	if err != nil {
		t.Fatal(err)
	}
	a, created, err := db.Engine().BeginSubmitAttempt(ctx, engine.SubmitAttempt{SubjectID: "owner", SessionID: b.ID, AttemptID: "old-submit", ClientAttemptID: "old-submit-client", ConsumedDraftRevision: draft.Revision, ProviderWorkspaceID: "workspace", RunID: b.RunID, WriteIntent: "write", ExpectedStateRevision: 7, HeadBefore: "7", IdempotencyKey: "original-key", CredentialID: b.ControllerBindingID, ControllerID: carrier.ControllerID, ControllerGen: carrier.Generation, PrincipalRef: "sha256:" + strings.Repeat("a", 64), ReplayRelpath: rel, ReplaySHA256: digest}, draft.Content, nil)
	if err != nil || !created {
		t.Fatal(a, created, err)
	}
	a, _, err = db.Engine().UpdateSubmitAttemptOutcome(ctx, "owner", b.ID, a.AttemptID, "unknown", "none", true, false, "", "", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	newer, err := r.Reads.SaveDraft(ctx, "owner", b.ID, draft.Revision, "newer draft remains")
	if err != nil {
		t.Fatal(err)
	}
	if err = r.AdoptControllerFromPicker(ctx, "owner", b.ID, selectedController(selected)); err != nil {
		t.Fatal(err)
	}
	// This fixture implements no lookup/Submit methods: any new-authority dispatch would panic.
	for _, action := range []string{"CHECK_STATUS", "REPLAY_EXACT"} {
		out, err := r.Reads.ResolveUnknownSubmit(ctx, "owner", b.ID, a.AttemptID, action)
		if err != nil || !out.Attempt.OriginalScopeUnavailable || out.Attempt.ReplayAllowed || out.Attempt.DismissAllowed || out.Attempt.State != "unknown" {
			t.Fatal("old request exposed unusable recovery", out, err)
		}
	}
	retained, err := db.Engine().GetSubmitAttempt(ctx, "owner", b.ID, a.AttemptID)
	if err != nil || retained.CredentialID != a.CredentialID || retained.IdempotencyKey != a.IdempotencyKey || retained.ReplayRelpath != rel || retained.ReplaySHA256 != digest || !retained.Locked {
		t.Fatal("adoption retargeted original material", retained, err)
	}
	after, err := os.ReadFile(filepath.Join(r.Reads.V2Store.Root, rel))
	if err != nil || !bytes.Equal(after, material) {
		t.Fatal("immutable request changed", err)
	}
	gotMeta, err := db.Presentation().ControllerCredential(ctx, "owner", b.ControllerBindingID)
	if err != nil || gotMeta != meta {
		t.Fatal("original credential removed", gotMeta, err)
	}
	gotDraft, err := r.Reads.GetDraft(ctx, "owner", b.ID)
	if err != nil || gotDraft.Revision != newer.Revision || gotDraft.Content != newer.Content {
		t.Fatal("adoption changed newer draft", gotDraft, err)
	}
}
func TestV2AdoptionPreservesUnknownInteractionOriginalScope(t *testing.T) {
	r, db, _, b, selected, _ := adoptionV2Fixture(t)
	ctx := t.Context()
	carrier, err := r.Controllers.Resolve(ctx, "owner", b.ControllerBindingID)
	if err != nil {
		t.Fatal(err)
	}
	a, created, err := db.Engine().BeginInteractionAttempt(ctx, engine.InteractionAttempt{SubjectID: "owner", SessionID: b.ID, WorkspaceID: b.WorkspaceID, ProviderWorkspaceID: "workspace", AttemptID: "original-answer", ClientAttemptID: "original-answer-client", RunID: b.RunID, InteractionID: "question", InteractionKind: "input", IdempotencyKey: "answer-key", CredentialID: b.ControllerBindingID, ControllerID: carrier.ControllerID, ControllerGen: carrier.Generation, PrincipalRef: "sha256:" + strings.Repeat("a", 64), ExpectedInteractionRev: 2, ExpectedRunRev: 7})
	if err != nil || !created {
		t.Fatal(a, created, err)
	}
	a.State = "unknown"
	a.HadUnknown = true
	a, err = db.Engine().UpdateInteractionAttemptOutcome(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.AdoptControllerFromPicker(ctx, "owner", b.ID, selectedController(selected)); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"CHECK_STATUS", "RETRY_SAME_KEY", "REENTER"} {
		out, err := r.Reads.RecoverInteraction(ctx, "owner", b.ID, a.AttemptID, action, engine.ResolveInteractionInput{})
		if err != nil || !out.Attempt.OriginalScopeUnavailable || out.Attempt.RetryAllowed || out.Attempt.ReentryRequired || out.Attempt.State != "unknown" {
			t.Fatal("new binding attempted old authority recovery", out, err)
		}
	}
	retained, err := db.Engine().GetInteractionAttempt(ctx, "owner", b.ID, a.AttemptID)
	if err != nil || retained.CredentialID != a.CredentialID || retained.IdempotencyKey != a.IdempotencyKey || retained.State != "unknown" {
		t.Fatal("original answer was retargeted", retained, err)
	}
}
