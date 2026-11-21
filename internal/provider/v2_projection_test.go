package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestV2PolicyVerificationAndWriterAuthorityStayDistinct(t *testing.T) {
	for _, row := range []struct {
		name             string
		active, verified bool
		policy           pb.EffectiveAccess
		want             string
	}{
		{"verified-write-without-authority", false, true, pb.EffectiveAccess_EFFECTIVE_ACCESS_WRITE, "write_policy_verified"},
		{"unverified-write-without-authority", false, false, pb.EffectiveAccess_EFFECTIVE_ACCESS_WRITE, "write_policy_unverified"},
		{"active-unverified-policy", true, false, pb.EffectiveAccess_EFFECTIVE_ACCESS_WRITE, "writer_verified"},
		{"active-verified-write", true, true, pb.EffectiveAccess_EFFECTIVE_ACCESS_WRITE, "write"},
		{"active-verified-read", true, true, pb.EffectiveAccess_EFFECTIVE_ACCESS_READ, "writer_read_only"},
		{"verified-read-on-editable-creation", false, true, pb.EffectiveAccess_EFFECTIVE_ACCESS_READ, "read_only"},
		{"unverified-read", false, false, pb.EffectiveAccess_EFFECTIVE_ACCESS_READ, "read_only_unverified"},
	} {
		t.Run(row.name, func(t *testing.T) {
			run := &pb.RunProjection{
				RunId: "run", WorkspaceId: "workspace", RequestedMode: pb.CreationMode_CREATION_MODE_WRITABLE,
				ControlMode: pb.ControlMode_CONTROL_MODE_DIRECT_INTERACTIVE,
				Lifecycle:   pb.RunLifecycle_RUN_LIFECYCLE_IDLE, StateRevision: 1, EventCursor: "1",
				Stamp:           &pb.ProjectionStamp{CapturedHeadCursor: "1", RunStateRevision: 1},
				Controller:      &pb.ControllerProjection{ControllerId: "controller", Generation: 1},
				Configuration:   &pb.RunConfigurationProjection{},
				EffectivePolicy: &pb.EffectivePolicyProjection{Access: row.policy, Verification: pb.PolicyVerification_POLICY_VERIFICATION_UNVERIFIED},
			}
			if row.verified {
				run.EffectivePolicy.Verification = pb.PolicyVerification_POLICY_VERIFICATION_VERIFIED
			}
			if row.active {
				run.WriterAuthority = &pb.WriterAuthorityProjection{State: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE}
			}
			snap, err := ProjectionFromRunV2(run, eventBinding())
			if err != nil || snap.EffectiveAccess != row.want || snap.Mode != "can_edit" {
				t.Fatalf("access=%s mode=%s err=%v", snap.EffectiveAccess, snap.Mode, err)
			}
		})
	}
}

type inlinePagesPort struct {
	PublicV2Port
	list func(context.Context, *pb.ListRunTimelineItemsRequest) (*pb.ListRunTimelineItemsResponse, error)
}

func (p inlinePagesPort) ListRunTimelineItems(ctx context.Context, q *pb.ListRunTimelineItemsRequest) (*pb.ListRunTimelineItemsResponse, error) {
	return p.list(ctx, q)
}

func TestV2InlineOriginalUsesIssuedPageTokensWithoutArithmetic(t *testing.T) {
	body := strings.Repeat("large response ", 22000)
	sum := sha256.Sum256([]byte(body))
	artifact := Artifact{ID: "4", Length: uint64(len(body)), SHA256: hex.EncodeToString(sum[:]), MediaType: "text/plain; charset=utf-8"}
	makePage := func(cursor, text, next string) *pb.ListRunTimelineItemsResponse {
		p := &pb.ListRunTimelineItemsResponse{CapturedHeadCursor: "9", CompletePage: true,
			Items: []*pb.TimelineItem{{Cursor: cursor, RunId: "run", OccurredAt: timestamppb.Now(), Type: pb.TimelineItemType_TIMELINE_ITEM_TYPE_ASSISTANT_RESPONSE_FINAL, Content: &pb.TimelineItem_InlineText{InlineText: text}}}}
		if next != "" {
			p.NextAfterCursor = proto.String(next)
		}
		sealPage(p)
		return p
	}
	for _, mode := range []string{"valid", "missing", "corrupt", "cycle"} {
		t.Run(mode, func(t *testing.T) {
			var calls []string
			port := inlinePagesPort{list: func(_ context.Context, q *pb.ListRunTimelineItemsRequest) (*pb.ListRunTimelineItemsResponse, error) {
				calls = append(calls, q.AfterCursor)
				switch {
				case q.Direction == pb.TimelineDirection_TIMELINE_DIRECTION_LATEST && q.AfterCursor == "":
					return makePage("9", "latest", ""), nil
				case q.Direction == pb.TimelineDirection_TIMELINE_DIRECTION_FORWARD && q.AfterCursor == "0":
					return makePage("2", "older", "999999"), nil
				case q.Direction == pb.TimelineDirection_TIMELINE_DIRECTION_FORWARD && q.AfterCursor == "999999":
					if mode == "missing" {
						return makePage("3", "absent", ""), nil
					}
					if mode == "cycle" {
						return makePage("3", "not target", "999999"), nil
					}
					text := body
					if mode == "corrupt" {
						text += "changed"
					}
					return makePage("4", text, ""), nil
				default:
					t.Fatal("fabricated after token")
					return nil, ErrInvalid
				}
			}}
			a, err := NewV2(port, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := a.ReadOriginal(t.Context(), eventBinding(), artifact)
			if mode == "valid" {
				if err != nil || string(got) != body {
					t.Fatal("complete inline original unavailable", err)
				}
			} else if !errors.Is(err, ErrInvalid) || got != nil {
				t.Fatal("missing/corrupt/cyclic source accepted")
			}
			if strings.Join(calls, ",") != ",0,999999" {
				t.Fatal("did not retain issued paging sequence", calls)
			}
		})
	}
}

func TestV2NumericLookingPageTokenIsStillOpaque(t *testing.T) {
	body := strings.Repeat("answer", MaximumInline/len("answer")+1)
	p := &v2PagePort{page: &pb.ListRunTimelineItemsResponse{CapturedHeadCursor: "9", CompletePage: true, Items: []*pb.TimelineItem{{RunId: "run", Cursor: "4", OccurredAt: timestamppb.Now(), Type: pb.TimelineItemType_TIMELINE_ITEM_TYPE_ASSISTANT_RESPONSE_FINAL, Content: &pb.TimelineItem_InlineText{InlineText: body}}}}}
	sealPage(p.page)
	a, err := NewV2(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	page, err := a.Timeline(t.Context(), eventBinding(), "999999")
	if err != nil {
		t.Fatal("page token was interpreted as item sequence", err)
	}
	if p.requests[0].AfterCursor != "999999" {
		t.Fatal("page token changed")
	}
	if len(page.Items) != 1 || page.Items[0].Text != "" || page.Items[0].Artifact == nil || page.InlineOriginals["4"] != body {
		t.Fatal("oversized original was lost or exposed as inline list content")
	}
}
