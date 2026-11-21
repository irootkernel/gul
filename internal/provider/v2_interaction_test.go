package provider

import (
	"slices"
	"strings"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func interactionProjectionFixture(kind string) (Bound, *pb.RunProjection, *pb.ControllerInteraction, *pb.GetCapabilitiesResponse) {
	b := eventBinding()
	run := &pb.RunProjection{RunId: "run", WorkspaceId: "workspace", Lifecycle: pb.RunLifecycle_RUN_LIFECYCLE_WAITING_INTERACTION, StateRevision: 7, EventCursor: "7", Stamp: &pb.ProjectionStamp{CapturedHeadCursor: "7", RunStateRevision: 7, InteractionStateRevision: 4, WriterStateRevision: 1}, ControlMode: pb.ControlMode_CONTROL_MODE_DIRECT_INTERACTIVE, Controller: &pb.ControllerProjection{ControllerId: "controller", Generation: 1}, Configuration: &pb.RunConfigurationProjection{}, RecordCompatibility: pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN, ActiveTurn: &pb.TurnProjection{TurnId: "turn"}, Thread: &pb.ThreadProjection{ThreadGeneration: 2}}
	raw := &pb.ControllerInteraction{Summary: &pb.InteractionSummary{InteractionId: "interaction", RunId: "run", ControllerKind: pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT, StateRevision: 3, Status: pb.InteractionStatus_INTERACTION_STATUS_PENDING, SafeTitle: "Approval", CreatedAt: timestamppb.Now()}, Stamp: proto.Clone(run.Stamp).(*pb.ProjectionStamp), Decisions: []pb.InteractionDecision{pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE, pb.InteractionDecision_INTERACTION_DECISION_DECLINE, pb.InteractionDecision_INTERACTION_DECISION_CANCEL}}
	switch kind {
	case "command":
		raw.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_COMMAND_EXECUTION_APPROVAL
		raw.ResponseSchemaId = "dolgorae.interaction.command-approval/v1"
		raw.Payload = &pb.ControllerInteraction_CommandApproval{CommandApproval: &pb.CommandApprovalInteraction{Title: "Command", Message: "Review", Command: []string{"git", "status"}, Cwd: &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: "/workspace/src"}}}}
	case "file":
		raw.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_FILE_CHANGE_APPROVAL
		raw.ResponseSchemaId = "dolgorae.interaction.file-change-approval/v1"
		raw.Payload = &pb.ControllerInteraction_FileChangeApproval{FileChangeApproval: &pb.FileChangeApprovalInteraction{Title: "File", Message: "Review", SnapshotSha256: strings.Repeat("a", 64), SnapshotRevision: 3, Representation: &pb.FileChangeApprovalInteraction_InlineChanges{InlineChanges: &pb.InlineFileChanges{Items: []*pb.FileChangeProjection{{Path: &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: "src/main.go"}}, Kind: pb.FileChangeKind_FILE_CHANGE_KIND_UPDATE, UnifiedDiff: "- old\n+ new"}}}}}}
	case "permission":
		raw.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_PERMISSION_REQUEST
		raw.ResponseSchemaId = "dolgorae.interaction.permission/v2"
		raw.Payload = &pb.ControllerInteraction_Permission{Permission: &pb.PermissionInteraction{Title: "Permission", Reason: "Review", RequestedPermissions: []string{"network"}}}
	case "input":
		raw.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_USER_INPUT
		raw.ResponseSchemaId = "dolgorae.interaction.user-input/v1"
		raw.Decisions = nil
		raw.Summary.ContainsProtectedInput = true
		raw.Payload = &pb.ControllerInteraction_UserInput{UserInput: &pb.UserInputInteraction{Questions: []*pb.InteractionQuestion{{Id: "question", Question: "Value", IsSecret: true}}}}
	case "mcp":
		raw.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_MCP_ELICITATION
		raw.ResponseSchemaId = "dolgorae.interaction.mcp-elicitation/v2"
		raw.Payload = &pb.ControllerInteraction_McpElicitation{McpElicitation: &pb.McpElicitationInteraction{Title: "MCP", ServerName: "tool", Questions: []*pb.InteractionQuestion{{Id: "question", Question: "Value"}}}}
	}
	caps := &pb.GetCapabilitiesResponse{Interactions: &pb.InteractionCapabilities{MaximumResponseBytes: 65536, MaximumSafePayloadBytes: 8 << 20, KnownKinds: []pb.InteractionKind{raw.Summary.Kind}, Items: []*pb.InteractionCapability{{Kind: raw.Summary.Kind, Support: pb.InteractionSupport_INTERACTION_SUPPORT_SUPPORTED}}}}
	return b, run, raw, caps
}
func TestNativeProtectedPermissionLabelsAndMCPClassification(t *testing.T) {
	for _, path := range []string{"/workspace", "/workspace/src", "/workspace-other", "/Users/private", "/workspace/../outside"} {
		t.Run(path, func(t *testing.T) {
			b, run, raw, caps := interactionProjectionFixture("permission")
			raw.Summary.ContainsProtectedInput = true
			raw.GetPermission().RequestedPermissions = []string{"filesystem_read:" + path, "network"}
			card, err := DecodeCardDetailV2(b, run, raw, caps)
			valid := path == "/workspace" || path == "/workspace/src"
			if !valid {
				if err == nil {
					t.Fatal("outside permission admitted")
				}
				return
			}
			if err != nil || !card.Supported || !card.ContainsProtectedInput {
				t.Fatal("protected permission refused", err)
			}
			for _, label := range card.Permission.RequestedPermissions {
				if strings.Contains(label, "/workspace") {
					t.Fatal("native path leaked")
				}
			}
			native, ok := card.Permission.ResolveGrants(card.Permission.RequestedPermissions)
			if !ok || len(native) != 2 || native[0] != "filesystem_read:"+path || native[1] != "network" {
				t.Fatal("native grant identity lost")
			}
			card.Permission.ClearNativeGrants()
			if _, ok := card.Permission.ResolveGrants(card.Permission.RequestedPermissions); ok {
				t.Fatal("native keys retained")
			}
		})
	}
	for _, secret := range []bool{false, true} {
		b, run, raw, caps := interactionProjectionFixture("mcp")
		raw.Summary.ContainsProtectedInput = true
		raw.GetMcpElicitation().Questions[0].IsSecret = secret
		card, err := DecodeCardDetailV2(b, run, raw, caps)
		if err != nil || !card.ContainsProtectedInput || !card.Supported {
			t.Fatal("provider-protected MCP refused", err)
		}
	}
	b, run, raw, caps := interactionProjectionFixture("mcp")
	raw.GetMcpElicitation().Questions = nil
	raw.Decisions = []pb.InteractionDecision{pb.InteractionDecision_INTERACTION_DECISION_DECLINE, pb.InteractionDecision_INTERACTION_DECISION_CANCEL}
	raw.Summary.ContainsProtectedInput = true
	if _, err := DecodeCardDetailV2(b, run, raw, caps); err != nil {
		t.Fatal("protected policy-only MCP refused", err)
	}
}

