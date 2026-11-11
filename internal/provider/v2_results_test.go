package provider

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type resultReadPort struct {
	PublicV2Port
	result         *pb.CompleteResult
	group          *pb.CollectGroupResponse
	data           []byte
	owner          string
	corrupt        bool
	availability   pb.OrchestratedSessionAvailability
	scopeErr       error
	maximumChunk   uint32
	requestedChunk uint32
}

func (p *resultReadPort) GetOrchestratedSession(_ context.Context, q *pb.GetOrchestratedSessionRequest) (*pb.GetOrchestratedSessionResponse, error) {
	if p.scopeErr != nil {
		return nil, p.scopeErr
	}
	return &pb.GetOrchestratedSessionResponse{Session: &pb.OrchestratedSessionProjection{SessionId: "managed", PrimaryRun: q.RootRun, SourceRevision: 1, Availability: p.availability}}, nil
}
func (p *resultReadPort) ListOrchestratedSessionResults(_ context.Context, q *pb.ListOrchestratedSessionResultsRequest) (*pb.ListOrchestratedSessionResultsResponse, error) {
	a := &pb.ArtifactRef{ArtifactId: "artifact", Kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE, Visibility: pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY, ByteLength: uint64(len(p.data)), Sha256: resultHash(p.data)}
	return &pb.ListOrchestratedSessionResultsResponse{SourceRevision: 1, CapturedPublicationHead: 1, CapturedAt: timestamppb.Now(), Items: []*pb.OrchestratedSessionResult{{ResultId: "result", TaskId: "task", SpecialistRun: &pb.RunRef{RunId: "worker", Workspace: q.RootRun.Workspace}, ArtifactOwner: q.RootRun, PublicationOrder: 1, PublishedAt: timestamppb.Now(), Format: pb.OrchestratedResultFormat_ORCHESTRATED_RESULT_FORMAT_UTF8_TEXT, ByteLength: a.ByteLength, Sha256: a.Sha256, Artifact: a}}}, nil
}
func (p *resultReadPort) CollectSpecialistTask(_ context.Context, q *pb.CollectSpecialistTaskRequest) (*pb.CollectSpecialistTaskResponse, error) {
	member := "worker"
	task := q.TaskId
	digest := p.result.ResultDigest
	resultID := p.result.ResultId
	return &pb.CollectSpecialistTaskResponse{Task: &pb.TaskProjection{TaskId: task, MemberId: member, Outcome: p.result.Identity.TerminalOutcome, AcceptedTaskDigest: p.result.Identity.Source.AcceptedTaskDigest, Identity: &pb.AcceptedTaskIdentity{RoleSnapshotDigest: p.result.Identity.Source.RoleSnapshotDigest, AgentConfigurationDigest: p.result.Identity.Source.AgentConfigurationDigest}, Result: p.result}, Identity: &pb.ManagedDelegationIdentity{Scope: q.Scope, RootPrimaryRun: q.Scope.RootPrimaryRun, SpecialistRun: &pb.RunRef{RunId: member, Workspace: q.Scope.RootPrimaryRun.Workspace}, Facts: &pb.DelegationIdentity{WorkerRef: member, RoleSnapshotDigest: p.result.Identity.Source.RoleSnapshotDigest, AgentConfigurationDigest: p.result.Identity.Source.AgentConfigurationDigest, TaskRef: &task, ResultId: &resultID, ResultDigest: &digest}}}, nil
}
func (p *resultReadPort) CollectGroup(context.Context, *pb.CollectGroupRequest) (*pb.CollectGroupResponse, error) {
	return p.group, nil
}
func (p *resultReadPort) GetArtifact(_ context.Context, q *pb.GetArtifactRequest) (*pb.GetArtifactResponse, error) {
	p.owner = q.Run.RunId
	maximum := p.maximumChunk
	if maximum == 0 {
		maximum = 3
	}
	return &pb.GetArtifactResponse{Artifact: &pb.ArtifactRef{ArtifactId: q.ArtifactId, Kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE, Visibility: pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY, MediaType: "text/plain", ByteLength: uint64(len(p.data)), Sha256: resultHash(p.data)}, MaximumChunkSize: maximum}, nil
}
func (p *resultReadPort) ReadArtifactChunk(_ context.Context, q *pb.ReadArtifactChunkRequest) (*pb.ReadArtifactChunkResponse, error) {
	p.requestedChunk = max(p.requestedChunk, q.Length)
	end := min(uint64(len(p.data)), q.Offset+uint64(q.Length))
	data := append([]byte(nil), p.data[q.Offset:end]...)
	if p.corrupt && len(data) > 0 {
		data[0] ^= 1
	}
	return &pb.ReadArtifactChunkResponse{ArtifactId: q.ArtifactId, Offset: q.Offset, Length: uint32(len(data)), Data: data, TotalByteLength: uint64(len(p.data)), Sha256: resultHash(p.data), Eof: end == uint64(len(p.data))}, nil
}
func resultHash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func testCompleteResult(data []byte) *pb.CompleteResult {
	digest := "sha256:" + strings.Repeat("a", 64)
	ref := &pb.BytesRef{ByteLength: uint64(len(data)), Sha256: "sha256:" + resultHash(data)}
	return &pb.CompleteResult{ResultId: "result", ResultDigest: digest, Identity: &pb.CompleteResultIdentity{Schema: "dolgorae.complete-result/v1", Source: &pb.ResultSource{ScopeKind: "orchestrated_session", ScopeRef: "managed", WorkerRef: "worker", TaskRef: "task", RoleSnapshotDigest: digest, AgentConfigurationDigest: digest, AcceptedTaskDigest: digest}, TerminalOutcome: pb.TaskOutcome_TASK_OUTCOME_COMPLETED, FinalResponse: ref}, FinalResponse: &pb.ContentRef{Content: proto.Clone(ref).(*pb.BytesRef), MediaType: "text/plain", Representation: &pb.ContentRef_InlineBytes{InlineBytes: data}}}
}
func TestResultReadsKeepSourceBindingAndTypedAvailability(t *testing.T) {
	p := &resultReadPort{data: []byte("whole answer"), availability: pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE}
	p.result = testCompleteResult(p.data)
	page, available, err := ListResultsV2(t.Context(), p, eventBinding(), "", 10)
	if err != nil || available != "available" || len(page.Items) != 1 {
		t.Fatal(page, available, err)
	}
	result, available, err := CollectResultV2(t.Context(), p, eventBinding(), "task")
	if err != nil || available != "available" || result.ResultId != "result" {
		t.Fatal(result, available, err)
	}
	p.result.Identity.Source.TaskRef = "different"
	if _, _, err := CollectResultV2(t.Context(), p, eventBinding(), "task"); err == nil {
		t.Fatal("accepted mismatched task provenance")
	}
	p.availability = pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_UNAVAILABLE
	page, available, err = ListResultsV2(t.Context(), p, eventBinding(), "", 10)
	if err != nil || available != "unavailable" || page != nil {
		t.Fatal("unavailable became empty success", page, available, err)
	}
}
func TestOrchestrationReadFailureDoesNotBecomeEmptyResults(t *testing.T) {
	cause := errors.New("no qualified Session root")
	p := &resultReadPort{scopeErr: cause}
	page, availability, err := ListResultsV2(t.Context(), p, eventBinding(), "", 10)
	if !errors.Is(err, cause) || page != nil || availability == "available" {
		t.Fatal("orchestration failure became empty success", page, availability, err)
	}
}
func TestResultContentUsesReturnedOwnerAndCompleteBytes(t *testing.T) {
	p := &resultReadPort{data: []byte("whole result bytes")}
	b := eventBinding()
	ref := &pb.ContentRef{Content: &pb.BytesRef{ByteLength: uint64(len(p.data)), Sha256: "sha256:" + resultHash(p.data)}, MediaType: "text/plain", ArtifactOwner: &pb.RunRef{RunId: "worker", Workspace: refV2(b).Workspace}, Representation: &pb.ContentRef_Artifact{Artifact: &pb.ArtifactRef{ArtifactId: "artifact", Kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE, Visibility: pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY, MediaType: "text/plain", ByteLength: uint64(len(p.data)), Sha256: resultHash(p.data)}}}
	data, err := ReadResultContentV2(t.Context(), p, b, ref)
	if err != nil || string(data) != string(p.data) || p.owner != "worker" {
		t.Fatal(string(data), p.owner, err)
	}
	p.corrupt = true
	if data, err := ReadResultContentV2(t.Context(), p, b, ref); err == nil || data != nil {
		t.Fatal("corrupt result exposed")
	}
	p.corrupt = false
	ref.ArtifactOwner.Workspace = &pb.WorkspaceRef{AbsolutePath: "/other", ExpectedWorkspaceId: "other"}
	if _, err := ReadResultContentV2(t.Context(), p, b, ref); err == nil {
		t.Fatal("foreign workspace owner accepted")
	}
}
func TestCompleteResultRejectsMissingOrPrivateComponents(t *testing.T) {
	r := testCompleteResult([]byte("answer"))
	if err := ValidateCompleteResultV2(r, "managed"); err != nil {
		t.Fatal(err)
	}
	r.Identity.Changes = []*pb.ChangeRef{{Kind: pb.AcceptedChangeKind_ACCEPTED_CHANGE_KIND_ADD, Path: ".dolgorae/private", After: r.Identity.FinalResponse}}
	r.ChangeContents = []*pb.ContentRef{r.FinalResponse}
	if err := ValidateCompleteResultV2(r, "managed"); err == nil {
		t.Fatal("private path admitted")
	}
	r.Identity.Changes[0].Path = "safe.txt"
	r.ChangeContents = nil
	if err := ValidateCompleteResultV2(r, "managed"); err == nil {
		t.Fatal("omitted whole change admitted")
	}
}
func TestGroupResultKeepsCoverageAndRejectsChangedSource(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	worker, task := "worker", "task"
	unknown := "unknown-worker"
	unknownTask := "unknown-task"
	p := &resultReadPort{availability: pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE}
	r := testCompleteResult([]byte("whole result"))
	p.group = &pb.CollectGroupResponse{Group: &pb.GroupProjection{GroupId: "group", SourceRevision: 5, GroupAssignmentDigest: digest,
		Assignment: &pb.GroupAssignmentIdentity{Schema: "dolgorae.group-assignment/v1", ScopeKind: "orchestrated_session", ScopeRef: "managed", Entries: []*pb.GroupAssignmentEntry{{EntryKey: "one", RoleSnapshotDigest: digest, AgentConfigurationDigest: digest, AcceptedTaskDigest: digest}, {EntryKey: "two", RoleSnapshotDigest: digest, AgentConfigurationDigest: digest, AcceptedTaskDigest: digest}}},
		Coverage:   []*pb.GroupSource{{EntryKey: "one", WorkerRef: &worker, TaskRef: &task, RoleSnapshotDigest: &digest, AgentConfigurationDigest: &digest, AcceptedTaskDigest: &digest, State: pb.TaskOutcome_TASK_OUTCOME_COMPLETED, ResultDigest: &digest}, {EntryKey: "two", WorkerRef: &unknown, TaskRef: &unknownTask, State: pb.TaskOutcome_TASK_OUTCOME_UNKNOWN}}}, Results: []*pb.CompleteResult{r}}
	got, available, err := CollectResultGroupV2(t.Context(), p, eventBinding(), "group", "", 20)
	if err != nil || available != "available" || len(got.Group.Coverage) != 2 || got.Group.Coverage[1].ResultDigest != nil {
		t.Fatal(got, available, err)
	}
	r.Identity.Source.RoleSnapshotDigest = "sha256:" + strings.Repeat("b", 64)
	if _, _, err := CollectResultGroupV2(t.Context(), p, eventBinding(), "group", "", 20); err == nil {
		t.Fatal("source digest mismatch accepted")
	}
}

