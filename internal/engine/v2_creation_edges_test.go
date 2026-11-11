package engine_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"google.golang.org/protobuf/proto"
)

func TestEngineAcceptedCreationChecksOriginalProjectionIdentity(t *testing.T) {
	for _, change := range []string{"run", "workspace", "controller", "generation", "missing"} {
		t.Run(change, func(t *testing.T) {
			store, e, p, _, _, _, _ := newV2EngineHarness(t)
			p.startRunFn = func(context.Context, *pb.StartRunRequest) (*pb.StartRunResponse, error) {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost"))
			}
			created, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "can_edit", ClientAttemptID: "accepted-identity", InitialPrompt: "retained initial prompt"})
			if err != nil || created.Creation.State != "unknown" {
				t.Fatal(err)
			}
			p.lookupOpFn = func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
				return acceptedLookup(q.Operation, "accepted-run", ""), nil
			}
			projection := makeRunProjection("accepted-run", "ws-prov-1", created.Creation.ControllerID, created.Creation.ControllerGen, pb.CreationMode_CREATION_MODE_WRITABLE, 1, "1", pb.RunLifecycle_RUN_LIFECYCLE_IDLE, false)
			p.getRunFn = func(context.Context, *pb.GetRunRequest) (*pb.GetRunResponse, error) {
				run := proto.Clone(projection).(*pb.RunProjection)
				switch change {
				case "run":
					run.RunId = "different"
				case "workspace":
					run.WorkspaceId = "different"
				case "controller":
					run.Controller.ControllerId = "different"
				case "generation":
					run.Controller.Generation++
				case "missing":
					run = nil
				}
				return &pb.GetRunResponse{Run: run}, nil
			}
			if _, err = e.RecoverCreation(t.Context(), "sub-1", "accepted-identity", "CHECK_STATUS"); !errors.Is(err, provider.ErrInvalid) {
				t.Fatal("mismatched accepted projection admitted", err)
			}
			current, err := store.Engine().GetCreationAttempt(t.Context(), "sub-1", "accepted-identity")
			if err != nil || current.State != "unknown" {
				t.Fatal("invalid projection retired original identity")
			}
			bindings, err := store.Engine().Bindings(t.Context())
			if err != nil || len(bindings) != 0 {
				t.Fatal("invalid projection created binding")
			}
			p.getRunFn = func(context.Context, *pb.GetRunRequest) (*pb.GetRunResponse, error) {
				return &pb.GetRunResponse{Run: projection}, nil
			}
			out, err := e.RecoverCreation(t.Context(), "sub-1", "accepted-identity", "CHECK_STATUS")
			if err != nil || out.Session == nil || out.Creation.State != "accepted" || out.Draft == nil || out.Draft.Content != "retained initial prompt" || len(p.submitRequests) != 0 {
				t.Fatal("valid original acceptance did not recover without autosend", err)
			}
		})
	}
}

func writerBusyFailure(op *pb.OperationRef) error {
	err := connect.NewError(connect.CodeFailedPrecondition, errors.New("private provider diagnostics"))
	detail, _ := connect.NewErrorDetail(&pb.DolgoraeErrorDetail{DetailVersion: 2, DolgoraeErrorCode: "WRITER_BUSY", Classification: pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED, Effect: pb.EffectState_EFFECT_STATE_NONE, Action: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT, OperationKind: op.OperationKind, Operation: op, IdempotencyKey: proto.String(op.IdempotencyKey), WriterBusy: &pb.WriterBusyDiagnostic{HolderRunId: proto.String("busy-run"), HolderProfile: proto.String("public-profile")}})
	err.AddDetail(detail)
	return err
}