func TestV2InteractionTypedSchemasBoundsAndFences(t *testing.T) {
	for _, kind := range []string{"command", "file", "permission", "input", "mcp"} {
		t.Run(kind, func(t *testing.T) {
			b, run, raw, caps := interactionProjectionFixture(kind)
			out, err := DecodeCardDetailV2(b, run, raw, caps)
			if err != nil || !out.Supported || out.Kind != kind || out.InteractionRevision != 4 || out.RunRevision != 7 || out.TurnID != "turn" || out.ThreadGeneration != 2 {
				t.Fatalf("typed card: %+v %v", out, err)
			}
			for _, delta := range []int{-1, 0, 1} {
				c := proto.Clone(caps).(*pb.GetCapabilitiesResponse)
				c.Interactions.MaximumSafePayloadBytes = uint32(proto.Size(raw) + delta)
				_, err := DecodeCardDetailV2(b, run, raw, c)
				if (err != nil) != (delta < 0) {
					t.Fatal("encoded payload boundary", delta, err)
				}
			}
			for _, change := range []string{"schema", "controller", "stamp", "unknown", "capability", "legacy"} {
				r := proto.Clone(run).(*pb.RunProjection)
				v := proto.Clone(raw).(*pb.ControllerInteraction)
				c := proto.Clone(caps).(*pb.GetCapabilitiesResponse)
				switch change {
				case "schema":
					v.ResponseSchemaId = "wrong"
				case "controller":
					b.Carrier.ControllerID = "wrong"
				case "stamp":
					v.Stamp.InteractionStateRevision++
				case "unknown":
					v.ProtoReflect().SetUnknown([]byte{0xf8, 0x7f, 1})
				case "capability":
					c.Interactions.Items[0].Support = pb.InteractionSupport_INTERACTION_SUPPORT_RECOGNIZED_UNSUPPORTED
				case "legacy":
					r.RecordCompatibility = pb.RecordCompatibility_RECORD_COMPATIBILITY_ACCEPTED_LEGACY_READ_RECOVER_CLOSE
				}
				card, err := DecodeCardDetailV2(b, r, v, c)
				if change == "capability" || change == "legacy" {
					if err != nil || card.Supported {
						t.Fatal("unsupported/legacy acquired capability", err)
					}
				} else if err == nil {
					t.Fatal("invalid authority admitted", change)
				}
				b.Carrier.ControllerID = ""
			}
		})
	}
}
func TestV2InteractionPathsAndPolicyOnlyMCP(t *testing.T) {
	b, r, c, caps := interactionProjectionFixture("command")
	c.GetCommandApproval().Command = []string{"echo", "/private/controller-carrier"}
	if _, err := DecodeCardDetailV2(b, r, c, caps); err == nil {
		t.Fatal("private absolute argument exposed")
	}
	c.GetCommandApproval().Command = []string{"echo", "/workspace/src/main.go"}
	card, err := DecodeCardDetailV2(b, r, c, caps)
	if err != nil || strings.Contains(strings.Join(card.CommandApproval.Command, " "), "/workspace") {
		t.Fatal("workspace root exposed", err)
	}
	c.GetCommandApproval().Cwd = &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: "../outside"}}
	if _, err := DecodeCardDetailV2(b, r, c, caps); err == nil {
		t.Fatal("escaping cwd admitted")
	}
	b, r, c, caps = interactionProjectionFixture("mcp")
	c.GetMcpElicitation().Questions = nil
	if _, err := DecodeCardDetailV2(b, r, c, caps); err == nil {
		t.Fatal("policy-only MCP gained approval")
	}
	c.Decisions = []pb.InteractionDecision{pb.InteractionDecision_INTERACTION_DECISION_DECLINE, pb.InteractionDecision_INTERACTION_DECISION_CANCEL}
	card, err = DecodeCardDetailV2(b, r, c, caps)
	if err != nil || !card.McpElicitation.PolicyOnly || len(card.Decisions) != 2 {
		t.Fatal("policy-only refusal unavailable", err)
	}
}

