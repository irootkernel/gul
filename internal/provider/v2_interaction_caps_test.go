package provider

import (
	"fmt"
	"strings"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

func TestV2InteractionLocalCapsWithLargerProviderBounds(t *testing.T) {
	b, run, raw, caps := interactionProjectionFixture("file")
	caps.Interactions.MaximumSafePayloadBytes = 16 << 20
	caps.Interactions.MaximumResponseBytes = 128 << 10
	changes := raw.GetFileChangeApproval().GetInlineChanges()
	changes.Items = nil
	// Paths are individually valid; their encoded aggregate reaches the local cap.
	for proto.Size(raw) < MaximumReceive-10000 {
		path := fmt.Sprintf("src/%04d-", len(changes.Items)) + strings.Repeat("x", 4087)
		changes.Items = append(changes.Items, &pb.FileChangeProjection{Path: &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: path}}, Kind: pb.FileChangeKind_FILE_CHANGE_KIND_UPDATE})
	}
	tails := make([]*pb.FileChangeProjection, 3)
	for i := range tails {
		tails[i] = &pb.FileChangeProjection{Path: &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: ""}}, Kind: pb.FileChangeKind_FILE_CHANGE_KIND_UPDATE}
		changes.Items = append(changes.Items, tails[i])
	}
	n := (MaximumReceive - proto.Size(raw)) / 3
	for i, tail := range tails {
		tail.Path.Value = &pb.PathProjection_Utf8Path{Utf8Path: strings.Repeat(string(rune('a'+i)), n)}
	}
	last := tails[2]
	// Exact encoded boundary, including changing protobuf length prefixes.
	for range 8 {
		last.Path.Value = &pb.PathProjection_Utf8Path{Utf8Path: strings.Repeat("z", n)}
		delta := MaximumReceive - proto.Size(raw)
		if delta == 0 {
			break
		}
		n += delta
	}
	if proto.Size(raw) != MaximumReceive || n < 2 || n >= 4096 {
		t.Fatalf("invalid exact fixture: bytes=%d path=%d", proto.Size(raw), n)
	}
	for _, delta := range []int{-1, 0, 1} {
		last.Path.Value = &pb.PathProjection_Utf8Path{Utf8Path: strings.Repeat("z", n+delta)}
		if proto.Size(raw) != MaximumReceive+delta {
			t.Fatal("boundary moved unexpectedly")
		}
		card, err := DecodeCardDetailV2(b, run, raw, caps)
		if (err != nil) != (delta > 0) {
			t.Fatalf("local payload boundary %d: %v", delta, err)
		}
		if err == nil && card.MaximumResponseBytes != MaximumInteractionResponse {
			t.Fatal("provider raised local response cap", card.MaximumResponseBytes)
		}
	}
	// Also retain the lower provider response bound independently of the local cap.
	caps.Interactions.MaximumResponseBytes = 1024
	last.Path.Value = &pb.PathProjection_Utf8Path{Utf8Path: strings.Repeat("z", n)}
	card, err := DecodeCardDetailV2(b, run, raw, caps)
	if err != nil || card.MaximumResponseBytes != 1024 {
		t.Fatal("provider lower response bound lost", card.MaximumResponseBytes, err)
	}
}
