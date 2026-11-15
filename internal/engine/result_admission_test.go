package engine_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type resultAdmissionPort struct {
	*lifecyclePort
	data         []byte
	server, omit string
	capErr       error
	afterCaps    func()
	calls        map[string]int
}

func (p *resultAdmissionPort) GetCapabilities(ctx context.Context, _ *pb.GetCapabilitiesRequest) (*pb.GetCapabilitiesResponse, error) {
	if p.capErr != nil {
		return nil, p.capErr
	}
	methods := slices.DeleteFunc(provider.RequiredT8MethodsV2(), func(s string) bool { return s == p.omit })
	caps := &pb.GetCapabilitiesResponse{Context: &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: p.server}, DescriptorSha256: provider.H1Descriptor, SupportedMethods: methods}
	if hook := p.afterCaps; hook != nil {
		p.afterCaps = nil
		hook()
	}
	if err := provider.CheckResultReadInstance(ctx, p.server); err != nil {
		return nil, err
	}
	return caps, nil
}
func (p *resultAdmissionPort) record(ctx context.Context, name string) error {
	if err := provider.CheckResultReadInstance(ctx, p.server); err != nil {
		return err
	}
	p.calls[name]++
	return nil
}
func (p *resultAdmissionPort) GetOrchestratedSession(ctx context.Context, q *pb.GetOrchestratedSessionRequest) (*pb.GetOrchestratedSessionResponse, error) {
	if err := p.record(ctx, "scope"); err != nil {
		return nil, err
	}
	return &pb.GetOrchestratedSessionResponse{Session: &pb.OrchestratedSessionProjection{SessionId: "edge-run", PrimaryRun: q.RootRun, SourceRevision: 1, Availability: pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE}}, nil
}
func (p *resultAdmissionPort) hash() string {
	sum := sha256.Sum256(p.data)
	return hex.EncodeToString(sum[:])
}
func (p *resultAdmissionPort) result() *pb.CompleteResult {
	digest := "sha256:" + strings.Repeat("a", 64)
	ref := &pb.BytesRef{ByteLength: uint64(len(p.data)), Sha256: "sha256:" + p.hash()}
	return &pb.CompleteResult{ResultId: "result", ResultDigest: digest,
		Identity:      &pb.CompleteResultIdentity{Schema: "dolgorae.complete-result/v1", Source: &pb.ResultSource{ScopeKind: "orchestrated_session", ScopeRef: "edge-run", WorkerRef: "worker", TaskRef: "task", RoleSnapshotDigest: digest, AgentConfigurationDigest: digest, AcceptedTaskDigest: digest}, TerminalOutcome: pb.TaskOutcome_TASK_OUTCOME_COMPLETED, FinalResponse: ref},
		FinalResponse: &pb.ContentRef{Content: proto.Clone(ref).(*pb.BytesRef), MediaType: "text/plain", Representation: &pb.ContentRef_InlineBytes{InlineBytes: bytes.Clone(p.data)}}}
}
func (p *resultAdmissionPort) ListOrchestratedSessionResults(ctx context.Context, q *pb.ListOrchestratedSessionResultsRequest) (*pb.ListOrchestratedSessionResultsResponse, error) {
	if err := p.record(ctx, "list"); err != nil {
		return nil, err
	}
	a := &pb.ArtifactRef{ArtifactId: "artifact", Kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE, Visibility: pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY, ByteLength: uint64(len(p.data)), Sha256: p.hash()}
	return &pb.ListOrchestratedSessionResultsResponse{SourceRevision: 1, CapturedPublicationHead: 1, CapturedAt: timestamppb.Now(), Items: []*pb.OrchestratedSessionResult{{ResultId: "result", TaskId: "task", SpecialistRun: &pb.RunRef{RunId: "worker", Workspace: q.RootRun.Workspace}, ArtifactOwner: q.RootRun, PublicationOrder: 1, PublishedAt: timestamppb.Now(), Format: pb.OrchestratedResultFormat_ORCHESTRATED_RESULT_FORMAT_UTF8_TEXT, ByteLength: a.ByteLength, Sha256: a.Sha256, Artifact: a}}}, nil
}
func (p *resultAdmissionPort) CollectSpecialistTask(ctx context.Context, q *pb.CollectSpecialistTaskRequest) (*pb.CollectSpecialistTaskResponse, error) {
	if err := p.record(ctx, "individual"); err != nil {
		return nil, err
	}
	r := p.result()
	s := r.Identity.Source
	return &pb.CollectSpecialistTaskResponse{Task: &pb.TaskProjection{TaskId: q.TaskId, MemberId: "worker", Outcome: r.Identity.TerminalOutcome, AcceptedTaskDigest: s.AcceptedTaskDigest, Identity: &pb.AcceptedTaskIdentity{RoleSnapshotDigest: s.RoleSnapshotDigest, AgentConfigurationDigest: s.AgentConfigurationDigest}, Result: r},
		Identity: &pb.ManagedDelegationIdentity{Scope: q.Scope, RootPrimaryRun: q.Scope.RootPrimaryRun, SpecialistRun: &pb.RunRef{RunId: "worker", Workspace: q.Scope.RootPrimaryRun.Workspace}, Facts: &pb.DelegationIdentity{WorkerRef: "worker", RoleSnapshotDigest: s.RoleSnapshotDigest, AgentConfigurationDigest: s.AgentConfigurationDigest, TaskRef: proto.String(q.TaskId), ResultId: proto.String(r.ResultId), ResultDigest: proto.String(r.ResultDigest)}}}, nil
}
func (p *resultAdmissionPort) CollectGroup(ctx context.Context, _ *pb.CollectGroupRequest) (*pb.CollectGroupResponse, error) {
	if err := p.record(ctx, "group"); err != nil {
		return nil, err
	}
	r := p.result()
	d := r.ResultDigest
	return &pb.CollectGroupResponse{Group: &pb.GroupProjection{GroupId: "group", SourceRevision: 1, GroupAssignmentDigest: d,
		Assignment: &pb.GroupAssignmentIdentity{Schema: "dolgorae.group-assignment/v1", ScopeKind: "orchestrated_session", ScopeRef: "edge-run", Entries: []*pb.GroupAssignmentEntry{{EntryKey: "one", RoleSnapshotDigest: d, AgentConfigurationDigest: d, AcceptedTaskDigest: d}}},
		Coverage:   []*pb.GroupSource{{EntryKey: "one", WorkerRef: proto.String("worker"), TaskRef: proto.String("task"), RoleSnapshotDigest: &d, AgentConfigurationDigest: &d, AcceptedTaskDigest: &d, State: pb.TaskOutcome_TASK_OUTCOME_COMPLETED, ResultDigest: &d}}}, Results: []*pb.CompleteResult{r}}, nil
}
func (p *resultAdmissionPort) GetArtifact(ctx context.Context, q *pb.GetArtifactRequest) (*pb.GetArtifactResponse, error) {
	if err := p.record(ctx, "artifact"); err != nil {
		return nil, err
	}
	return &pb.GetArtifactResponse{Artifact: &pb.ArtifactRef{ArtifactId: q.ArtifactId, Kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE, Visibility: pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY, MediaType: "text/plain", ByteLength: uint64(len(p.data)), Sha256: p.hash()}, MaximumChunkSize: 1024}, nil
}
func (p *resultAdmissionPort) ReadArtifactChunk(ctx context.Context, q *pb.ReadArtifactChunkRequest) (*pb.ReadArtifactChunkResponse, error) {
	if err := p.record(ctx, "chunk"); err != nil {
		return nil, err
	}
	end := min(q.Offset+uint64(q.Length), uint64(len(p.data)))
	return &pb.ReadArtifactChunkResponse{ArtifactId: q.ArtifactId, Offset: q.Offset, Data: bytes.Clone(p.data[q.Offset:end]), Length: uint32(end - q.Offset), TotalByteLength: uint64(len(p.data)), Sha256: p.hash(), Eof: end == uint64(len(p.data))}, nil
}
func resultAdmissionFixture(t *testing.T) (*engine.Engine, *resultAdmissionPort, string) {
	_, e, base, id, _ := lifecycleFixture(t)
	p := &resultAdmissionPort{lifecyclePort: base, data: []byte("complete result bytes"), server: "A", calls: map[string]int{}}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	return e, p, id
}
func TestResultAdmissionUsesSelectedMethods(t *testing.T) {
	e, p, id := resultAdmissionFixture(t)
	p.omit = "BrokerService.CollectSpecialistTask"
	if page, availability, err := e.ListResults(t.Context(), "sub-1", id, "", 10); err != nil || availability != "available" || len(page.Items) != 1 {
		t.Fatal(page, availability, err)
	}
	if page, availability, err := e.ResultGroup(t.Context(), "sub-1", id, "group", "", 10); err != nil || availability != "available" || len(page.Results) != 1 {
		t.Fatal(page, availability, err)
	}
	if _, data, err := e.MergedResult(t.Context(), "sub-1", id, "artifact"); err != nil || !bytes.Equal(data, p.data) {
		t.Fatal(string(data), err)
	}
	if result, _, err := e.Result(t.Context(), "sub-1", id, "task"); result != nil || !errors.Is(err, engine.ErrResultUnavailable) {
		t.Fatal(result, err)
	}
	if data, err := e.ResultBytes(t.Context(), "sub-1", id, "individual", "task", "result", "final"); data != nil || !errors.Is(err, engine.ErrResultUnavailable) {
		t.Fatal(data, err)
	}
	if p.calls["individual"] != 0 {
		t.Fatal("unsupported individual RPC dispatched")
	}
	p.omit = "OrchestrationService.ListOrchestratedSessionResults"
	listed := p.calls["list"]
	if page, _, err := e.ListResults(t.Context(), "sub-1", id, "", 10); page != nil || !errors.Is(err, engine.ErrResultUnavailable) || p.calls["list"] != listed {
		t.Fatal(page, err, p.calls)
	}
	p.omit = "GroupService.CollectGroup"
	grouped := p.calls["group"]
	if page, _, err := e.ResultGroup(t.Context(), "sub-1", id, "group", "", 10); page != nil || !errors.Is(err, engine.ErrResultUnavailable) {
		t.Fatal(page, err)
	}
	if data, err := e.ResultBytes(t.Context(), "sub-1", id, "group", "group", "result", "final"); data != nil || !errors.Is(err, engine.ErrResultUnavailable) || p.calls["group"] != grouped {
		t.Fatal(data, err, p.calls)
	}
	p.omit = ""
	if result, _, err := e.Result(t.Context(), "sub-1", id, "task"); err != nil || result.GetResultId() != "result" {
		t.Fatal(result, err)
	}
	if data, err := e.ResultBytes(t.Context(), "sub-1", id, "group", "group", "result", "final"); err != nil || !bytes.Equal(data, p.data) {
		t.Fatal(string(data), err)
	}
}
func TestResultAdmissionReplacementCannotUseWarmCache(t *testing.T) {
	for _, entry := range []string{"merged", "bytes"} {
		t.Run(entry, func(t *testing.T) {
			e, p, id := resultAdmissionFixture(t)
			if _, data, err := e.MergedResult(t.Context(), "sub-1", id, "artifact"); err != nil || !bytes.Equal(data, p.data) {
				t.Fatal(string(data), err)
			}
			chunks, metadata := p.calls["chunk"], p.calls["artifact"]
			p.afterCaps = func() { p.server = "B"; p.omit = "BrokerService.CollectSpecialistTask" }
			var data []byte
			var err error
			if entry == "merged" {
				var ref *pb.ContentRef
				ref, data, err = e.MergedResult(t.Context(), "sub-1", id, "artifact")
				if ref != nil {
					t.Fatal("replaced read returned a reference")
				}
			} else {
				data, err = e.ResultBytes(t.Context(), "sub-1", id, "merged", "artifact", "", "body")
			}
			if data != nil || !errors.Is(err, provider.ErrResultReadReplaced) || p.calls["chunk"] != chunks || p.calls["artifact"] != metadata {
				t.Fatal(data, err, p.calls)
			}
			if _, _, err := e.Result(t.Context(), "sub-1", id, "task"); !errors.Is(err, engine.ErrResultUnavailable) {
				t.Fatal("replacement support not rechecked", err)
			}
			p.omit = ""
			if _, data, err := e.MergedResult(t.Context(), "sub-1", id, "artifact"); err != nil || !bytes.Equal(data, p.data) {
				t.Fatal(string(data), err)
			}
			if p.calls["chunk"] != chunks {
				t.Fatal("verified cache was unnecessarily discarded")
			}
		})
	}
}
func TestResultAdmissionPreservesBaselineAndCapabilityFailures(t *testing.T) {
	e, p, id := resultAdmissionFixture(t)
	p.omit = "RunService.CloseRun"
	if _, _, err := e.Result(t.Context(), "sub-1", id, "task"); !errors.Is(err, provider.ErrIncompatible) || errors.Is(err, engine.ErrResultUnavailable) {
		t.Fatal(err)
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded, errors.New("provider transport failure")} {
		p.capErr = cause
		if _, _, err := e.Result(t.Context(), "sub-1", id, "task"); !errors.Is(err, cause) {
			t.Fatal(err)
		}
	}
	if data, err := e.ResultBytes(t.Context(), "sub-1", id, "invalid", "", "", ""); data != nil || !errors.Is(err, engine.ErrInvalid) {
		t.Fatal(data, err)
	}
}
