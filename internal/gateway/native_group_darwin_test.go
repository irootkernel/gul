//go:build native_gate_b && !release && darwin

package gateway

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"

	"connectrpc.com/connect"
	old "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

func TestNativeGroupCaptureCorrelatesOnlyReadOnlyRoot(t *testing.T) {
	spec := nativeGroupSpec{Schema: "gul.native-group-spec/v1", Approval: strings.Repeat("a", 64),
		Request: strings.Repeat("b", 64), H3: NativeSpecialistSHA256, Workspace: "/private/tmp/case/workspace", WorkspaceID: "workspace"}
	request := &pb.StartRunRequest{Workspace: &pb.WorkspaceRef{AbsolutePath: spec.Workspace, ExpectedWorkspaceId: spec.WorkspaceID},
		Controller: &pb.ControllerCarrierRef{ExpectedControllerId: "root"}, IdempotencyKey: "start",
		RequestedMode: pb.CreationMode_CREATION_MODE_READ_ONLY}
	response := &pb.StartRunResponse{Context: &pb.ResponseContext{ServerInstanceId: "server"},
		Run: &pb.RunProjection{RunId: "root", WorkspaceId: "workspace"}, IdempotencyKey: "start"}
	if !nativeGroupMatches(spec, request, response, "server") {
		t.Fatal("matching accepted Root refused")
	}
	for _, mutate := range []func(*pb.StartRunRequest, *pb.StartRunResponse){
		func(q *pb.StartRunRequest, _ *pb.StartRunResponse) {
			q.RequestedMode = pb.CreationMode_CREATION_MODE_WRITABLE
		},
		func(q *pb.StartRunRequest, _ *pb.StartRunResponse) { q.Controller = nil },
		func(q *pb.StartRunRequest, _ *pb.StartRunResponse) { q.Workspace.ExpectedWorkspaceId = "other" },
		func(q *pb.StartRunRequest, _ *pb.StartRunResponse) { q.Workspace.AbsolutePath += "/other" },
		func(q *pb.StartRunRequest, _ *pb.StartRunResponse) { q.IdempotencyKey = "" },
		func(_ *pb.StartRunRequest, r *pb.StartRunResponse) { r.Run.RunId = "" },
		func(_ *pb.StartRunRequest, r *pb.StartRunResponse) { r.Run.WorkspaceId = "other" },
		func(_ *pb.StartRunRequest, r *pb.StartRunResponse) { r.IdempotencyKey = "other" },
		func(_ *pb.StartRunRequest, r *pb.StartRunResponse) { r.Context.ServerInstanceId = "replacement" },
	} {
		q, r := proto.Clone(request).(*pb.StartRunRequest), proto.Clone(response).(*pb.StartRunResponse)
		mutate(q, r)
		if nativeGroupMatches(spec, q, r, "server") {
			t.Fatal("uncorrelated StartRun armed Group worker")
		}
	}
	if nativeGroupMatches(spec, nil, nil, "server") {
		t.Fatal("missing accepted StartRun armed Group worker")
	}
}

func TestNativeGroupWorkerJoinsChannelLifetimeAndClearsRefsWithoutRearm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		c := &client{lifetime: ctx, cancel: cancel, transport: &http.Transport{}}
		state := &nativeGroupState{carrier: &pb.ControllerCarrierRef{AbsoluteFilePath: "/opaque"},
			root: &pb.RunRef{RunId: "root"}}
		entered := make(chan struct{})
		stopped := make(chan struct{})
		if !c.startNativeGroup(state, func(ctx context.Context) {
			close(entered)
			<-ctx.Done()
			close(stopped)
		}) {
			t.Fatal("first capture refused")
		}
		<-entered
		if c.startNativeGroup(&nativeGroupState{}, func(context.Context) { t.Error("rearmed") }) {
			t.Fatal("duplicate capture rearmed")
		}
		c.close(context.Background())
		select {
		case <-stopped:
		default:
			t.Fatal("channel close did not join capture worker")
		}
		if state.carrier != nil || state.root != nil {
			t.Fatal("completed worker retained opaque Root references")
		}
		if c.startNativeGroup(&nativeGroupState{}, func(context.Context) { t.Error("closed capture started") }) {
			t.Fatal("closed channel capture admitted")
		}
	})
}