func TestEngineSafeWriterHolderPersistsForCreationAndSubmit(t *testing.T) {
	for _, kind := range []string{"creation", "submit"} {
		t.Run(kind, func(t *testing.T) {
			_, e, p, reval, ctrl, writeStore, root := newV2EngineHarness(t)
			var clientID, sessionID, attemptID string
			if kind == "creation" {
				p.startRunFn = func(_ context.Context, q *pb.StartRunRequest) (*pb.StartRunResponse, error) {
					principal, _ := provider.PrincipalRef(q.Controller.ExpectedControllerId, "inst-1", "interactive_client", "sub-1")
					return nil, writerBusyFailure(provider.StartRunOperationRef(principal, "ws-prov-1", q.IdempotencyKey, 1))
				}
				out, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "can_edit", ClientAttemptID: "holder-create"})
				if err != nil || out.Creation.HolderRunID != "busy-run" || out.Creation.HolderProfile != "public-profile" {
					t.Fatal("creation lost safe holder", err)
				}
				clientID = out.Creation.ClientAttemptID
			} else {
				created := bindEdgeSession(t, e, p)
				sessionID = created.Session.ID
				d, err := e.SaveDraft(t.Context(), "sub-1", sessionID, 0, "holder draft")
				if err != nil {
					t.Fatal(err)
				}
				p.submitTurnFn = func(_ context.Context, q *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) {
					principal, _ := provider.PrincipalRef(q.Controller.ExpectedControllerId, "inst-1", "interactive_client", "sub-1")
					return nil, writerBusyFailure(provider.SubmitTurnOperationRef(principal, "ws-prov-1", "edge-run", q.IdempotencyKey, 1))
				}
				out, err := e.Submit(t.Context(), "sub-1", sessionID, d.Revision, "holder-submit", "")
				if err != nil || out.Attempt.HolderRunID != "busy-run" || out.Attempt.HolderProfile != "public-profile" {
					t.Fatal("submit lost safe holder", err)
				}
				attemptID = out.Attempt.AttemptID
			}
			reopened, err := storage.Open(t.Context(), filepath.Join(root, "gul.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			other := engine.New(reopened.Engine(), nil, nil, nil)
			other.AttachV2(p, writeStore, reval, ctrl, nil, filepath.Join(root, "provisioning-input.json"))
			if kind == "creation" {
				got, err := reopened.Engine().GetCreationAttempt(t.Context(), "sub-1", clientID)
				if err != nil || got.HolderRunID != "busy-run" || got.HolderProfile != "public-profile" {
					t.Fatal("persisted creation holder missing")
				}
			} else {
				got, err := reopened.Engine().GetSubmitAttempt(t.Context(), "sub-1", sessionID, attemptID)
				if err != nil || got.HolderRunID != "busy-run" || got.HolderProfile != "public-profile" {
					t.Fatal("persisted submit holder missing")
				}
			}
		})
	}
}