func TestV2CommandApprovalChecksPathsInsideNativeShellWrapper(t *testing.T) {
	b, run, raw, caps := interactionProjectionFixture("command")
	for _, tc := range []struct {
		name, command, want string
	}{
		{"native wrapper", `/bin/zsh -lc "printf '%s\n' approved >> command-approval.txt"`, `/bin/zsh -lc "printf '%s\n' approved >> command-approval.txt"`},
		{"workspace path", `/bin/zsh -lc "cat /workspace/src/main.go"`, `/bin/zsh -lc "cat [workspace]/src/main.go"`},
		{"workspace redirected operand", `/bin/zsh -lc "cat</workspace/src/main.go"`, `/bin/zsh -lc "cat<[workspace]/src/main.go"`},
		{"relative operand", `/bin/zsh -lc "cat<src/main.go"`, `/bin/zsh -lc "cat<src/main.go"`},
		{"network URL", `/bin/zsh -lc "curl https://example.invalid/report"`, `/bin/zsh -lc "curl https://example.invalid/report"`},
		{"relative search expression", "rg --regexp='^src/main.go$' .", "rg --regexp='^src/main.go$' ."},
		{"private search expression", "rg --regexp='^/private/approval-path-canary$' .", ""},
		{"private attached option", "cc -I/private/approval-path-canary main.c", ""},
		{"workspace prefix with quoted continuation", `/bin/zsh -lc cat /workspace""-private/data`, ""},
		{"workspace prefix with quoted space", `cat '/workspace private/data'`, ""},
		{"private operand", `/bin/zsh -lc "cat /private/controller-carrier"`, ""},
		{"private redirected operand", `/bin/zsh -lc "cat</private/approval-path-canary"`, ""},
		{"private quoted operand", `/bin/zsh -lc "cat<'/private/approval-path-canary'"`, ""},
		{"private escaped operand", `/bin/zsh -lc "cat<\/private/approval-path-canary"`, ""},
		{"private second command", `/bin/zsh -lc "true;/private/approval-path-canary"`, ""},
		{"private home operand", `/bin/zsh -lc "cat<~/approval-path-canary"`, ""},
		{"private named home operand", `/bin/zsh -lc "cat<~user/approval-path-canary"`, ""},
		{"home operand without a slash", "cd ~", ""},
		{"named home operand without a slash", "cd ~operator", ""},
		{"workspace lookalike", `/bin/zsh -lc "cat /workspace-private/data"`, ""},
		{"workspace prefix followed by non-shell whitespace", "cat /workspace\u00a0-lookalike/data", ""},
		{"workspace escape", `/bin/zsh -lc "cat /workspace/../private/approval-path-canary"`, ""},
		{"unrecognized wrapper", `/private/zsh -lc "printf approved"`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw.GetCommandApproval().Command = []string{tc.command}
			card, err := DecodeCardDetailV2(b, run, raw, caps)
			if tc.want == "" {
				if err == nil {
					t.Fatal("private command context admitted")
				}
				return
			}
			if err != nil || !card.Supported || len(card.CommandApproval.Command) != 1 || card.CommandApproval.Command[0] != tc.want {
				t.Fatalf("unexpected command approval: %+v, %v", card.CommandApproval, err)
			}
		})
	}
}

