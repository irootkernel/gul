package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/proto"
)

type cachedResultPort struct {
	provider.ResultsV2Port
	data           []byte
	metadataOwners []string
}

func (p *cachedResultPort) GetArtifact(_ context.Context, q *pb.GetArtifactRequest) (*pb.GetArtifactResponse, error) {
	p.metadataOwners = append(p.metadataOwners, q.Run.RunId)
	sum := sha256.Sum256(p.data)
	return &pb.GetArtifactResponse{Artifact: &pb.ArtifactRef{ArtifactId: q.ArtifactId, Kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE, Visibility: pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY, MediaType: "text/plain", ByteLength: uint64(len(p.data)), Sha256: hex.EncodeToString(sum[:])}, MaximumChunkSize: 1024}, nil
}
func (p *cachedResultPort) ReadArtifactChunk(_ context.Context, q *pb.ReadArtifactChunkRequest) (*pb.ReadArtifactChunkResponse, error) {
	sum := sha256.Sum256(p.data)
	end := min(q.Offset+uint64(q.Length), uint64(len(p.data)))
	return &pb.ReadArtifactChunkResponse{ArtifactId: q.ArtifactId, Offset: q.Offset, Data: p.data[q.Offset:end], Length: uint32(end - q.Offset), TotalByteLength: uint64(len(p.data)), Sha256: hex.EncodeToString(sum[:]), Eof: end == uint64(len(p.data))}, nil
}
func TestResultCacheChecksOwnerBeforeHitAndSeparatesOwners(t *testing.T) {
	p := &cachedResultPort{data: []byte("verified bytes")}
	e := &Engine{}
	b := provider.Bound{Binding: session.Binding{RunID: "root", SubjectID: "subject"}, Workspace: workspace.Attachment{ProviderID: "workspace", CanonicalRoot: "/workspace"}}
	sum := sha256.Sum256(p.data)
	hash := hex.EncodeToString(sum[:])
	ref := &pb.ContentRef{Content: &pb.BytesRef{ByteLength: uint64(len(p.data)), Sha256: "sha256:" + hash}, MediaType: "text/plain", ArtifactOwner: &pb.RunRef{RunId: "worker-a", Workspace: &pb.WorkspaceRef{AbsolutePath: "/workspace", ExpectedWorkspaceId: "workspace"}}, Representation: &pb.ContentRef_Artifact{Artifact: &pb.ArtifactRef{ArtifactId: "artifact", Kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE, Visibility: pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY, MediaType: "text/plain", ByteLength: uint64(len(p.data)), Sha256: hash}}}
	if _, err := e.cachedResultContent(t.Context(), p, b, "subject", "session", ref); err != nil {
		t.Fatal(err)
	}
	foreign := proto.Clone(ref).(*pb.ContentRef)
	foreign.ArtifactOwner.Workspace.AbsolutePath = "/foreign"
	if _, err := e.cachedResultContent(t.Context(), p, b, "subject", "session", foreign); err == nil {
		t.Fatal("cache hit bypassed foreign owner validation")
	}
	second := proto.Clone(ref).(*pb.ContentRef)
	second.ArtifactOwner.RunId = "worker-b"
	if _, err := e.cachedResultContent(t.Context(), p, b, "subject", "session", second); err != nil {
		t.Fatal(err)
	}
	if len(p.metadataOwners) != 2 || p.metadataOwners[0] != "worker-a" || p.metadataOwners[1] != "worker-b" {
		t.Fatal("owner cache identity was lost", p.metadataOwners)
	}
}