func TestResultManifestReadsExactIdentityAndComponentLinks(t *testing.T) {
	data := []byte("manifest final answer")
	digest := "sha256:" + strings.Repeat("a", 64)
	bytesRef := func(b []byte) map[string]any {
		return map[string]any{"byte_length": len(b), "sha256": "sha256:" + resultHash(b)}
	}
	inline := func(b []byte, media string) map[string]any {
		return map[string]any{"content": bytesRef(b), "media_type": media, "inline_base64": base64.StdEncoding.EncodeToString(b)}
	}
	identity := map[string]any{"schema": "dolgorae.complete-result/v1", "source": map[string]any{"scope_kind": "orchestrated_session", "scope_ref": "managed", "worker_ref": "worker", "task_ref": "task", "role_snapshot_digest": digest, "agent_configuration_digest": digest, "accepted_task_digest": digest}, "terminal_outcome": "completed", "final_response": bytesRef(data), "structured_output_schema": nil, "structured_output": nil, "changes": []any{}, "attachments": []any{}, "safe_failure_code": nil}
	identityBytes, _ := json.Marshal(identity)
	page, _ := json.Marshal(map[string]any{"schema": "dolgorae.result-component-manifest-page/v1", "result_id": "result", "page_index": 0, "components": []any{map[string]any{"selector": "final_response", "content_ref": inline(data, "text/plain")}}})
	manifest, _ := json.Marshal(map[string]any{"schema": "dolgorae.result-component-manifest/v1", "result_id": "result", "result_digest": digest, "identity": map[string]any{"content": bytesRef(identityBytes), "chunks": []any{inline(identityBytes, "application/octet-stream")}}, "component_pages": []any{inline(page, "application/json")}})
	ref := &pb.ContentRef{Content: &pb.BytesRef{ByteLength: uint64(len(manifest)), Sha256: "sha256:" + resultHash(manifest)}, MediaType: "application/json", Representation: &pb.ContentRef_InlineBytes{InlineBytes: manifest}}
	result, err := CompleteResultFromManifestV2(t.Context(), &resultReadPort{}, eventBinding(), ref, "managed")
	if err != nil || result == nil || string(result.FinalResponse.GetInlineBytes()) != string(data) {
		t.Fatal(result, err)
	}
	broken := append([]byte(nil), manifest...)
	broken[0] = '['
	ref.Representation = &pb.ContentRef_InlineBytes{InlineBytes: broken}
	if _, err := CompleteResultFromManifestV2(t.Context(), &resultReadPort{}, eventBinding(), ref, "managed"); err == nil {
		t.Fatal("bad manifest bytes accepted")
	}
}
func TestResultArtifactHonorsProviderAndGulChunkBounds(t *testing.T) {
	data := []byte(strings.Repeat("x", MaximumInline+17))
	for _, maximum := range []uint32{1 << 20, 1024} {
		p := &resultReadPort{data: data, maximumChunk: maximum}
		ref := testCompleteResult(data).FinalResponse
		ref.Representation = &pb.ContentRef_Artifact{Artifact: &pb.ArtifactRef{ArtifactId: "artifact", Kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE, Visibility: pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY, MediaType: "text/plain", ByteLength: uint64(len(data)), Sha256: resultHash(data)}}
		got, err := ReadResultContentV2(t.Context(), p, eventBinding(), ref)
		if err != nil || string(got) != string(data) || p.requestedChunk != min(maximum, uint32(MaximumInline)) {
			t.Fatal(maximum, p.requestedChunk, err)
		}
	}
}