func TestV2CommandApprovalChecksAllPublicTextAndArguments(t *testing.T) {
	for _, field := range []string{"summary title", "title", "message", "reason", "argument", "working directory"} {
		t.Run(field, func(t *testing.T) {
			b, run, raw, caps := interactionProjectionFixture("command")
			command := raw.GetCommandApproval()
			private := "Review input</private/approval-path-canary"
			switch field {
			case "summary title":
				raw.Summary.SafeTitle = private
			case "title":
				command.Title = private
			case "message":
				command.Message = private
			case "reason":
				command.Reason = &private
			case "argument":
				command.Command = []string{"cc", "-I/private/approval-path-canary", "main.c"}
			case "working directory":
				command.Cwd = &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: "~operator"}}
			}
			if _, err := DecodeCardDetailV2(b, run, raw, caps); err == nil {
				t.Fatal("private path reached a command approval field")
			}
		})
	}
}

func TestV2CommandApprovalChecksSpacedWorkspaceOperand(t *testing.T) {
	for _, tc := range []struct {
		name    string
		command []string
		want    string
	}{
		{"split absolute operand", []string{`cat /workspace demo/file`}, ""},
		{"split absolute operand in wrapper", []string{`/bin/zsh -lc "cat /workspace demo/file"`}, ""},
		{"quoted operand", []string{`cat '/workspace demo/file'`}, `cat '[workspace]/file'`},
		{"quoted operand in wrapper", []string{`/bin/zsh -lc "cat '/workspace demo/file'"`}, `/bin/zsh -lc "cat '[workspace]/file'"`},
		{"quoted workspace suffix with whitespace", []string{`cat '/workspace demo/sub dir/file'`}, `cat '[workspace]/sub dir/file'`},
		{"punctuation in a separate workspace operand", []string{"cat", "/workspace demo/report, draft+1.json"}, "cat [workspace]/report, draft+1.json"},
		{"private path embedded in a separate workspace operand", []string{"cat", "/workspace demo/report, /private/approval-path-canary"}, ""},
		{"separate argument", []string{"cat", "/workspace demo/file"}, "cat [workspace]/file"},
		{"traversal in a separate argument after whitespace", []string{"cat", "/workspace demo/sub dir/../../private/approval-path-canary"}, ""},
		{"nested path in a separate argument with whitespace", []string{"cat", "/workspace demo/sub dir/file"}, "cat [workspace]/sub dir/file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, run, raw, caps := interactionProjectionFixture("command")
			b.Workspace.CanonicalRoot = "/workspace demo"
			raw.GetCommandApproval().Cwd.GetValue().(*pb.PathProjection_Utf8Path).Utf8Path = "/workspace demo"
			raw.GetCommandApproval().Command = tc.command
			card, err := DecodeCardDetailV2(b, run, raw, caps)
			if tc.want == "" {
				if err == nil {
					t.Fatalf("external operand mislabeled as a workspace path: %q", card.CommandApproval.Command)
				}
				return
			}
			if err != nil || !card.Supported || strings.Join(card.CommandApproval.Command, " ") != tc.want {
				t.Fatalf("unexpected quoted workspace approval: %+v, %v", card.CommandApproval, err)
			}
		})
	}
}

func TestV2CommandApprovalChecksTypedPunctuationInWorkspaceRoot(t *testing.T) {
	const root = "/workspace,demo"
	for _, tc := range []struct{ name, arg, want string }{
		{"workspace root", root, "[workspace]"},
		{"workspace file", root + "/sub dir/report,1.json", "[workspace]/sub dir/report,1.json"},
		{"adjacent workspace", root + "-other/file", ""},
		{"traversal", root + "/sub dir/../../outside.txt", ""},
		{"private display fragment", root + "/report, /outside.txt", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, run, raw, caps := interactionProjectionFixture("command")
			b.Workspace.CanonicalRoot = root
			raw.GetCommandApproval().Cwd.GetValue().(*pb.PathProjection_Utf8Path).Utf8Path = root
			raw.GetCommandApproval().Command = []string{"cat", tc.arg}
			card, err := DecodeCardDetailV2(b, run, raw, caps)
			if tc.want == "" {
				if err == nil {
					t.Fatal("non-workspace operand reached the approval card")
				}
				return
			}
			if err != nil || !card.Supported || !slices.Equal(card.CommandApproval.Command, []string{"cat", tc.want}) {
				t.Fatalf("unexpected typed workspace approval: %+v, %v", card.CommandApproval, err)
			}
		})
	}
}
