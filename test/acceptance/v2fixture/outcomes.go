package v2fixture

import pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"

func answerOutcome(kind pb.InteractionKind, decision pb.InteractionDecision) pb.InteractionOutcome {
	switch decision {
	case pb.InteractionDecision_INTERACTION_DECISION_DECLINE:
		return pb.InteractionOutcome_INTERACTION_OUTCOME_DECLINED
	case pb.InteractionDecision_INTERACTION_DECISION_CANCEL:
		return pb.InteractionOutcome_INTERACTION_OUTCOME_CANCELLED
	}
	if kind == pb.InteractionKind_INTERACTION_KIND_USER_INPUT || kind == pb.InteractionKind_INTERACTION_KIND_MCP_ELICITATION {
		return pb.InteractionOutcome_INTERACTION_OUTCOME_ANSWERED
	}
	return pb.InteractionOutcome_INTERACTION_OUTCOME_ACCEPTED
}
func terminalStatus(status pb.TimelineItemStatus) pb.TurnStatus {
	if status == pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_INTERRUPTED {
		return pb.TurnStatus_TURN_STATUS_INTERRUPTED
	}
	return pb.TurnStatus_TURN_STATUS_COMPLETED
}
