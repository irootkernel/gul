package api

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type publicationAPIPort struct {
	*resultBytesAPIPort
	cursor string
	limit  uint32
}

func (p *publicationAPIPort) GetOrchestratedSession(_ context.Context, q *pb.GetOrchestratedSessionRequest) (*pb.GetOrchestratedSessionResponse, error) {
	return &pb.GetOrchestratedSessionResponse{Session: &pb.OrchestratedSessionProjection{SessionId: "v2-aggregate", PrimaryRun: q.RootRun, SourceRevision: 1, Availability: pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE}}, nil
}
func (p *publicationAPIPort) ListOrchestratedSessionResults(ctx context.Context, q *pb.ListOrchestratedSessionResultsRequest) (*pb.ListOrchestratedSessionResultsResponse, error) {
	p.cursor, p.limit = q.GetPageCursor(), q.Limit
	meta, err := p.GetArtifact(ctx, &pb.GetArtifactRequest{Run: q.RootRun, ArtifactId: "published-artifact", Controller: q.Controller})
	if err != nil {
		return nil, err
	}
	return &pb.ListOrchestratedSessionResultsResponse{SourceRevision: 1, CapturedPublicationHead: 1, CapturedAt: timestamppb.Now(), Items: []*pb.OrchestratedSessionResult{{ResultId: "published-result", TaskId: "legacy-task-absent-from-broker", SpecialistRun: &pb.RunRef{RunId: "legacy-worker", Workspace: q.RootRun.Workspace}, ArtifactOwner: q.RootRun, PublicationOrder: 1, PublishedAt: timestamppb.Now(), Format: pb.OrchestratedResultFormat_ORCHESTRATED_RESULT_FORMAT_UTF8_TEXT, ByteLength: meta.Artifact.ByteLength, Sha256: meta.Artifact.Sha256, Artifact: meta.Artifact}}}, nil
}
func (*publicationAPIPort) CollectSpecialistTask(context.Context, *pb.CollectSpecialistTaskRequest) (*pb.CollectSpecialistTaskResponse, error) {
	panic("publication must never be collected from Broker")
}
func TestV2PublishedResultHTTPPageAndChunks(t *testing.T) {
	f, e := readFixture(t)
	p := &publicationAPIPort{resultBytesAPIPort: &resultBytesAPIPort{data: []byte("published 한글 final")}}
	e.V2Port = p
	e.Workspaces = apiV2Revalidator{entry: workspace.Attachment{SubjectID: "owner", ID: "v2-workspace", CanonicalRoot: f.fileRoot, ProviderID: "v2-provider"}}
	e.Controllers = &apiV2ControllerStore{bindings: map[string]engine.AllocatedCredential{"owner\x00v2-binding": {InstanceID: "instance", Carrier: bindingmodel.Carrier{AbsolutePath: "/private/controller.json", ControllerID: "controller", Generation: 1}}}}
	token, csrf := loginFixture(t, f, "")
	client := rpc.NewConversationServiceClient(f.server.Client(), f.server.URL)
	page, err := client.ListResults(t.Context(), authHeaders(f, &v2.ListResultsRequest{SessionId: "v2-session", PageCursor: "original-page", Limit: 17}, token, csrf))
	if err != nil || len(page.Msg.Items) != 1 {
		t.Fatal(page, err)
	}
	item := page.Msg.Items[0]
	if item.PublicationPageCursor != "original-page" || item.PublicationPageLimit != 17 {
		t.Fatal(item)
	}
	q := &v2.ReadResultChunkRequest{SessionId: "v2-session", Kind: "publication", SourceId: item.ResultId, ResultId: item.ResultId, Selector: "final", ExpectedByteLength: item.ByteLength, ExpectedSha256: item.Sha256, Length: 1024, PublicationPageCursor: item.PublicationPageCursor, PublicationPageLimit: item.PublicationPageLimit}
	got, err := client.ReadResultChunk(t.Context(), authHeaders(f, q, token, csrf))
	if err != nil || !bytes.Equal(got.Msg.Data, p.data) || !got.Msg.Eof || p.cursor != "original-page" || p.limit != 17 {
		t.Fatal(got, err, p.cursor, p.limit)
	}
	p.data = nil
	empty := proto.Clone(q).(*v2.ReadResultChunkRequest)
	empty.ExpectedByteLength, empty.ExpectedSha256, empty.Length = 0, p.hash(), 1
	emptyReply, err := client.ReadResultChunk(t.Context(), authHeaders(f, empty, token, csrf))
	if err != nil || len(emptyReply.Msg.Data) != 0 || !emptyReply.Msg.Eof || emptyReply.Msg.TotalByteLength != 0 || emptyReply.Msg.Sha256 != p.hash() {
		t.Fatal("empty publication was not verified through HTTP", emptyReply, err)
	}
	for _, mutate := range []func(*v2.ReadResultChunkRequest){
		func(v *v2.ReadResultChunkRequest) { v.SourceId = "foreign" },
		func(v *v2.ReadResultChunkRequest) { v.PublicationPageLimit = 0 },
		func(v *v2.ReadResultChunkRequest) { v.PublicationPageLimit = 101 },
		func(v *v2.ReadResultChunkRequest) { v.PublicationPageCursor = strings.Repeat("x", 4097) },
		func(v *v2.ReadResultChunkRequest) { v.Kind = "merged" },
		func(v *v2.ReadResultChunkRequest) { v.Selector = "structured" },
	} {
		bad := proto.Clone(q).(*v2.ReadResultChunkRequest)
		mutate(bad)
		if got, err := client.ReadResultChunk(t.Context(), authHeaders(f, bad, token, csrf)); got != nil || connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatal(got, err)
		}
	}
	bad := proto.Clone(q).(*v2.ReadResultChunkRequest)
	bad.ExpectedSha256 = strings.Repeat("0", 64)
	if got, err := client.ReadResultChunk(t.Context(), authHeaders(f, bad, token, csrf)); got != nil || connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatal(got, err)
	}
}