func TestMergedBodyConflictFindingsAndWrongSchemas(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	source := func(key string) map[string]any {
		return map[string]any{"entry_key": key, "worker_ref": "worker-" + key, "task_ref": "task-" + key, "role_snapshot_digest": digest, "agent_configuration_digest": digest, "accepted_task_digest": digest, "state": "completed", "result_digest": digest, "safe_failure_code": nil}
	}
	variant := func(key, claim string) map[string]any {
		return map[string]any{"finding": map[string]any{"finding_key": "same", "claim": claim, "kind": "observation", "stance": "neutral", "confidence": "high", "evidence": []any{map[string]any{"kind": "git_object", "object": strings.Repeat("a", 40)}}, "covered_questions": []string{"question"}, "limitations": []string{}}, "source_entry_keys": []string{key}}
	}
	body := map[string]any{"schema": "dolgorae.merged-findings-output/v1", "algorithm": "merge-exact-findings-v1", "coverage": []any{source("one"), source("two")}, "groups": []any{map[string]any{"finding_key": "same", "conflict": true, "variants": []any{variant("one", "first claim"), variant("two", "different claim")}}}}
	data, err := json.Marshal(body)
	if err != nil || !CheckedMergedOutputJSON(data) {
		t.Fatal("valid conflict refused", err)
	}
	for _, bad := range []string{strings.Replace(string(data), "dolgorae.merged-findings-output/v1", "dolgorae.merged-findings/v1", 1), strings.Replace(string(data), "merge-exact-findings-v1", "different-algorithm", 1), strings.Replace(string(data), "\"conflict\":true", "\"conflict\":false", 1), strings.Replace(string(data), "\"source_entry_keys\":[\"one\"]", "\"source_entry_keys\":[\"absent\"]", 1)} {
		if CheckedMergedOutputJSON([]byte(bad)) {
			t.Fatal("invalid merged schema/provenance accepted", bad)
		}
	}
}

func TestMergedBodySchemaAndDuplicateKeys(t *testing.T) {
	source := `{"entry_key":"one","worker_ref":null,"task_ref":null,"role_snapshot_digest":null,"agent_configuration_digest":null,"accepted_task_digest":null,"state":"unknown","result_digest":null,"safe_failure_code":null}`
	valid := []byte(`{"schema":"dolgorae.merged-findings-output/v1","algorithm":"merge-exact-findings-v1","groups":[],"coverage":[` + source + `]}`)
	if !CheckedMergedOutputJSON(valid) {
		t.Fatal("checked output refused")
	}
	for _, bad := range []string{strings.Replace(string(valid), `"groups":[]`, `"groups":[],"groups":[]`, 1), strings.Replace(string(valid), `"unknown"`, `"completed"`, 1), strings.Replace(string(valid), `"groups":[]`, `"extra":1,"groups":[]`, 1)} {
		if CheckedMergedOutputJSON([]byte(bad)) {
			t.Fatal("malformed merged body admitted")
		}
	}
}
