package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/workspace"
)

type resultBytesAPIPort struct {
	provider.ResultsV2Port
	data []byte
}

func (p *resultBytesAPIPort) GetCapabilities(context.Context, *pb.GetCapabilitiesRequest) (*pb.GetCapabilitiesResponse, error) {
	return &pb.GetCapabilitiesResponse{Context: &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: "result-fixture"}, DescriptorSha256: provider.H1Descriptor, SupportedMethods: provider.RequiredT8MethodsV2()}, nil
}

func (p *resultBytesAPIPort) VerifyController(_ context.Context, q *pb.VerifyControllerRequest) (*pb.VerifyControllerResponse, error) {
	subject := "owner"
	return &pb.VerifyControllerResponse{RunId: q.Run.RunId, Controller: &pb.ControllerProjection{ControllerId: q.Controller.ExpectedControllerId, InstanceId: "instance", Generation: q.Controller.ExpectedControllerGeneration, Kind: pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT, SubjectId: &subject}}, nil
}
func (p *resultBytesAPIPort) hash() string {
	sum := sha256.Sum256(p.data)
	return hex.EncodeToString(sum[:])
}
func (p *resultBytesAPIPort) GetArtifact(_ context.Context, q *pb.GetArtifactRequest) (*pb.GetArtifactResponse, error) {
	return &pb.GetArtifactResponse{Artifact: &pb.ArtifactRef{ArtifactId: q.ArtifactId, Kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE, Visibility: pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY, MediaType: "text/plain", ByteLength: uint64(len(p.data)), Sha256: p.hash()}, MaximumChunkSize: 1 << 20}, nil
}
func (p *resultBytesAPIPort) ReadArtifactChunk(_ context.Context, q *pb.ReadArtifactChunkRequest) (*pb.ReadArtifactChunkResponse, error) {
	end := min(q.Offset+uint64(q.Length), uint64(len(p.data)))
	return &pb.ReadArtifactChunkResponse{ArtifactId: q.ArtifactId, Offset: q.Offset, Data: bytes.Clone(p.data[q.Offset:end]), Length: uint32(end - q.Offset), TotalByteLength: uint64(len(p.data)), Sha256: p.hash(), Eof: end == uint64(len(p.data))}, nil
}
func TestV2ResultHTTPBytesRejectMismatchAndOversizeChunks(t *testing.T) {
	f, e := readFixture(t)
	port := &resultBytesAPIPort{data: []byte(strings.Repeat("result ", 40000))}
	e.V2Port = port
	e.Workspaces = apiV2Revalidator{entry: workspace.Attachment{SubjectID: "owner", ID: "v2-workspace", CanonicalRoot: f.fileRoot, ProviderID: "v2-provider"}}
	e.Controllers = &apiV2ControllerStore{bindings: map[string]engine.AllocatedCredential{
		"owner\x00v2-binding": {InstanceID: "instance", Carrier: bindingmodel.Carrier{AbsolutePath: "/private/controller.json", ControllerID: "controller", Generation: 1}},
	}}
	token, csrf := loginFixture(t, f, "")
	client := rpc.NewConversationServiceClient(f.server.Client(), f.server.URL)
	merged, err := client.GetMergedResult(t.Context(), authHeaders(f, &v2.GetMergedResultRequest{SessionId: "v2-session", ArtifactId: "artifact"}, token, csrf))
	if err != nil || merged.Msg.ByteLength != uint64(len(port.data)) || merged.Msg.Sha256 != port.hash() || merged.Msg.CheckedMergedBody {
		t.Fatal(merged, err)
	}
	request := func(hash string, total uint64, length uint32) (*connect.Response[v2.ReadResultChunkResponse], error) {
		return client.ReadResultChunk(t.Context(), authHeaders(f, &v2.ReadResultChunkRequest{SessionId: "v2-session", Kind: "merged", SourceId: "artifact", Selector: "body", ExpectedByteLength: total, ExpectedSha256: hash, Length: length}, token, csrf))
	}
	chunk, err := request(port.hash(), uint64(len(port.data)), provider.MaximumInline)
	if err != nil || !bytes.Equal(chunk.Msg.Data, port.data[:provider.MaximumInline]) || chunk.Msg.Eof {
		t.Fatal(chunk, err)
	}
	for _, q := range []struct {
		hash  string
		total uint64
	}{{strings.Repeat("0", 64), uint64(len(port.data))}, {port.hash(), uint64(len(port.data) + 1)}} {
		response, err := request(q.hash, q.total, provider.MaximumInline)
		if connect.CodeOf(err) != connect.CodeFailedPrecondition || response != nil {
			t.Fatal("mismatched body was released", response, err)
		}
	}
	if _, err := request(port.hash(), uint64(len(port.data)), provider.MaximumInline+1); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("oversized chunk admitted", err)
	}
}
