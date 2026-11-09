package provider

import (
	"context"
	"strings"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func nativeInteractionTimeline() *pb.ListRunTimelineItemsResponse {
	item := func(cursor string, kind pb.TimelineItemType) *pb.TimelineItem {
		return &pb.TimelineItem{RunId: "run", TurnId: "turn", Cursor: cursor, Type: kind, OccurredAt: timestamppb.Now()}
	}
	user := item("22", pb.TimelineItemType_TIMELINE_ITEM_TYPE_USER_INPUT_ACCEPTED)
	user.Content = &pb.TimelineItem_InlineText{InlineText: "prompt"}
	opened := item("24", pb.TimelineItemType_TIMELINE_ITEM_TYPE_INTERACTION_OPENED)
	opened.InteractionId = proto.String("interaction")
	opened.Status = pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_OPENED.Enum()
	opened.InteractionKind = pb.InteractionKind_INTERACTION_KIND_PERMISSION_REQUEST.Enum()
	opened.InteractionStatus = pb.InteractionStatus_INTERACTION_STATUS_PENDING.Enum()
	opened.InteractionSafeTitle = proto.String("Permission approval requested")
	resolved := proto.Clone(opened).(*pb.TimelineItem)
	resolved.Cursor = "26"
	resolved.Type = pb.TimelineItemType_TIMELINE_ITEM_TYPE_INTERACTION_RESOLVED
	resolved.Status = pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_RESOLVED.Enum()
	resolved.InteractionStatus = pb.InteractionStatus_INTERACTION_STATUS_RESOLVED.Enum()
	final := item("28", pb.TimelineItemType_TIMELINE_ITEM_TYPE_ASSISTANT_RESPONSE_FINAL)
	final.Content = &pb.TimelineItem_InlineText{InlineText: "later final"}
	terminal := item("29", pb.TimelineItemType_TIMELINE_ITEM_TYPE_TURN_TERMINAL)
	terminal.Status = pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_OUTCOME_UNKNOWN.Enum()
	page := &pb.ListRunTimelineItemsResponse{CapturedHeadCursor: "29", CompletePage: true, Items: []*pb.TimelineItem{user, opened, resolved, final, terminal}}
	sealPage(page)
	return page
}
func TestNativeInteractionMetadataDoesNotHideLaterConversation(t *testing.T) {
	page := nativeInteractionTimeline()
	port := inlinePagesPort{list: func(context.Context, *pb.ListRunTimelineItemsRequest) (*pb.ListRunTimelineItemsResponse, error) {
		return proto.Clone(page).(*pb.ListRunTimelineItemsResponse), nil
	}}
	adapter, err := NewV2(port, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, latest := range []bool{false, true} {
		var result Timeline
		if latest {
			result, err = adapter.LatestTimeline(t.Context(), eventBinding())
		} else {
			result, err = adapter.Timeline(t.Context(), eventBinding(), "19")
		}
		if err != nil || len(result.Items) != 2 || result.Items[1].Text != "later final" || len(result.Terminals) != 0 {
			t.Fatal("metadata stalled history or confirmed unknown terminal", result, err)
		}
	}
	for _, mode := range []string{"missing-id", "wrong-status", "unknown-kind", "bad-title", "missing-user-body", "missing-final-body"} {
		t.Run(mode, func(t *testing.T) {
			bad := proto.Clone(page).(*pb.ListRunTimelineItemsResponse)
			switch mode {
			case "missing-id":
				bad.Items[1].InteractionId = nil
			case "wrong-status":
				bad.Items[1].InteractionStatus = pb.InteractionStatus_INTERACTION_STATUS_RESOLVED.Enum()
			case "unknown-kind":
				bad.Items[1].InteractionKind = pb.InteractionKind(999).Enum()
			case "bad-title":
				bad.Items[1].InteractionSafeTitle = proto.String(strings.Repeat("x", 513))
			case "missing-user-body":
				bad.Items[0].Content = nil
			case "missing-final-body":
				bad.Items[3].Content = nil
			}
			sealPage(bad)
			if ValidateTimelineV2(bad, "run", "19") == nil {
				t.Fatal("malformed timeline accepted")
			}
		})
	}
}
