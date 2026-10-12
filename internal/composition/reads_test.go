package composition

import (
	"bytes"
	"connectrpc.com/connect"
	"context"
	"errors"
	"github.com/google/uuid"
	gulv1 "github.com/rootkernel/gul/api/generated/go/gul/v1"
	"github.com/rootkernel/gul/api/generated/go/gul/v1/gulv1connect"
	"github.com/rootkernel/gul/internal/app"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	"github.com/rootkernel/gul/contract/scenario"
	"github.com/rootkernel/gul/internal/action"
	"github.com/rootkernel/gul/internal/controller"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/reconnect"
	"github.com/rootkernel/gul/internal/session"
	"github.com/rootkernel/gul/internal/storage"
	"google.golang.org/protobuf/proto"
)

type countedCarriers struct{ calls atomic.Int32 }

func (c *countedCarriers) Resolve(context.Context, string, string) (session.Carrier, error) {
	c.calls.Add(1)
	return session.Carrier{}, context.Canceled
}
func TestRuntimeLeavesClosedBackgroundReadsToSingleEngine(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../storage/testdata/v12.golden.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "gul.sqlite")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.Engine().Commit(t.Context(), "golden-subject", "golden-session", engine.Batch{Snapshot: provider.Snapshot{Mode: "read_only", Closed: true, At: time.Now().UTC()}, Health: "READY", TimelineCursor: "0", EventCursor: "0"}); err != nil {
		t.Fatal(err)
	}
	source := scenario.NewRealtime()
	caps, err := source.GetCapabilities(t.Context(), &publicv1.GetCapabilitiesRequest{MinimumProtocolVersion: 1, MaximumProtocolVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	carriers := &countedCarriers{}
	r, err := NewQualified(store, Config{Port: source, Carriers: carriers}, caps)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := r.Stop(ctx); err != nil {
			t.Fatal(err)
		}
	}()
	time.Sleep(1200 * time.Millisecond)
	if calls := carriers.calls.Load(); calls != 0 {
		t.Fatal("legacy global synchronization still reads closed carrier", calls)
	}
}

type readLifecycleAuthorization struct{}

func (readLifecycleAuthorization) Authorize(_ context.Context, p app.Principal) error {
	if p.Subject != "read-lifecycle-subject" {
		return app.ErrAccessDenied
	}
	return nil
}

type readLifecycleSource struct {
	*scenario.Harness
	available         atomic.Bool
	submits           atomic.Int32
	instance, subject string
}

func (p *readLifecycleSource) SubmitTurn(ctx context.Context, q *publicv1.SubmitTurnRequest) (*publicv1.SubmitTurnAccepted, error) {
	p.submits.Add(1)
	return p.Harness.SubmitTurn(ctx, q)
}