func TestNativeGroupNestedAdmissionValidatesAfterMutationSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c := &client{lifetime: ctx, mutations: make(chan struct{}, 1), server: "server"}
		c.mutations <- struct{}{}
		var validates, invokes atomic.Int32
		var revoked atomic.Bool
		g := New(Config{})
		g.SetCarrierValidator(func(_ context.Context, method string, ref *old.ControllerCarrierRef, allocation *old.StartRunRequest) error {
			validates.Add(1)
			if method != "GroupService.AssignGroup" || ref.ExpectedControllerId != "root" || allocation != nil {
				t.Error("normal host validator arguments differ")
			}
			if revoked.Load() {
				return ErrIdentity
			}
			return nil
		})
		request := &pb.AssignGroupRequest{Admission: &pb.KeyedAdmission{
			Controller: &pb.ControllerCarrierRef{ExpectedControllerId: "root"}, IdempotencyKey: "assign"}}
		done := make(chan error, 1)
		go func() {
			_, err := nativeGroupMutation(ctx, g, c, "GroupService.AssignGroup", request,
				func(context.Context, *connect.Request[pb.AssignGroupRequest]) (*connect.Response[pb.AssignGroupResponse], error) {
					invokes.Add(1)
					return connect.NewResponse(&pb.AssignGroupResponse{Context: &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: "server"}}), nil
				})
			done <- err
		}()
		synctest.Wait() // Worker is durably blocked on the full mutation slot.
		if validates.Load() != 0 || invokes.Load() != 0 {
			t.Fatal("nested admission validated/dispatched before acquiring its slot")
		}
		revoked.Store(true)
		<-c.mutations
		if err := <-done; !errors.Is(err, ErrIdentity) || validates.Load() != 1 || invokes.Load() != 0 {
			t.Fatal("revoked Root dispatched after its slot became available", err)
		}
	})
}

func TestNativeGroupSynthesisLookupWaitsForOriginalAcceptedPublication(t *testing.T) {
	receipt := &pb.OperationReceipt{Operation: &pb.OperationRef{OperationKind: pb.OperationKind_OPERATION_KIND_ASSIGN_SYNTHESIS, IdempotencyKey: "original"},
		ReceiptId: "receipt", AcceptedInputDigest: "input", Subjects: &pb.SubjectIdentities{TaskId: proto.String("task"), MemberId: proto.String("member")}}
	accepted := &pb.AssignSynthesisResponse{Receipt: receipt, Task: &pb.TaskProjection{TaskId: "task", MemberId: "member"}}
	lookup := &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Accepted{Accepted: &pb.AcceptedOperation{Receipt: proto.Clone(receipt).(*pb.OperationReceipt)}}}
	for _, outcome := range []pb.OperationOutcome{pb.OperationOutcome_OPERATION_OUTCOME_PENDING, pb.OperationOutcome_OPERATION_OUTCOME_RUNNING, pb.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
		pb.OperationOutcome_OPERATION_OUTCOME_FAILED, pb.OperationOutcome_OPERATION_OUTCOME_CANCELLED, pb.OperationOutcome_OPERATION_OUTCOME_EXPIRED, pb.OperationOutcome_OPERATION_OUTCOME_UNKNOWN} {
		lookup.GetAccepted().CurrentOutcome = outcome
		done, err := nativeGroupSynthesisLookup(accepted, lookup)
		pending := outcome == pb.OperationOutcome_OPERATION_OUTCOME_PENDING || outcome == pb.OperationOutcome_OPERATION_OUTCOME_RUNNING
		if done != (outcome == pb.OperationOutcome_OPERATION_OUTCOME_COMPLETED) || (err == nil) != (pending || done) {
			t.Fatal("lookup outcome misclassified", outcome, done, err)
		}
	}
	lookup.GetAccepted().CurrentOutcome = pb.OperationOutcome_OPERATION_OUTCOME_COMPLETED
	for _, mutate := range []func(*pb.OperationReceipt){
		func(r *pb.OperationReceipt) { r.Operation.IdempotencyKey = "new" },
		func(r *pb.OperationReceipt) { r.Subjects.TaskId = proto.String("other") },
		func(r *pb.OperationReceipt) { r.Subjects.MemberId = proto.String("other") },
		func(r *pb.OperationReceipt) { r.AcceptedInputDigest = "other" },
		func(r *pb.OperationReceipt) { r.ReceiptId = "other" },
	} {
		changed := proto.Clone(lookup).(*pb.LookupOperationResponse)
		mutate(changed.GetAccepted().Receipt)
		if _, err := nativeGroupSynthesisLookup(accepted, changed); err == nil {
			t.Fatal("foreign operation publication admitted")
		}
	}
	if _, err := nativeGroupSynthesisLookup(accepted, &pb.LookupOperationResponse{}); err == nil {
		t.Fatal("absent/unresolved operation admitted")
	}
}

func TestNativeGroupFreshSessionCountsRootPrimaryAndRejectsSpecialists(t *testing.T) {
	root := &pb.RunRef{RunId: "root", Workspace: &pb.WorkspaceRef{AbsolutePath: "/fixture", ExpectedWorkspaceId: "workspace"}}
	response := &pb.GetOrchestratedSessionResponse{Session: &pb.OrchestratedSessionProjection{
		SessionId: "actual-session", PrimaryRun: root, NonretiredMemberCount: 1}}
	if !nativeGroupFreshSession(response, root, "actual-session") {
		t.Fatal("fresh Root-only public Session refused")
	}
	for _, count := range []uint64{0, 2, 3} {
		response.Session.NonretiredMemberCount = count
		if nativeGroupFreshSession(response, root, "actual-session") {
			t.Fatal("missing Root or existing Specialist admitted", count)
		}
	}
	response.Session.NonretiredMemberCount = 1
	if nativeGroupFreshSession(response, root, "native-other") {
		t.Fatal("different native/public Session admitted")
	}
	response.Session.PrimaryRun = &pb.RunRef{RunId: "other", Workspace: root.Workspace}
	if nativeGroupFreshSession(response, root, "actual-session") {
		t.Fatal("different actual Root admitted")
	}
}