func TestEngineLegacyManualAnnotationAllowsOnlyExplicitNewWork(t *testing.T) {
	store, e, p, _, _, _, root := newV2EngineHarness(t)
	created := bindEdgeSession(t, e, p)
	db, err := sql.Open("sqlite", filepath.Join(root, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.ExecContext(t.Context(), "INSERT INTO submit_attempts VALUES('legacy-manual','sub-1',?,'legacy-key','legacy-digest','1','1','manual','now')", created.Session.ID); err != nil {
		t.Fatal(err)
	}
	summary, err := store.Engine().Get(t.Context(), "sub-1", created.Session.ID)
	if err != nil || !summary.ManualResolution || e.SendEligible(summary, nil) {
		t.Fatal("legacy review was not required before acknowledgement")
	}
	if _, err = db.ExecContext(t.Context(), `INSERT INTO provider_operation_attempts VALUES('legacy-manual','sub-1','SubmitTurn',?,NULL,0,'[]','outcome_unknown','now')`, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(t.Context(), `INSERT INTO mutation_attempt_details(operation_id,target_ref,deadline_at,reconciliation_route) SELECT 'legacy-manual',run_id,'now','manual' FROM primary_session_bindings WHERE subject_id='sub-1' AND session_id=?`, created.Session.ID); err != nil {
		t.Fatal(err)
	}
	lookups, submits := len(p.lookupRequests), len(p.submitRequests)
	annotated, err := e.ResolveUnknownSubmit(t.Context(), "sub-1", created.Session.ID, "legacy-manual", "DISMISS_REFUSED")
	if err != nil || annotated.Attempt.State != "retired" || annotated.Attempt.ReplayAllowed || annotated.Session.ManualResolution {
		t.Fatal("non-authoritative annotation did not release only the local review fence", err)
	}
	if len(p.lookupRequests) != lookups || len(p.submitRequests) != submits {
		t.Fatal("annotation dispatched or reconciled unsupported work")
	}
	var key, digest, state string
	if err := db.QueryRowContext(t.Context(), "SELECT idempotency_key,request_digest,state FROM submit_attempts WHERE attempt_id='legacy-manual'").Scan(&key, &digest, &state); err != nil {
		t.Fatal(err)
	}
	if key != "legacy-key" || digest != "legacy-digest" || state != "retired" {
		t.Fatal("annotation replaced original identity or invented acceptance")
	}
	if err := db.QueryRowContext(t.Context(), "SELECT state FROM provider_operation_attempts WHERE operation_id='legacy-manual'").Scan(&state); err != nil || state != "outcome_unknown" {
		t.Fatal("local annotation changed the original provider outcome", state, err)
	}
	_, open, err := e.ListSessionSubmitAttempts(t.Context(), "sub-1", created.Session.ID)
	if err != nil || !e.SendEligible(annotated.Session, open) {
		t.Fatal("acknowledged legacy review permanently blocked new work", err)
	}
	draft, err := e.SaveDraft(t.Context(), "sub-1", created.Session.ID, 0, "a distinct new task")
	if err != nil {
		t.Fatal(err)
	}
	p.submitTurnFn = func(_ context.Context, q *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) {
		if q.IdempotencyKey == "legacy-key" || q.Message != "a distinct new task" {
			t.Fatal("new work replayed the uncertain original")
		}
		return &pb.SubmitTurnAccepted{AcceptedTurn: &pb.TurnProjection{TurnId: "edge-turn", RunId: "edge-run"}}, nil
	}
	sent, err := e.Submit(t.Context(), "sub-1", created.Session.ID, draft.Revision, "explicit-new-work", "")
	if err != nil || sent.Attempt.State != "accepted" || len(p.submitRequests) != submits+1 {
		t.Fatal("explicit new work failed normal admission", err)
	}
}

func TestEngineLateV2AttachmentReclaimsOnlyUnownedMaterial(t *testing.T) {
	store, e, p, reval, ctrl, writeStore, root := newV2EngineHarness(t)
	early := engine.New(store.Engine(), nil, nil, nil)
	if err := early.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer early.Stop(context.Background())
	created := bindEdgeSession(t, e, p)
	data := []byte("retained attachment bytes")
	sum := sha256.Sum256(data)
	if _, err := writeStore.WriteAttachment("tomb.png", data); err != nil {
		t.Fatal(err)
	}
	if err := store.Engine().StageAttachment(t.Context(), "sub-1", created.Session.ID, engine.Attachment{ID: "tomb", RelativeName: "tomb.png", MediaType: "image/png", ByteLength: uint64(len(data)), SHA256: hex.EncodeToString(sum[:]), Detail: "auto"}); err != nil {
		t.Fatal(err)
	}
	d, err := e.SaveDraftWithAttachments(t.Context(), "sub-1", created.Session.ID, 0, "draft", []string{"tomb"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.SaveDraftWithAttachments(t.Context(), "sub-1", created.Session.ID, d.Revision, "", nil, true); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash/failed unlink after the logical tombstone committed.
	if _, err = writeStore.WriteAttachment("tomb.png", data); err != nil {
		t.Fatal(err)
	}
	orphan, _, err := writeStore.WriteInitialDraft("orphan", "orphan private input")
	if err != nil {
		t.Fatal(err)
	}
	p.startRunFn = func(context.Context, *pb.StartRunRequest) (*pb.StartRunResponse, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost"))
	}
	pending, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "can_edit", ClientAttemptID: "retain-open", InitialPrompt: "retained private initial"})
	if err != nil || pending.Creation.State != "unknown" {
		t.Fatal(err)
	}
	early.AttachV2(p, writeStore, reval, ctrl, nil, filepath.Join(root, "provisioning-input.json"))
	if err = early.RecoverV2Material(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{orphan, "attachments/tomb.png"} {
		if _, err = os.Stat(filepath.Join(writeStore.Root, rel)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("late attachment did not reclaim unowned material")
		}
	}
	for _, rel := range []string{pending.Creation.ReplayRelpath, pending.Creation.InitialDraftRelpath} {
		if _, err = os.Stat(filepath.Join(writeStore.Root, rel)); err != nil {
			t.Fatal("cleanup deleted open-attempt ownership")
		}
	}
	if text, err := writeStore.ReadInitialDraft(pending.Creation.InitialDraftRelpath, pending.Creation.InitialDraftSHA256); err != nil || !strings.Contains(text, "retained private initial") {
		t.Fatal("retained bytes changed")
	}
}