func (p *readLifecycleSource) Ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.available.Load() {
		return reconnect.ErrUnavailable
	}
	return nil
}
func (p *readLifecycleSource) GetRun(ctx context.Context, q *publicv1.GetRunRequest) (*publicv1.GetRunResponse, error) {
	if err := p.Ready(ctx); err != nil {
		return nil, err
	}
	out, err := p.Harness.GetRun(ctx, q)
	if err == nil {
		out.Run.Controller.InstanceId = p.instance
		out.Run.Controller.SubjectId = proto.String(p.subject)
	}
	return out, err
}
func TestRetainedV1CheckedActionsFollowCommittedEngineLifecycle(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	home, work, inputs := filepath.Join(root, "home"), filepath.Join(root, "workspace"), filepath.Join(root, "inputs")
	for _, dir := range []string{home, work, inputs} {
		if err = os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	store, err := storage.Open(t.Context(), filepath.Join(root, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const subject = "read-lifecycle-subject"
	if err = store.Auth().CreateAccount(t.Context(), subject, time.Now()); err != nil {
		t.Fatal(err)
	}
	source := &readLifecycleSource{Harness: scenario.NewRealtime(), subject: subject}
	source.available.Store(true)
	caps, err := source.GetCapabilities(t.Context(), &publicv1.GetCapabilitiesRequest{MinimumProtocolVersion: 1, MaximumProtocolVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	carriers, err := controller.New(t.Context(), store, home, []string{work}, caps)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := carriers.Create(t.Context(), subject, "preprovisioned")
	if err != nil {
		t.Fatal(err)
	}
	carrier, err := carriers.Resolve(t.Context(), subject, meta.BindingID)
	if err != nil {
		t.Fatal(err)
	}
	source.instance = meta.InstanceID
	if err = source.RegisterController(scenario.ControllerSpec{ID: carrier.ControllerID, Generation: 1, CarrierPath: carrier.AbsolutePath, OrchestrationLaunch: true, PolicyName: "preprovisioned"}); err != nil {
		t.Fatal(err)
	}
	config := Config{Port: source, Carriers: carriers, Roots: []string{work}, InputRoot: inputs}
	r, err := NewQualified(store, config, caps)
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.Workspaces.RegisterFromAllowlistPath(t.Context(), subject, "root-1", ".")
	if err != nil {
		t.Fatal(err)
	}
	bind := func(key string) session.Binding {
		t.Helper()
		bindingMeta, bindingCarrier := meta, carrier
		if key == "after-start" {
			bindingMeta, err = carriers.Create(t.Context(), subject, "preprovisioned")
			if err != nil {
				t.Fatal(err)
			}
			bindingCarrier, err = carriers.Resolve(t.Context(), subject, bindingMeta.BindingID)
			if err != nil || bindingMeta.InstanceID != source.instance {
				t.Fatal("fixture controller identity", err)
			}
			if err = source.RegisterController(scenario.ControllerSpec{ID: bindingCarrier.ControllerID, Generation: 1, CarrierPath: bindingCarrier.AbsolutePath, OrchestrationLaunch: true, PolicyName: "preprovisioned"}); err != nil {
				t.Fatal(err)
			}
		}
		out, e := source.StartRun(t.Context(), &publicv1.StartRunRequest{Workspace: &publicv1.WorkspaceRef{AbsolutePath: work, ExpectedWorkspaceId: w.ProviderID}, Controller: &publicv1.ControllerCarrierRef{AbsoluteFilePath: bindingCarrier.AbsolutePath, ExpectedControllerId: bindingCarrier.ControllerID, ExpectedControllerGeneration: 1}, IdempotencyKey: key, ProfileName: "default", ControlMode: publicv1.ControlMode_CONTROL_MODE_DIRECT_INTERACTIVE, ExecutionLane: publicv1.ExecutionLane_EXECUTION_LANE_DEDICATED, Purpose: publicv1.PurposeKind_PURPOSE_KIND_INTERACTIVE})
		if e != nil {
			t.Fatal(e)
		}
		b, e := r.Sessions.BindPrimary(t.Context(), subject, w.ID, out.Run.RunId, bindingMeta.BindingID)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	first := bind("before-start")
	if err = r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := r.Stop(ctx); err != nil {
			t.Fatal(err)
		}
	}()
	waitHealth := func(b session.Binding, health string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			s, e := store.Engine().Get(t.Context(), subject, b.ID)
			if e == nil && s.Health == health {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("engine health never %s", health)
	}
	check := func(b session.Binding) {
		t.Helper()
		waitHealth(b, "READY")
		v, e := r.actions.Evaluate(t.Context(), subject, b.ID, action.Request{Intent: action.IntentRead, CloseIntent: action.NoCloseIntent})
		if e != nil || !v.Flags.CanSubmitRead {
			t.Fatal("committed engine failed retained checked v1 action", v, e)
		}
		if !r.runReady(t.Context(), subject, b.RunID) || !r.ReconnectState(subject, b.ID).Ready {
			t.Fatal("retained readiness projection")
		}
		delivery, err := store.Observation().ReadDelivery(t.Context(), subject, b.ID, 0)
		if err != nil || delivery.Head == 0 {
			t.Fatal("engine commits did not reach retained v1 events", delivery, err)
		}
	}

	check(first)
	core := app.NewCore(app.Dependencies{Provider: source, Persistence: store, Authorization: readLifecycleAuthorization{}})
	if err = core.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer core.Stop(context.Background())
	features := r.Features(core)
	principal := func(context.Context) (app.Principal, error) { return app.Principal{Subject: subject}, nil }
	features.Direct.Principal = principal
	features.Events.Principal = principal
	send := func() {
		t.Helper()
		out, e := features.Direct.Submit(t.Context(), connect.NewRequest(&gulv1.SubmitRequest{SessionId: first.ID, AttemptId: uuid.NewString(), Text: "retained v1 fixture", WriteIntent: gulv1.ActionWriteIntent_ACTION_WRITE_INTENT_READ}))
		if e != nil || out.Msg.Outcome != gulv1.SubmitOutcome_SUBMIT_OUTCOME_ACCEPTED {
			t.Fatal("fixture v1 submit", out, e)
		}
	}
	waitState := func(active bool, pending uint32) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			v, e := store.Engine().Get(t.Context(), subject, first.ID)
			if e == nil && v.Snapshot.Active == active && v.Snapshot.Pending == pending {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("v1-only actor did not observe active=%v pending=%d", active, pending)
	}
	// No v2 Focus or v1 event subscription: acceptance must wake the idle actor.
	time.Sleep(150 * time.Millisecond)
	send()
	waitState(true, 0)
	if err = source.CompleteTurn(first.RunID, publicv1.TurnStatus_TURN_STATUS_COMPLETED); err != nil {
		t.Fatal(err)
	}
	waitState(false, 0)
	_, eventsHandler := gulv1connect.NewClientEventServiceHandler(features.Events)
	server := httptest.NewServer(eventsHandler)
	defer server.Close()
	watchCtx, cancelWatch := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelWatch()
	stream, err := gulv1connect.NewClientEventServiceClient(server.Client(), server.URL).WatchClientEvents(watchCtx, connect.NewRequest(&gulv1.WatchClientEventsRequest{SessionId: first.ID}))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if !stream.Receive() {
		t.Fatal(stream.Err())
	}
	head := stream.Msg().DeliverySequence
	// A v1-only watched session remains observed even after it returns to idle.
	send()
	waitState(true, 0)
	if err = source.CompleteTurn(first.RunID, publicv1.TurnStatus_TURN_STATUS_COMPLETED); err != nil {
		t.Fatal(err)
	}
	waitState(false, 0)
	if err = source.OpenInteraction(first.RunID, &publicv1.ControllerInteraction{Summary: &publicv1.InteractionSummary{InteractionId: "v1-approval", Kind: publicv1.InteractionKind_INTERACTION_KIND_COMMAND_EXECUTION_APPROVAL}, ResponseSchemaId: "dolgorae.interaction.command-approval/v1", Decisions: []publicv1.InteractionDecision{publicv1.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE, publicv1.InteractionDecision_INTERACTION_DECISION_DECLINE, publicv1.InteractionDecision_INTERACTION_DECISION_CANCEL}, Payload: &publicv1.ControllerInteraction_CommandApproval{CommandApproval: &publicv1.CommandApprovalInteraction{Title: "Approval", Message: "Allow fixture command?", Command: []string{"printf", "fixture"}, Cwd: &publicv1.PathProjection{Value: &publicv1.PathProjection_Utf8Path{Utf8Path: work}}}}}); err != nil {
		t.Fatal(err)
	}
	waitState(false, 1)
	if !stream.Receive() || stream.Msg().DeliverySequence <= head || stream.Msg().Kind != gulv1.ClientEventKind_CLIENT_EVENT_KIND_PROJECTION_INVALIDATED {
		t.Fatal("ongoing v1 engine event", stream.Err())
	}
	if _, err = source.ResolveInteraction(t.Context(), &publicv1.ResolveInteractionRequest{Run: &publicv1.RunRef{Workspace: &publicv1.WorkspaceRef{AbsolutePath: work, ExpectedWorkspaceId: w.ProviderID}, RunId: first.RunID}, Controller: &publicv1.ControllerCarrierRef{AbsoluteFilePath: carrier.AbsolutePath, ExpectedControllerId: carrier.ControllerID, ExpectedControllerGeneration: 1}, InteractionId: "v1-approval", IdempotencyKey: "fixture-clear-approval", ResponseJson: []byte(`{"decision":"accept_once"}`)}); err != nil {
		t.Fatal(err)
	}
	waitState(false, 0)
	cancelWatch()
	_ = stream.Close()
	second := bind("after-start")
	check(second)
	source.available.Store(false)
	if err = r.Reads.Focus(t.Context(), subject, "fixture-tab", []string{first.ID}, true); err != nil {
		t.Fatal(err)
	}
	waitHealth(first, "OFFLINE")
	v, e := r.actions.Evaluate(t.Context(), subject, first.ID, action.Request{Intent: action.IntentRead, CloseIntent: action.NoCloseIntent})
	if e != nil || !v.Flags.RequiresFreshSnapshot || r.runReady(t.Context(), subject, first.RunID) {
		t.Fatal("provider loss left retained gate open", v, e)
	}
	source.available.Store(true)
	if err = r.Reads.Focus(t.Context(), subject, "fixture-tab", []string{first.ID}, true); err != nil {
		t.Fatal(err)
	}
	check(first)
	if _, _, e = r.actions.ReadState(t.Context(), "foreign", first.ID, action.Request{Intent: action.IntentRead, CloseIntent: action.NoCloseIntent}); e == nil {
		t.Fatal("foreign retained read")
	}
	if err = r.Reads.Focus(t.Context(), subject, "fixture-tab", nil, false); err != nil {
		t.Fatal(err)
	}
	var picture bytes.Buffer
	if err = png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "picture.png"), picture.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	images := []*gulv1.SubmitImage{{WorkspaceId: w.ID, RelativePath: "picture.png", Detail: "auto"}}
	waitInputs := func(count int) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			entries, e := os.ReadDir(inputs)
			if e == nil && len(entries) == count {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("input staging directories never settled to %d", count)
	}
	// Exercise more than the global staging capacity through the running host.
	for n := 0; n < 17; n++ {
		out, e := features.Direct.Submit(t.Context(), connect.NewRequest(&gulv1.SubmitRequest{SessionId: first.ID, AttemptId: uuid.NewString(), Text: "image fixture", WriteIntent: gulv1.ActionWriteIntent_ACTION_WRITE_INTENT_READ, Images: images}))
		if e != nil || out.Msg.Outcome != gulv1.SubmitOutcome_SUBMIT_OUTCOME_ACCEPTED {
			t.Fatal("image submit", n, out, e)
		}
		waitState(true, 0)
		waitInputs(1)
		if err = source.CompleteTurn(first.RunID, publicv1.TurnStatus_TURN_STATUS_COMPLETED); err != nil {
			t.Fatal(err)
		}
		waitState(false, 0)
		waitInputs(0)
	}
	time.Sleep(300 * time.Millisecond)
	beforeSubmits := source.submits.Load()
	if err = source.FaultNext("SubmitTurn", scenario.AfterCommit, connect.NewError(connect.CodeUnavailable, errors.New("fixture lost response"))); err != nil {
		t.Fatal(err)
	}
	unknown, err := features.Direct.Submit(t.Context(), connect.NewRequest(&gulv1.SubmitRequest{SessionId: first.ID, AttemptId: uuid.NewString(), Text: "retained unknown fixture", WriteIntent: gulv1.ActionWriteIntent_ACTION_WRITE_INTENT_READ, Images: images}))
	if err != nil || unknown.Msg.Outcome != gulv1.SubmitOutcome_SUBMIT_OUTCOME_UNKNOWN {
		t.Fatal("fixture unknown submit", unknown, err)
	}
	waitState(true, 0)
	if source.submits.Load() != beforeSubmits+1 {
		t.Fatal("observation wake replayed a mutation")
	}
	if err = source.CompleteTurn(first.RunID, publicv1.TurnStatus_TURN_STATUS_COMPLETED); err != nil {
		t.Fatal(err)
	}
	waitState(false, 0)
	waitInputs(1) // Idle cannot settle an unknown Submit outcome.
	if err = r.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	ref := &publicv1.RunRef{Workspace: &publicv1.WorkspaceRef{AbsolutePath: work, ExpectedWorkspaceId: w.ProviderID}, RunId: first.RunID}
	current, err := source.GetRun(t.Context(), &publicv1.GetRunRequest{Run: ref})
	if err != nil {
		t.Fatal(err)
	}
	_, err = source.CloseRun(t.Context(), &publicv1.CloseRunRequest{Run: ref, Controller: &publicv1.ControllerCarrierRef{AbsoluteFilePath: carrier.AbsolutePath, ExpectedControllerId: carrier.ControllerID, ExpectedControllerGeneration: 1}, ExpectedStateRevision: current.Run.StateRevision})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatal("expected pending close", err)
	}
	if err = source.SetCloseProgress(first.RunID, publicv1.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED); err != nil {
		t.Fatal(err)
	}
	r, err = NewQualified(store, config, caps)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitInputs(0) // Checked closure also settles the prior host's files.
}
