//go:build native_gate_b && !release && darwin

package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"
	old "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type nativeGroupSpec struct {
	Schema      string `json:"schema"`
	Approval    string `json:"approval_sha256"`
	Request     string `json:"request_sha256"`
	H3          string `json:"h3_sha256"`
	Workspace   string `json:"workspace"`
	WorkspaceID string `json:"workspace_id"`
}
type nativeGroupState struct {
	spec     nativeGroupSpec
	carrier  *pb.ControllerCarrierRef
	root     *pb.RunRef
	startKey string
}
type nativeGroupPlan struct {
	Schema     string                `json:"schema"`
	Approval   string                `json:"approval_sha256"`
	Session    string                `json:"provider_session_id"`
	Assignment json.RawMessage       `json:"assignment"`
	Inputs     []*pb.GroupTaskSource `json:"inputs"`
	Synthesis  json.RawMessage       `json:"synthesis"`
}
type nativeGroupNotice struct {
	Schema   string `json:"schema"`
	Approval string `json:"approval_sha256"`
	Marker   string `json:"marker"`
}
type nativeGroupNativeReleases struct {
	Schema   string `json:"schema"`
	Approval string `json:"approval_sha256"`
	Scope    string `json:"scope_ref"`
	Members  []struct {
		Member   string `json:"member_ref"`
		Run      string `json:"run_ref"`
		State    string `json:"state"`
		Revision uint64 `json:"revision"`
	} `json:"members"`
}