func TestNativeGroupPaginationJoinsActualCoverageWithoutLosingSnapshot(t *testing.T) {
	assignment := &pb.GroupAssignmentIdentity{Schema: "dolgorae.group-assignment/v1", ScopeKind: "orchestrated_session", ScopeRef: "scope"}
	projection := &pb.GroupProjection{GroupId: "group", GroupAssignmentDigest: "digest", Assignment: assignment, SourceRevision: 7}
	full := &pb.CollectGroupResponse{Group: projection}
	pages := []*pb.CollectGroupResponse{}
	for _, key := range []string{"a", "b"} {
		source := &pb.GroupSource{EntryKey: key, WorkerRef: proto.String("member"), TaskRef: proto.String("task-" + key),
			AcceptedTaskDigest: proto.String("accepted-" + key), RoleSnapshotDigest: proto.String("role"),
			AgentConfigurationDigest: proto.String("config"), State: pb.TaskOutcome_TASK_OUTCOME_COMPLETED}
		result := &pb.CompleteResult{ResultId: "result-" + key, Identity: &pb.CompleteResultIdentity{Source: &pb.ResultSource{TaskRef: "task-" + key}}}
		page := &pb.CollectGroupResponse{Group: proto.Clone(projection).(*pb.GroupProjection), Results: []*pb.CompleteResult{result}}
		page.Group.Coverage = []*pb.GroupSource{source}
		pages = append(pages, page)
		full.Group.Coverage = append(full.Group.Coverage, source)
		full.Results = append(full.Results, result)
	}
	pages[0].NextPageCursor = proto.String("page2")
	if !nativeGroupPages(full, pages[0], pages[1]) {
		t.Fatal("valid per-page coverage refused")
	}
	for _, mutate := range []func(*pb.CollectGroupResponse, *pb.CollectGroupResponse){
		func(a, b *pb.CollectGroupResponse) {
			b.Group.Coverage[0] = proto.Clone(a.Group.Coverage[0]).(*pb.GroupSource)
		},
		func(_, b *pb.CollectGroupResponse) { b.Group.SourceRevision++ },
		func(_, b *pb.CollectGroupResponse) { b.Group.GroupAssignmentDigest = "replacement" },
		func(_, b *pb.CollectGroupResponse) { b.NextPageCursor = proto.String("page2") },
		func(a, _ *pb.CollectGroupResponse) { a.NextPageCursor = nil },
		func(_, b *pb.CollectGroupResponse) { b.Results = nil },
		func(a, b *pb.CollectGroupResponse) { b.Results[0] = proto.Clone(a.Results[0]).(*pb.CompleteResult) },
	} {
		first, second := proto.Clone(pages[0]).(*pb.CollectGroupResponse), proto.Clone(pages[1]).(*pb.CollectGroupResponse)
		mutate(first, second)
		if nativeGroupPages(full, first, second) {
			t.Fatal("changed/duplicate/incomplete Group page admitted")
		}
	}
}

func TestNativeGroupPrivateInputsRejectLinksModesAndOversize(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "gul-group-file-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	path := filepath.Join(root, "input.json")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"schema":"fixture"}`)
	var value struct {
		Schema string `json:"schema"`
	}
	if err := readNativeGroupJSON(path, &value); err != nil || value.Schema != "fixture" {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := nativeGroupFileBytes(link); err == nil {
		t.Fatal("symlink admitted")
	}
	hard := filepath.Join(root, "hard.json")
	if err := os.Link(path, hard); err != nil {
		t.Fatal(err)
	}
	if _, err := nativeGroupFileBytes(path); err == nil {
		t.Fatal("hardlinked input admitted")
	}
	if err := os.Remove(hard); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := nativeGroupFileBytes(path); err == nil {
		t.Fatal("public input admitted")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	write(`{"schema":"fixture","unknown":true}`)
	if err := readNativeGroupJSON(path, &value); err == nil {
		t.Fatal("unknown field admitted")
	}
	write(`{"schema":"fixture"} {}`)
	if err := readNativeGroupJSON(path, &value); err == nil {
		t.Fatal("trailing document admitted")
	}
	fifo := filepath.Join(root, "fifo.json")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := nativeGroupFileBytes(fifo); err == nil {
		t.Fatal("FIFO input admitted")
	}
	write(strings.Repeat(" ", 1+(64<<10)))
	if _, err := nativeGroupFileBytes(path); err == nil {
		t.Fatal("oversize input admitted")
	}
}
