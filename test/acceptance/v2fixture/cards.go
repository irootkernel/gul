package v2fixture

import (
	"strings"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
)

func typedCard(kind string, secret bool, root string) (*pb.ControllerInteraction, error) {
	card := &pb.ControllerInteraction{Summary: &pb.InteractionSummary{}, Decisions: []pb.InteractionDecision{
		pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE, pb.InteractionDecision_INTERACTION_DECISION_DECLINE, pb.InteractionDecision_INTERACTION_DECISION_CANCEL}}
	switch kind {
	case "command", "command-private-path":
		card.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_COMMAND_EXECUTION_APPROVAL
		card.Summary.SafeTitle = "명령 실행 확인"
		card.ResponseSchemaId = "dolgorae.interaction.command-approval/v1"
		card.Payload = &pb.ControllerInteraction_CommandApproval{CommandApproval: &pb.CommandApprovalInteraction{Title: "명령 실행 확인", Message: "변경 상태를 확인합니다", Command: []string{"git", "status", "reports folder"}, Cwd: &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: root}}}}
		if kind == "command-private-path" {
			card.Summary.SafeTitle = "Review input before cat</private/gul-approval-card-canary"
		}
	case "file":
		card.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_FILE_CHANGE_APPROVAL
		card.Summary.SafeTitle = "파일 변경 확인"
		card.ResponseSchemaId = "dolgorae.interaction.file-change-approval/v1"
		card.Payload = &pb.ControllerInteraction_FileChangeApproval{FileChangeApproval: &pb.FileChangeApprovalInteraction{Title: "파일 변경 확인", Message: "변경 내용을 확인해 주세요", SnapshotSha256: strings.Repeat("a", 64), SnapshotRevision: 1, Representation: &pb.FileChangeApprovalInteraction_InlineChanges{InlineChanges: &pb.InlineFileChanges{Items: []*pb.FileChangeProjection{{Path: &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: "src/main.go"}}, Kind: pb.FileChangeKind_FILE_CHANGE_KIND_UPDATE, UnifiedDiff: "- old\n+ new"}}}}}}
	case "permission":
		card.Summary.ContainsProtectedInput = true
		card.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_PERMISSION_REQUEST
		card.Summary.SafeTitle = "권한 확인"
		card.ResponseSchemaId = "dolgorae.interaction.permission/v2"
		card.Payload = &pb.ControllerInteraction_Permission{Permission: &pb.PermissionInteraction{Title: "권한 확인", Reason: "요청한 도구에 필요한 권한입니다", RequestedPermissions: []string{"filesystem_read:" + root}}}
	case "mcp":
		card.Summary.ContainsProtectedInput = true
		card.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_MCP_ELICITATION
		card.Summary.SafeTitle = "외부 도구 입력"
		card.ResponseSchemaId = "dolgorae.interaction.mcp-elicitation/v2"
		card.Payload = &pb.ControllerInteraction_McpElicitation{McpElicitation: &pb.McpElicitationInteraction{Title: "외부 도구 입력", ServerName: "fixture-tool", Questions: []*pb.InteractionQuestion{{Id: "q", Question: "값을 입력해 주세요"}}}}
	case "connector", "unsupported":
		card.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_CONNECTOR_APPROVAL
		if kind == "unsupported" {
			card.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_UNSUPPORTED_REQUEST
		}
		card.ResponseSchemaId = "dolgorae.interaction.unsupported/v1"
		card.Decisions = nil
		card.Payload = &pb.ControllerInteraction_Unsupported{Unsupported: &pb.UnsupportedInteraction{}}
	case "input":
		card.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_USER_INPUT
		card.Summary.SafeTitle = "실행에 필요한 답변"
		card.Summary.ContainsProtectedInput = secret
		card.ResponseSchemaId = "dolgorae.interaction.user-input/v1"
		card.Decisions = nil
		card.Payload = &pb.ControllerInteraction_UserInput{UserInput: &pb.UserInputInteraction{IsBlocking: true, Questions: []*pb.InteractionQuestion{{Id: "q", Question: "값을 입력해 주세요", IsSecret: secret}}}}
	default:
		return nil, invalid()
	}
	return card, nil
}
