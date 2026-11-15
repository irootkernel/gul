package provider

import (
	"bytes"
	"context"
	"strings"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

type publicationReadPort struct {
	*resultReadPort
	mutate func(*pb.ListOrchestratedSessionResultsResponse)
	cursor string
	limit  uint32
}

func (p *publicationReadPort) ListOrchestratedSessionResults(ctx context.Context, q *pb.ListOrchestratedSessionResultsRequest) (*pb.ListOrchestratedSessionResultsResponse, error) {
	p.cursor, p.limit = q.GetPageCursor(), q.Limit
	page, err := p.resultReadPort.ListOrchestratedSessionResults(ctx, q)
	page.Items[0].Artifact.MediaType = "text/plain"
	if p.mutate != nil {
		p.mutate(page)
	}
	return page, err
}
func (*publicationReadPort) CollectSpecialistTask(context.Context, *pb.CollectSpecialistTaskRequest) (*pb.CollectSpecialistTaskResponse, error) {
	panic("a publication is not a successor Task")
}
func publicationPort() *publicationReadPort {
	return &publicationReadPort{resultReadPort: &resultReadPort{data: []byte("published 한글 bytes"), availability: pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE}}
}
func TestPublicationReadsExactPageAndRootArtifactWithoutBroker(t *testing.T) {
	p := publicationPort()
	b := eventBinding()
	ref, availability, err := PublishedResultContentV2(t.Context(), p, b, "result", "opaque-original-page", 17)
	if err != nil || availability != "available" || ref == nil || p.cursor != "opaque-original-page" || p.limit != 17 {
		t.Fatal(ref, availability, err, p.cursor, p.limit)
	}
	if !proto.Equal(ref.ArtifactOwner, refV2(b)) {
		t.Fatal("publication owner changed", ref)
	}
	data, err := ReadResultContentV2(t.Context(), p, b, ref)
	if err != nil || !bytes.Equal(data, p.data) || p.owner != b.Binding.RunID {
		t.Fatal(string(data), err, p.owner)
	}
	p.corrupt = true
	if data, err := ReadResultContentV2(t.Context(), p, b, ref); err == nil || data != nil {
		t.Fatal("corrupt publication released", data, err)
	}
}
func TestPublicationRejectsForeignDuplicateAndNonFinalReferences(t *testing.T) {
	cases := map[string]func(*pb.ListOrchestratedSessionResultsResponse){
		"foreign owner": func(v *pb.ListOrchestratedSessionResultsResponse) {
			v.Items[0].ArtifactOwner = proto.Clone(v.Items[0].ArtifactOwner).(*pb.RunRef)
			v.Items[0].ArtifactOwner.RunId = "foreign"
		},
		"duplicate": func(v *pb.ListOrchestratedSessionResultsResponse) {
			v.Items = append(v.Items, proto.Clone(v.Items[0]).(*pb.OrchestratedSessionResult))
		},
		"nonfinal": func(v *pb.ListOrchestratedSessionResultsResponse) {
			v.Items[0].Artifact.Kind = pb.ArtifactKind_ARTIFACT_KIND_FILE_CHANGE_DIFF
		},
		"observer": func(v *pb.ListOrchestratedSessionResultsResponse) {
			v.Items[0].Artifact.Visibility = pb.ArtifactVisibility_ARTIFACT_VISIBILITY_OBSERVER
		},
		"nontext": func(v *pb.ListOrchestratedSessionResultsResponse) { v.Items[0].Artifact.MediaType = "application/json" },
		"charset": func(v *pb.ListOrchestratedSessionResultsResponse) {
			v.Items[0].Artifact.MediaType = "text/plain; charset=iso-8859-1"
		},
		"length": func(v *pb.ListOrchestratedSessionResultsResponse) { v.Items[0].ByteLength++ },
		"hash":   func(v *pb.ListOrchestratedSessionResultsResponse) { v.Items[0].Sha256 = strings.Repeat("0", 64) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p := publicationPort()
			p.mutate = mutate
			if ref, _, err := PublishedResultContentV2(t.Context(), p, eventBinding(), "result", "", 50); err == nil || ref != nil {
				t.Fatal("invalid publication accepted", ref, err)
			}
		})
	}
}
func TestPublicationMissingAndInvalidPagesDoNotScanOrInventResults(t *testing.T) {
	p := publicationPort()
	if ref, availability, err := PublishedResultContentV2(t.Context(), p, eventBinding(), "missing", "page", 9); err != nil || availability != "available" || ref != nil {
		t.Fatal(ref, availability, err)
	}
	for _, q := range []struct {
		cursor string
		limit  uint32
	}{{"", 0}, {"", 101}, {strings.Repeat("x", 4097), 50}} {
		if ref, _, err := PublishedResultContentV2(t.Context(), p, eventBinding(), "result", q.cursor, q.limit); err == nil || ref != nil {
			t.Fatal(ref, err)
		}
	}
}
