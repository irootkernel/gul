package v2fixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/provider"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
)

func TestAcceptedLegacyPublicV2NeverGrantsModernSubmit(t *testing.T) {
	f, workspace := prepared(t)
	c := login(t, f)
	created := createPublic(t, f, c, workspace, "legacy-boundary", v2.SessionMode_SESSION_MODE_CAN_EDIT)
	id, run := created.Session.SessionId, f.Provider.IDs()[0]
	if err := f.Provider.Complete(run, "retained legacy final response"); err != nil {
		t.Fatal(err)
	}
	// Reclassify only the explicit provider fixture. The local modern creation
	// mode deliberately remains known: it must never override current compatibility.
	f.Provider.mu.Lock()
	f.Provider.runs[run].run.RecordCompatibility = pb.RecordCompatibility_RECORD_COMPATIBILITY_ACCEPTED_LEGACY_READ_RECOVER_CLOSE
	f.Provider.mu.Unlock()
	client := gulv2connect.NewSessionServiceClient(f.HTTP, f.Host.Origin())
	draft, err := client.SaveDraft(t.Context(), authorized(f, c, connect.NewRequest(&v2.SaveDraftRequest{SessionId: id, ExpectedRevision: created.Draft.Revision, Content: "must remain a draft"}), true))
	if err != nil {
		t.Fatal(err)
	}
	before := f.Provider.Stats().Submits
	_, err = client.Submit(t.Context(), authorized(f, c, connect.NewRequest(&v2.SubmitRequest{SessionId: id, ConsumedDraftRevision: draft.Msg.Revision, ClientAttemptId: "refuse-legacy-submit"}), true))
	if err == nil || f.Provider.Stats().Submits != before {
		t.Fatal("accepted legacy gained modern Submit authority", err)
	}
	after, err := client.GetDraft(t.Context(), authorized(f, c, connect.NewRequest(&v2.GetDraftRequest{SessionId: id}), false))
	if err != nil || after.Msg.Revision != draft.Msg.Revision || after.Msg.Content != draft.Msg.Content {
		t.Fatal("refused legacy Submit changed draft", after, err)
	}
	// Add only the optional results port needed to route the retained artifact
	// through the real public v2 handler. Specialist/group fixtures stay unavailable.
	e := f.Runtime.Reads
	e.AttachV2(legacyArtifactPort{f.Provider}, e.V2Store, e.Workspaces, e.Controllers, e.Provisioning, e.ProvisioningFile)
	body := []byte("retained accepted-legacy result bytes")
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	f.Provider.mu.Lock()
	state := f.Provider.runs[run]
	state.artifacts["legacy-result"] = timelineArtifact{data: body, kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE}
	state.run.Recovery = &pb.RecoveryProjection{State: pb.RecoveryState_RECOVERY_STATE_REQUIRED, RequiredAction: pb.RecoveryAction_RECOVERY_ACTION_RECOVER_RUN}
	state.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECOVER_RUN
	f.Provider.mu.Unlock()
	operator := gulv2connect.NewOperatorServiceClient(f.HTTP, f.Host.Origin())
	beforeRecovery := f.Provider.Stats().Calls["RecoverRun"]
	recovered, err := operator.RecoverRun(t.Context(), authorized(f, c, connect.NewRequest(&v2.RecoverRunRequest{SessionId: id, ClientRequestId: "legacy-recover", Confirmed: true}), true))
	if err != nil || recovered.Msg.Status != v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED || f.Provider.Stats().Calls["RecoverRun"] != beforeRecovery+1 {
		t.Fatal("accepted-legacy recovery failed", recovered, err)
	}
	read, err := client.GetSession(t.Context(), authorized(f, c, connect.NewRequest(&v2.GetSessionRequest{SessionId: id}), false))
	if err != nil || read.Msg.Session.SessionId != id || read.Msg.Session.State == v2.SessionState_SESSION_STATE_CLOSED {
		t.Fatal("idle recovery invented closure or changed identity", read, err)
	}
	results := gulv2connect.NewConversationServiceClient(f.HTTP, f.Host.Origin())
	checkResult := func() {
		t.Helper()
		meta, err := results.GetMergedResult(t.Context(), authorized(f, c, connect.NewRequest(&v2.GetMergedResultRequest{SessionId: id, ArtifactId: "legacy-result"}), false))
		if err != nil || meta.Msg.Availability != "available" || meta.Msg.Sha256 != hash || meta.Msg.ByteLength != uint64(len(body)) {
			t.Fatal("retained legacy result metadata", meta, err)
		}
		chunk, err := results.ReadResultChunk(t.Context(), authorized(f, c, connect.NewRequest(&v2.ReadResultChunkRequest{SessionId: id, Kind: "merged", SourceId: "legacy-result", Selector: "body", Length: uint32(len(body)), ExpectedByteLength: uint64(len(body)), ExpectedSha256: hash}), false))
		if err != nil || string(chunk.Msg.Data) != string(body) || !chunk.Msg.Eof {
			t.Fatal("retained legacy result bytes", chunk, err)
		}
	}
	checkResult()
	beforeClose := f.Provider.Stats().Closes
	var closed *connect.Response[v2.RunActionResponse]
	deadline := time.Now().Add(3 * time.Second)
	for {
		closed, err = operator.Close(t.Context(), authorized(f, c, connect.NewRequest(&v2.CloseRequest{SessionId: id, ClientRequestId: "legacy-close", Confirmed: true}), true))
		if err != nil || closed.Msg.Status == v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED || time.Now().After(deadline) {
			break
		}
	}
	if err != nil || closed.Msg.Status != v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED || f.Provider.Stats().Closes != beforeClose+1 {
		t.Fatal("accepted-legacy close", closed, err)
	}
	checkResult()
	account, err := f.Store.Auth().PasswordAccount(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	binding, err := f.Store.Presentation().Binding(t.Context(), account.SubjectID, id)
	if err != nil || binding.RunID != run || binding.WorkspaceID != workspace || binding.ID != id || f.Provider.Stats().Submits != before {
		t.Fatal("legacy read/recover/close changed original binding or dispatched Submit", binding, err)
	}
}

type legacyArtifactPort struct{ *Provider }

var _ provider.ResultsV2Port = legacyArtifactPort{}

func (legacyArtifactPort) ListOrchestratedSessionResults(context.Context, *pb.ListOrchestratedSessionResultsRequest) (*pb.ListOrchestratedSessionResultsResponse, error) {
	return nil, unavailable()
}
func (legacyArtifactPort) CollectSpecialistTask(context.Context, *pb.CollectSpecialistTaskRequest) (*pb.CollectSpecialistTaskResponse, error) {
	return nil, unavailable()
}
func (legacyArtifactPort) CollectGroup(context.Context, *pb.CollectGroupRequest) (*pb.CollectGroupResponse, error) {
	return nil, unavailable()
}