func nativeGroupHex(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
func nativeGroupHash(value string) bool {
	return strings.HasPrefix(value, "sha256:") && nativeGroupHex(strings.TrimPrefix(value, "sha256:"))
}
func nativeGroupFileBytes(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || owner.Uid != uint32(os.Getuid()) ||
		owner.Nlink != 1 || info.Size() > 64<<10 {
		return nil, ErrIdentity
	}
	raw, err := io.ReadAll(io.LimitReader(f, (64<<10)+1))
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil {
		return nil, err
	}
	current, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != info.Size() || !os.SameFile(info, after) || !os.SameFile(info, current) ||
		after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) || current.Mode() != info.Mode() {
		return nil, ErrIdentity
	}
	return raw, nil
}
func readNativeGroupJSON(path string, output any) error {
	raw, err := nativeGroupFileBytes(path)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(output) != nil || decoder.Decode(new(any)) != io.EOF {
		return ErrIdentity
	}
	return nil
}
func nativeGroupWait(ctx context.Context, path string, out any) error {
	for {
		err := readNativeGroupJSON(path, out)
		if err == nil {
			return nil
		}
		if !os.IsNotExist(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func nativeGroupMatches(spec nativeGroupSpec, request *pb.StartRunRequest, response *pb.StartRunResponse, server string) bool {
	return spec.Schema == "gul.native-group-spec/v1" && nativeGroupHex(spec.Approval) && nativeGroupHex(spec.Request) &&
		spec.H3 == NativeSpecialistSHA256 && request.GetRequestedMode() == pb.CreationMode_CREATION_MODE_READ_ONLY &&
		spec.Workspace != "" && spec.WorkspaceID != "" && spec.Workspace == request.GetWorkspace().GetAbsolutePath() &&
		spec.WorkspaceID == request.GetWorkspace().GetExpectedWorkspaceId() && request.GetController() != nil &&
		request.GetIdempotencyKey() != "" && response.GetRun().GetRunId() != "" &&
		response.GetRun().GetWorkspaceId() == spec.WorkspaceID && response.GetIdempotencyKey() == request.GetIdempotencyKey() &&
		server != "" && response.GetContext().GetServerInstanceId() == server
}

func (c *client) startNativeGroup(state *nativeGroupState, work func(context.Context)) bool {
	c.mu.Lock()
	if c.closing || c.nativeGroup != nil {
		c.mu.Unlock()
		return false
	}
	c.nativeGroup = state
	c.active.Add(1) // Same closing lock as client.close: no Add after drain begins.
	c.mu.Unlock()
	go func() {
		defer c.active.Done()
		defer func() { c.mu.Lock(); state.carrier = nil; state.root = nil; c.mu.Unlock() }()
		ctx, cancel := context.WithTimeout(c.lifetime, 180*time.Second)
		defer cancel()
		work(ctx)
	}()
	return true
}

// This callback never changes the already successful ordinary StartRun result.
func (g *Gateway) nativeGroupCapture(c *client, request *pb.StartRunRequest, response *pb.StartRunResponse) {
	home := g.config.Home
	if g.config.DevelopmentCandidate != NativeSpecialistCandidate || home == "" {
		return
	}
	var spec nativeGroupSpec
	if readNativeGroupJSON(filepath.Join(home, "group-spec.json"), &spec) != nil {
		return
	}
	real, err := filepath.EvalSymlinks(home)
	if err != nil || real != home || filepath.Dir(filepath.Dir(home)) != "/private/tmp" ||
		filepath.Dir(spec.Workspace) != filepath.Dir(home) || !nativeGroupMatches(spec, request, response, c.server) {
		return
	}
	digest, err := g.executableDigest(home)
	if err != nil || digest != spec.H3 {
		return
	}
	state := &nativeGroupState{spec: spec, carrier: proto.Clone(request.Controller).(*pb.ControllerCarrierRef),
		root: &pb.RunRef{Workspace: proto.Clone(request.Workspace).(*pb.WorkspaceRef), RunId: response.Run.RunId}, startKey: request.IdempotencyKey}
	c.startNativeGroup(state, func(ctx context.Context) {
		stage := "capture"
		// Always unblock this case's held response before reporting failure.
		defer func() {
			_, _ = createNativeM2Evidence(filepath.Join(home, "group-release-b.json"), nativeGroupNotice{
				Schema: "gul.native-group-notice/v1", Approval: spec.Approval, Marker: "abort-or-complete"})
		}()
		capture := map[string]any{"schema": "gul.native-group-capture/v1", "approval_sha256": spec.Approval,
			"root_run_id": state.root.RunId, "workspace_id": spec.WorkspaceID, "server_instance_id": c.server,
			"request_sha256":   spec.Request,
			"start_key_sha256": nativeGroupBytes([]byte(state.startKey))}
		created, err := createNativeM2Evidence(filepath.Join(home, "group-capture.json"), capture)
		if err != nil || !created {
			return // Never rearm a completed or cancelled channel capture.
		}
		if err := g.runNativeGroup(ctx, c, state, &stage); err != nil {
			_, _ = createNativeM2Evidence(filepath.Join(home, "group-release-b.json"), nativeGroupNotice{
				Schema: "gul.native-group-notice/v1", Approval: spec.Approval, Marker: "abort"})
			_, _ = createNativeM2Evidence(filepath.Join(home, "group-result.json"), map[string]any{
				"schema": "gul.native-group-result/v1", "approval_sha256": spec.Approval, "outcome": "failed",
				"stage": stage, "transport_code": connect.CodeOf(err).String(), "root_run_id": state.root.RunId,
				"failure_class": "fixture_operation_or_identity", "full_f7_pass": false})
		}
	})
}
func nativeGroupBytes(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
func nativeGroupPublic(home, stage string, value proto.Message) error {
	body, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(value)
	if err != nil {
		return err
	}
	_, err = createNativeM2Evidence(filepath.Join(home, "group-"+stage+".json"), json.RawMessage(body))
	return err
}
func nativeGroupSame(a, b *pb.GroupProjection) bool {
	if a == nil || b == nil || a.GroupId != b.GroupId || a.GroupAssignmentDigest != b.GroupAssignmentDigest ||
		!proto.Equal(a.Assignment, b.Assignment) || len(a.Coverage) != 2 || len(b.Coverage) != 2 {
		return false
	}
	before := map[string]*pb.GroupSource{}
	for _, s := range a.Coverage {
		if s.EntryKey == "" || before[s.EntryKey] != nil {
			return false
		}
		before[s.EntryKey] = s
	}
	for _, s := range b.Coverage {
		old := before[s.EntryKey]
		delete(before, s.EntryKey)
		if old == nil || old.GetWorkerRef() != s.GetWorkerRef() || old.GetTaskRef() != s.GetTaskRef() ||
			old.GetAcceptedTaskDigest() != s.GetAcceptedTaskDigest() || old.GetAgentConfigurationDigest() != s.GetAgentConfigurationDigest() ||
			old.GetRoleSnapshotDigest() != s.GetRoleSnapshotDigest() {
			return false
		}
	}
	return true
}

func nativeGroupPages(full, first, second *pb.CollectGroupResponse) bool {
	if full.GetNextPageCursor() != "" || first.GetNextPageCursor() == "" || second.GetNextPageCursor() != "" ||
		len(full.GetResults()) != 2 || len(first.GetResults()) != 1 || len(second.GetResults()) != 1 ||
		len(first.GetGroup().GetCoverage()) != 1 || len(second.GetGroup().GetCoverage()) != 1 ||
		first.GetGroup().GetSourceRevision() != full.GetGroup().GetSourceRevision() ||
		second.GetGroup().GetSourceRevision() != full.GetGroup().GetSourceRevision() {
		return false
	}
	combined := proto.Clone(first.Group).(*pb.GroupProjection)
	combined.Coverage = append(combined.Coverage, second.Group.Coverage...)
	if !nativeGroupSame(full.Group, combined) || first.Group.GroupId != second.Group.GroupId ||
		first.Group.GroupAssignmentDigest != second.Group.GroupAssignmentDigest || !proto.Equal(first.Group.Assignment, second.Group.Assignment) {
		return false
	}
	seen := map[string]bool{}
	for _, page := range []*pb.CollectGroupResponse{first, second} {
		value := page.Results[0]
		task := page.Group.Coverage[0].GetTaskRef()
		if seen[task] || value.GetIdentity().GetSource().GetTaskRef() != task {
			return false
		}
		seen[task] = true
		found := false
		for _, original := range full.Results {
			if proto.Equal(value, original) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Nested admission is validated after callV2 has acquired its mutation slot.
func (g *Gateway) nativeGroupValidate(ctx context.Context, method string, admission *pb.KeyedAdmission) error {
	if admission == nil || admission.Controller == nil || admission.TrustedInvocation != nil {
		return ErrIdentity
	}
	ref := admission.Controller
	return g.validate(ctx, method, &old.ControllerCarrierRef{AbsoluteFilePath: ref.AbsoluteFilePath,
		ExpectedControllerId: ref.ExpectedControllerId, ExpectedControllerGeneration: ref.ExpectedControllerGeneration}, nil)
}
func nativeGroupMutation[T, R any](ctx context.Context, g *Gateway, c *client, method string, request *T,
	invoke func(context.Context, *connect.Request[T]) (*connect.Response[R], error)) (*R, error) {
	switch method {
	case "GroupService.AssignGroup", "GroupService.MergeGroupResults", "GroupService.AssignSynthesis":
	default:
		return nil, ErrIdentity
	}
	return callV2(ctx, c, method, request, true, 30*time.Second,
		func(ctx context.Context, q *connect.Request[T]) (*connect.Response[R], error) {
			admitted, ok := any(q.Msg).(interface{ GetAdmission() *pb.KeyedAdmission })
			if !ok {
				return nil, ErrIdentity
			}
			if err := g.nativeGroupValidate(ctx, method, admitted.GetAdmission()); err != nil {
				return nil, err
			}
			return invoke(ctx, q)
		})
}

func nativeGroupSynthesisLookup(accepted *pb.AssignSynthesisResponse, lookup *pb.LookupOperationResponse) (bool, error) {
	original := accepted.GetReceipt()
	current := lookup.GetAccepted()
	receipt := current.GetReceipt()
	if original == nil || original.GetOperation().GetOperationKind() != pb.OperationKind_OPERATION_KIND_ASSIGN_SYNTHESIS ||
		original.GetSubjects().GetTaskId() != accepted.GetTask().GetTaskId() ||
		original.GetSubjects().GetMemberId() != accepted.GetTask().GetMemberId() ||
		receipt == nil || receipt.GetReceiptId() != original.GetReceiptId() ||
		receipt.GetAcceptedInputDigest() != original.GetAcceptedInputDigest() ||
		!proto.Equal(receipt.GetOperation(), original.GetOperation()) || !proto.Equal(receipt.GetSubjects(), original.GetSubjects()) {
		return false, ErrIdentity
	}
	switch current.GetCurrentOutcome() {
	case pb.OperationOutcome_OPERATION_OUTCOME_PENDING, pb.OperationOutcome_OPERATION_OUTCOME_RUNNING:
		return false, nil
	case pb.OperationOutcome_OPERATION_OUTCOME_COMPLETED:
		return true, nil
	default:
		return false, ErrIdentity
	}
}

func nativeGroupFreshSession(response *pb.GetOrchestratedSessionResponse, root *pb.RunRef, nativeScope string) bool {
	observed := response.GetSession()
	return nativeScope != "" && observed.GetSessionId() == nativeScope && proto.Equal(observed.GetPrimaryRun(), root) &&
		observed.GetNonretiredMemberCount() == 1 // The public count includes the Root Primary itself.
}

func (g *Gateway) runNativeGroup(ctx context.Context, c *client, state *nativeGroupState, stage *string) error {
	home := g.config.Home
	var plan nativeGroupPlan
	*stage = "plan"
	if err := nativeGroupWait(ctx, filepath.Join(home, "group-plan.json"), &plan); err != nil {
		return err
	}
	if plan.Schema != "gul.native-group-plan/v1" || plan.Approval != state.spec.Approval || plan.Session == "" || len(plan.Inputs) != 2 {
		return ErrIdentity
	}
	var assignment pb.GroupAssignmentIdentity
	if protojson.Unmarshal(plan.Assignment, &assignment) != nil || assignment.Schema != "dolgorae.group-assignment/v1" ||
		assignment.ScopeKind != "orchestrated_session" || assignment.ScopeRef != plan.Session || len(assignment.Entries) != 2 {
		return ErrIdentity
	}
	if assignment.Entries[0].EntryKey != "a" || assignment.Entries[1].EntryKey != "b" {
		return ErrIdentity
	}
	first := assignment.Entries[0]
	second := assignment.Entries[1]
	if !nativeGroupHash(first.RoleSnapshotDigest) || !nativeGroupHash(first.AgentConfigurationDigest) ||
		!nativeGroupHash(first.AcceptedTaskDigest) || !nativeGroupHash(second.AcceptedTaskDigest) ||
		first.AcceptedTaskDigest == second.AcceptedTaskDigest || first.RoleSnapshotDigest != second.RoleSnapshotDigest ||
		first.AgentConfigurationDigest != second.AgentConfigurationDigest {
		return ErrIdentity
	}
	for i, input := range plan.Inputs {
		if input == nil || input.EntryKey != assignment.Entries[i].EntryKey || input.Content == nil ||
			filepath.Dir(input.AbsoluteFilePath) != state.spec.Workspace || !nativeGroupHash(input.Content.Sha256) ||
			input.Content.ByteLength > 64<<10 {
			return ErrIdentity
		}
		var material map[string]json.RawMessage
		if readNativeGroupJSON(input.AbsoluteFilePath, &material) != nil {
			return ErrIdentity
		}
		// Producer performs its independent no-follow/source-race/content check.
		raw, err := nativeGroupFileBytes(input.AbsoluteFilePath)
		if err != nil || uint64(len(raw)) != input.Content.ByteLength || "sha256:"+nativeGroupBytes(raw) != input.Content.Sha256 {
			return ErrIdentity
		}
	}
	*stage = "fresh-session"
	observed, err := callV2(ctx, c, "OrchestrationService.GetOrchestratedSession",
		&pb.GetOrchestratedSessionRequest{RootRun: state.root, Controller: state.carrier}, false, 5*time.Second, c.orchestrationV2.GetOrchestratedSession)
	if err != nil {
		return err
	}
	if err := nativeGroupPublic(home, "fresh-session", observed); err != nil {
		return err
	}
	if !nativeGroupFreshSession(observed, state.root, plan.Session) {
		return ErrIdentity
	}
	managed := &pb.ManagedScope{RootPrimaryRun: state.root, SessionId: observed.Session.SessionId}
	scope := &pb.DelegationScope{Scope: &pb.DelegationScope_Managed{Managed: managed}}
	collect := func() (*pb.CollectGroupResponse, error) { return nil, ErrIdentity }
	request := &pb.AssignGroupRequest{Scope: scope, Admission: &pb.KeyedAdmission{Controller: state.carrier,
		IdempotencyKey: "gul-group-assign", ExpectedRevision: 0}, Assignment: &assignment, Inputs: plan.Inputs}
	assign := func() (*pb.AssignGroupResponse, error) {
		return nativeGroupMutation(ctx, g, c, "GroupService.AssignGroup", request, c.groupV2.AssignGroup)
	}
	*stage = "assign"
	assigned, err := assign()
	if err != nil {
		return err
	}
	if assigned.Group == nil || assigned.Group.GroupId == "" || assigned.Receipt == nil ||
		!nativeGroupHash(assigned.Group.GroupAssignmentDigest) || !proto.Equal(assigned.Group.Assignment, &assignment) ||
		len(assigned.Group.Coverage) != 2 {
		return ErrIdentity
	}
	for i, source := range assigned.Group.Coverage {
		entry := assignment.Entries[i]
		if source.EntryKey != entry.EntryKey || source.GetWorkerRef() == "" || source.GetTaskRef() == "" ||
			source.GetAcceptedTaskDigest() != entry.AcceptedTaskDigest || source.GetRoleSnapshotDigest() != entry.RoleSnapshotDigest ||
			source.GetAgentConfigurationDigest() != entry.AgentConfigurationDigest {
			return ErrIdentity
		}
	}
	if assigned.Group.Coverage[0].GetTaskRef() == assigned.Group.Coverage[1].GetTaskRef() {
		return ErrIdentity
	}
	if err := nativeGroupPublic(home, "assigned", assigned); err != nil {
		return err
	}
	replay, err := assign()
	if err != nil {
		return err
	}
	if !nativeGroupSame(assigned.Group, replay.GetGroup()) || assigned.GetReceipt().GetReceiptId() != replay.GetReceipt().GetReceiptId() {
		return ErrIdentity
	}
	if err := nativeGroupPublic(home, "assign-replay", replay); err != nil {
		return err
	}
	groupID := assigned.Group.GroupId
	collect = func() (*pb.CollectGroupResponse, error) {
		value, err := callV2(ctx, c, "GroupService.CollectGroup", &pb.CollectGroupRequest{Scope: scope, Controller: state.carrier, GroupId: groupID, Limit: 2},
			false, 5*time.Second, c.groupV2.CollectGroup)
		if err == nil && (!nativeGroupSame(assigned.Group, value.GetGroup()) || value.GetNextPageCursor() != "") {
			return nil, ErrIdentity
		}
		return value, err
	}
	var held nativeGroupNotice
	*stage = "held-boundary"
	if err := nativeGroupWait(ctx, filepath.Join(home, "group-b-held.json"), &held); err != nil {
		return err
	}
	if held.Schema != "gul.native-group-notice/v1" || held.Approval != state.spec.Approval || held.Marker != "GUL_F7_GROUP_B" {
		return ErrIdentity
	}
	var partial *pb.CollectGroupResponse
	for {
		partial, err = collect()
		if err != nil {
			return err
		}
		a, b := partial.Group.Coverage[0], partial.Group.Coverage[1]
		if a.EntryKey != "a" || b.EntryKey != "b" {
			return ErrIdentity
		}
		if a.State == pb.TaskOutcome_TASK_OUTCOME_COMPLETED && b.State == pb.TaskOutcome_TASK_OUTCOME_UNKNOWN {
			break
		}
		if err := nativeGroupPause(ctx); err != nil {
			return err
		}
	}
	if err := nativeGroupPublic(home, "partial", partial); err != nil {
		return err
	}
	for _, test := range []struct {
		kind  pb.WaitPredicateKind
		k     uint32
		yes   bool
		label string
	}{
		{pb.WaitPredicateKind_WAIT_PREDICATE_KIND_ANY, 0, true, "any"},
		{pb.WaitPredicateKind_WAIT_PREDICATE_KIND_ALL, 0, false, "all"},
		{pb.WaitPredicateKind_WAIT_PREDICATE_KIND_K, 1, true, "k1"},
		{pb.WaitPredicateKind_WAIT_PREDICATE_KIND_K, 2, false, "k2"},
	} {
		predicate := &pb.WaitPredicate{Kind: test.kind}
		if test.k > 0 {
			predicate.K = &test.k
		}
		value, e := callV2(ctx, c, "GroupService.AwaitGroup", &pb.AwaitGroupRequest{Scope: scope, Controller: state.carrier, GroupId: groupID, Predicate: predicate, TimeoutMs: 0},
			false, 5*time.Second, c.groupV2.AwaitGroup)
		if e != nil {
			return e
		}
		if value.PredicateSatisfied != test.yes || value.TimedOut == test.yes || !nativeGroupSame(assigned.Group, value.Group) {
			return ErrIdentity
		}
		if e := nativeGroupPublic(home, "await-"+test.label, value); e != nil {
			return e
		}
	}
	merge := func(key string, current *pb.GroupProjection) (*pb.MergeGroupResultsResponse, error) {
		q := &pb.MergeGroupResultsRequest{Scope: scope, Admission: &pb.KeyedAdmission{Controller: state.carrier,
			IdempotencyKey: key, ExpectedRevision: current.SourceRevision}, GroupId: groupID, Sources: current.Coverage, Algorithm: "merge-exact-findings-v1"}
		return nativeGroupMutation(ctx, g, c, "GroupService.MergeGroupResults", q, c.groupV2.MergeGroupResults)
	}
	*stage = "partial-merge"
	partial, err = collect()
	if err != nil {
		return err
	}
	m0, err := merge("gul-group-merge-partial", partial.Group)
	if err != nil {
		return err
	}
	if m0.GetMergeId() == "" || m0.GetMergedOutput().GetArtifact().GetArtifactId() == "" {
		return ErrIdentity
	}
	if err := nativeGroupPublic(home, "merge-partial", m0); err != nil {
		return err
	}
	if _, err := createNativeM2Evidence(filepath.Join(home, "group-release-b.json"), nativeGroupNotice{Schema: "gul.native-group-notice/v1", Approval: state.spec.Approval, Marker: "normal"}); err != nil {
		return err
	}
	*stage = "complete"
	var completed *pb.CollectGroupResponse
	for {
		completed, err = collect()
		if err != nil {
			return err
		}
		if completed.Group.Coverage[0].State == pb.TaskOutcome_TASK_OUTCOME_COMPLETED && completed.Group.Coverage[1].State == pb.TaskOutcome_TASK_OUTCOME_COMPLETED {
			break
		}
		if err := nativeGroupPause(ctx); err != nil {
			return err
		}
	}
	if err := nativeGroupPublic(home, "complete", completed); err != nil {
		return err
	}
	firstPage, err := callV2(ctx, c, "GroupService.CollectGroup", &pb.CollectGroupRequest{Scope: scope, Controller: state.carrier, GroupId: groupID, Limit: 1},
		false, 5*time.Second, c.groupV2.CollectGroup)
	if err != nil {
		return err
	}
	secondPage, err := callV2(ctx, c, "GroupService.CollectGroup", &pb.CollectGroupRequest{Scope: scope, Controller: state.carrier, GroupId: groupID, PageCursor: proto.String(firstPage.GetNextPageCursor()), Limit: 1},
		false, 5*time.Second, c.groupV2.CollectGroup)
	if err != nil {
		return err
	}
	if !nativeGroupPages(completed, firstPage, secondPage) {
		return ErrIdentity
	}
	if err := nativeGroupPublic(home, "complete-page1", firstPage); err != nil {
		return err
	}
	if err := nativeGroupPublic(home, "complete-page2", secondPage); err != nil {
		return err
	}
	memberRuns := map[string]string{}
	for _, source := range completed.Group.Coverage {
		value, err := callV2(ctx, c, "BrokerService.CollectSpecialistTask", &pb.CollectSpecialistTaskRequest{
			Scope: managed, Controller: state.carrier, TaskId: source.GetTaskRef()}, false, 5*time.Second, c.brokerV2.CollectSpecialistTask)
		if err != nil {
			return err
		}
		binding := value.GetIdentity()
		run := binding.GetSpecialistRun()
		if !proto.Equal(binding.GetScope(), managed) || !proto.Equal(binding.GetRootPrimaryRun(), state.root) ||
			run.GetRunId() == "" || run.GetRunId() == state.root.RunId || !proto.Equal(run.GetWorkspace(), state.root.Workspace) ||
			binding.GetFacts().GetWorkerRef() != source.GetWorkerRef() || binding.GetFacts().GetTaskRef() != source.GetTaskRef() ||
			binding.GetFacts().GetRoleSnapshotDigest() != source.GetRoleSnapshotDigest() ||
			binding.GetFacts().GetAgentConfigurationDigest() != source.GetAgentConfigurationDigest() ||
			value.GetTask().GetMemberId() != source.GetWorkerRef() || value.GetTask().GetTaskId() != source.GetTaskRef() ||
			value.GetTask().GetResult().GetIdentity().GetSource().GetAcceptedTaskDigest() != source.GetAcceptedTaskDigest() ||
			value.GetTask().GetOutcome() != pb.TaskOutcome_TASK_OUTCOME_COMPLETED {
			return ErrIdentity
		}
		worker := source.GetWorkerRef()
		if prior := memberRuns[worker]; prior != "" && prior != run.RunId {
			return ErrIdentity
		}
		for other, prior := range memberRuns {
			if other != worker && prior == run.RunId {
				return ErrIdentity
			}
		}
		memberRuns[worker] = run.RunId
		if err := nativeGroupPublic(home, "entry-"+source.EntryKey, value); err != nil {
			return err
		}
	}
	if _, err := createNativeM2Evidence(filepath.Join(home, "group-member-bindings.json"), map[string]any{
		"schema": "gul.native-group-member-bindings/v1", "approval_sha256": state.spec.Approval,
		"root_run_id": state.root.RunId, "scope_ref": plan.Session, "members": memberRuns}); err != nil {
		return err
	}
	*stage = "complete-merge"
	completed, err = collect()
	if err != nil {
		return err
	}
	m1, err := merge("gul-group-merge-complete", completed.Group)
	if err != nil {
		return err
	}
	repeated, err := merge("gul-group-merge-complete", completed.Group)
	if err != nil {
		return err
	}
	if m1.GetMergeId() == "" || m1.GetMergeId() == m0.GetMergeId() ||
		m1.GetMergedOutput().GetArtifact().GetArtifactId() == "" || repeated.GetMergeId() != m1.MergeId ||
		repeated.GetMergedFindingsDigest() != m1.MergedFindingsDigest || !proto.Equal(repeated.MergedOutput, m1.MergedOutput) {
		return ErrIdentity
	}
	if err := nativeGroupPublic(home, "merge-complete", m1); err != nil {
		return err
	}
	if err := nativeGroupPublic(home, "merge-replay", repeated); err != nil {
		return err
	}
	members := map[string]bool{}
	for _, source := range completed.Group.Coverage {
		if source.GetWorkerRef() == "" {
			return ErrIdentity
		}
		members[source.GetWorkerRef()] = true
	}
	memberIDs := make([]string, 0, len(members))
	for id := range members {
		memberIDs = append(memberIDs, id)
	}
	sort.Strings(memberIDs)
	if len(memberIDs) < 1 || len(memberIDs) > 2 {
		return ErrIdentity
	}
	var synthesis pb.TaskInput
	if protojson.Unmarshal(plan.Synthesis, &synthesis) != nil || synthesis.GetStructured() == nil ||
		synthesis.GetIdentity().GetExecutionIntent() != pb.CreationMode_CREATION_MODE_READ_ONLY ||
		synthesis.GetIdentity().GetRoleSnapshotDigest() != first.RoleSnapshotDigest ||
		synthesis.GetIdentity().GetAgentConfigurationDigest() != first.AgentConfigurationDigest {
		return ErrIdentity
	}
	*stage = "synthesis"
	fresh, err := collect()
	if err != nil {
		return err
	}
	synthReq := &pb.AssignSynthesisRequest{Scope: scope, Admission: &pb.KeyedAdmission{Controller: state.carrier, IdempotencyKey: "gul-group-synthesis", ExpectedRevision: fresh.Group.SourceRevision},
		MemberId: memberIDs[0], MergeId: m1.MergeId, MergedFindingsDigest: m1.MergedFindingsDigest, Task: &synthesis}
	accepted, err := nativeGroupMutation(ctx, g, c, "GroupService.AssignSynthesis", synthReq, c.groupV2.AssignSynthesis)
	if err != nil {
		return err
	}
	if accepted.GetTask().GetTaskId() == "" || accepted.Task.MemberId != memberIDs[0] ||
		accepted.Task.AcceptedTaskDigest != synthesis.AcceptedTaskDigest {
		return ErrIdentity
	}
	if err := nativeGroupPublic(home, "synthesis-accepted", accepted); err != nil {
		return err
	}
	// Lookup the accepted operation until the producer confirms its terminal
	// publication. Broker collection is a result read, not a nonterminal wait.
	*stage = "synthesis-wait"
	pendingSaved := false
	for {
		lookup, e := callV2(ctx, c, "OperationService.LookupOperation", &pb.LookupOperationRequest{
			Operation: accepted.GetReceipt().GetOperation(), Controller: state.carrier},
			false, 5*time.Second, c.operationV2.LookupOperation)
		if e != nil {
			return e
		}
		done, e := nativeGroupSynthesisLookup(accepted, lookup)
		if e != nil || done {
			if save := nativeGroupPublic(home, "synthesis-lookup-terminal", lookup); save != nil {
				return save
			}
			if e != nil {
				return e
			}
			break
		}
		if !pendingSaved {
			if e := nativeGroupPublic(home, "synthesis-lookup-pending", lookup); e != nil {
				return e
			}
			pendingSaved = true
		}
		if e := nativeGroupPause(ctx); e != nil {
			return e
		}
	}
	*stage = "synthesis-collect"
	result, err := callV2(ctx, c, "BrokerService.CollectSpecialistTask", &pb.CollectSpecialistTaskRequest{Scope: managed, Controller: state.carrier, TaskId: accepted.Task.TaskId},
		false, 5*time.Second, c.brokerV2.CollectSpecialistTask)
	if err != nil {
		return err
	}
	if result.GetTask().GetOutcome() != pb.TaskOutcome_TASK_OUTCOME_COMPLETED || result.GetTask().GetResult() == nil {
		return ErrIdentity
	}
	if err := nativeGroupPublic(home, "synthesis-complete", result); err != nil {
		return err
	}
	fresh, err = collect()
	if err != nil {
		return err
	}
	if _, err := createNativeM2Evidence(filepath.Join(home, "group-release-plan.json"), map[string]any{
		"schema": "gul.native-group-release-plan/v1", "approval_sha256": state.spec.Approval, "scope_kind": "orchestrated_session",
		"scope_ref": plan.Session, "group_id": groupID, "source_revision": fresh.Group.SourceRevision, "members": memberIDs}); err != nil {
		return err
	}
	*stage = "native-release"
	var releases nativeGroupNativeReleases
	if err := nativeGroupWait(ctx, filepath.Join(home, "group-native-releases.json"), &releases); err != nil {
		return err
	}
	if releases.Schema != "gul.native-group-releases/v1" || releases.Approval != state.spec.Approval || releases.Scope != plan.Session ||
		len(releases.Members) != len(memberIDs) {
		return ErrIdentity
	}
	seen := map[string]bool{}
	previous := fresh.Group.SourceRevision
	for _, member := range releases.Members {
		if !members[member.Member] || seen[member.Member] || member.Run == "" || member.Run == state.root.RunId ||
			member.State != "released" || member.Revision <= previous || memberRuns[member.Member] != member.Run {
			return ErrIdentity
		}
		seen[member.Member] = true
		previous = member.Revision
	}
	*stage = "complete"
	_, err = createNativeM2Evidence(filepath.Join(home, "group-result.json"), map[string]any{
		"schema": "gul.native-group-result/v1", "approval_sha256": state.spec.Approval, "outcome": "complete",
		"root_run_id": state.root.RunId, "provider_session_id": plan.Session, "group_id": groupID, "members": memberIDs,
		"partial_merge_id": m0.MergeId, "partial_artifact_id": m0.MergedOutput.GetArtifact().ArtifactId,
		"complete_merge_id": m1.MergeId, "complete_artifact_id": m1.MergedOutput.GetArtifact().ArtifactId,
		"synthesis_task_id": accepted.Task.TaskId, "full_f7_pass": false})
	return err
}
func nativeGroupPause(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(100 * time.Millisecond):
		return nil
	}
}
