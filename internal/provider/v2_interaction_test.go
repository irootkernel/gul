package provider

import (
	"context"
	"errors"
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
	for _, path := range []string{"/workspace", "/workspace/src", "/workspace-other", "/Users/private", "/workspace/../outside", "/workspace/.DOLGORAE/private"} {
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

func TestV2FileApprovalRejectsReservedPathProjections(t *testing.T) {
	for _, kind := range []string{"source", "move"} {
		t.Run(kind, func(t *testing.T) {
			b, run, raw, caps := interactionProjectionFixture("file")
			change := raw.GetFileChangeApproval().GetInlineChanges().Items[0]
			if card, err := DecodeCardDetailV2(b, run, raw, caps); err != nil || card.FileChangeApproval == nil {
				t.Fatal("ordinary workspace file refused", err)
			}
			p := &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: ".dolgorae/private"}}
			if kind == "source" {
				change.Path = p
			} else {
				change.MovePath = p
			}
			if card, err := DecodeCardDetailV2(b, run, raw, caps); err != ErrInvalid || card.FileChangeApproval != nil {
				t.Fatal("reserved workspace file admitted", err)
			}
		})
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
		{"provider reserved operand", `/bin/zsh -lc "cat .dolgorae/canary"`, ""},
		{"provider reserved nested operand", `/bin/zsh -lc "cat /workspace/src/.Dolgorae/canary"`, ""},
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

func TestV2CommandApprovalProtectsReservedPathsInAllPublicFields(t *testing.T) {
	canary := ".dolgorae/canary"
	for name, set := range map[string]func(*pb.ControllerInteraction){
		"summary": func(raw *pb.ControllerInteraction) { raw.Summary.SafeTitle = canary },
		"title":   func(raw *pb.ControllerInteraction) { raw.GetCommandApproval().Title = canary },
		"message": func(raw *pb.ControllerInteraction) { raw.GetCommandApproval().Message = canary },
		"reason":  func(raw *pb.ControllerInteraction) { raw.GetCommandApproval().Reason = &canary },
		"argv":    func(raw *pb.ControllerInteraction) { raw.GetCommandApproval().Command = []string{"cat", canary} },
		"cwd": func(raw *pb.ControllerInteraction) {
			raw.GetCommandApproval().Cwd = &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: canary}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, run, raw, caps := interactionProjectionFixture("command")
			set(raw)
			if _, err := DecodeCardDetailV2(b, run, raw, caps); err == nil {
				t.Fatal("reserved provider path reached the public approval card")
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

func TestV2ApprovalCardPathSanitizationAndPrivacyHardening(t *testing.T) {
	t.Run("cardText boundary and dolgorae screening across all card kinds", func(t *testing.T) {
		for _, kind := range []string{"command", "file", "permission", "input", "mcp"} {
			b, run, raw, caps := interactionProjectionFixture(kind)
			b.Workspace.CanonicalRoot = "/Users/me/app"
			if cmd := raw.GetCommandApproval(); cmd != nil {
				cmd.Cwd.GetValue().(*pb.PathProjection_Utf8Path).Utf8Path = "/Users/me/app"
			}
			// Sibling directory sharing workspace prefix must NEVER be rewritten to [workspace]-secret.
			raw.Summary.SafeTitle = "Inspect /Users/me/app-secret/key"
			if _, err := DecodeCardDetailV2(b, run, raw, caps); err == nil {
				t.Fatalf("%s: sibling prefix leaked past cardText", kind)
			}
			// Parent escape inside workspace root must be rejected.
			raw.Summary.SafeTitle = "Inspect /Users/me/app/../secret"
			if _, err := DecodeCardDetailV2(b, run, raw, caps); err == nil {
				t.Fatalf("%s: workspace escape leaked past cardText", kind)
			}
			// .dolgorae (and quote-obfuscated .dol''gorae) must be rejected in every card kind.
			for _, bad := range []string{"Read .dolgorae/state", "Read .DOLGORAE/state", "Read .dol''gorae/state"} {
				raw.Summary.SafeTitle = bad
				if _, err := DecodeCardDetailV2(b, run, raw, caps); err == nil {
					t.Fatalf("%s: %q leaked past cardText", kind, bad)
				}
			}
			// Delimiter parity in cardText & replaceWorkspaceRoot: :, |, `, and file:// leaks must be rejected.
			for _, bad := range []string{
				"file:///Users/alice/secret",
				"PATH=/Users/me/app:/Users/alice/.ssh/id_rsa",
				"PATH=/Users/me/app/bin:/Users/alice/.ssh/id_rsa",
				"Read:/Users/alice/secret.txt",
				"cat|/etc/passwd",
				"Inspect `/Users/alice/secret`",
				"See https://example.com:/etc/passwd",
			} {
				raw.Summary.SafeTitle = bad
				if _, err := DecodeCardDetailV2(b, run, raw, caps); err == nil {
					t.Fatalf("%s: %q leaked past cardText", kind, bad)
				}
			}
			// Exact workspace root with boundary is rewritten cleanly, and https:// URLs stay intact.
			raw.Summary.SafeTitle = "Inspect /Users/me/app/src/main.go"
			card, err := DecodeCardDetailV2(b, run, raw, caps)
			if err != nil || card.Title != "Inspect [workspace]/src/main.go" {
				t.Fatalf("%s: valid workspace title failed: %+v, %v", kind, card.Title, err)
			}
			if kind != "command" {
				raw.Summary.SafeTitle = "See https://example.com/docs and `/Users/me/app/src/main.go`"
				card, err = DecodeCardDetailV2(b, run, raw, caps)
				if err != nil || card.Title != "See https://example.com/docs and `[workspace]/src/main.go`" {
					t.Fatalf("%s: valid URL/backtick title failed: %+v, %v", kind, card.Title, err)
				}
			}
		}
	})

	t.Run("fileChangeDiffText allows real code diffs and blocks host paths and dolgorae", func(t *testing.T) {
		goodDiff := strings.Join([]string{
			"diff --git a/src/app.tsx b/src/app.tsx",
			"--- /dev/null",
			"+++ b/src/app.tsx",
			"@@ -0,0 +1,9 @@",
			"+// line comment",
			"+/* block comment */",
			`+const api = "/api/v2/sessions";`,
			`+const url = "https://example.com/docs";`,
			`+const re = /^foo\/bar$/i;`,
			`+const devnull = "/dev/null";`,
			`+const root = "/workspace/src/main.go";`,
			`+const lib = "/workspace/lib/util.go";`,
			"+export const View = () => <div>ok</div>;",
			`diff --git "a/query file.sql" "b/query file.sql"`,
			`--- "a/query file.sql"`,
			`+++ "b/query file.sql"`,
			"@@ -1,3 +1,2 @@",
			" SELECT 1;",
			"--- ",
			"--- ../foo",
			"+-- updated comment",
		}, "\n")
		b, run, raw, caps := interactionProjectionFixture("file")
		raw.GetFileChangeApproval().GetInlineChanges().Items[0].UnifiedDiff = goodDiff
		card, err := DecodeCardDetailV2(b, run, raw, caps)
		if err != nil || card.FileChangeApproval == nil {
			t.Fatalf("valid unified diff rejected: %v", err)
		}
		gotDiff := card.FileChangeApproval.InlineChanges[0].UnifiedDiff
		if strings.Contains(gotDiff, "/workspace/") || !strings.Contains(gotDiff, "[workspace]/src/main.go") || !strings.Contains(gotDiff, "[workspace]/lib/util.go") {
			t.Fatalf("workspace root not sanitized in diff: %q", gotDiff)
		}

		for _, tc := range []struct{ name, diff string }{
			{"users path", "+const p = \"/Users/alice/.ssh/id_ed25519\";"},
			{"private path", "+const p = \"/private/controller-carrier\";"},
			{"etc path", "+const p = \"/etc/passwd\";"},
			{"var path", "+const p = \"/var/folders/tmp/x\";"},
			{"tmp path", "+const p = \"/tmp/leak\";"},
			{"home tilde", "+const p = \"~/.ssh/id_rsa\";"},
			{"named home tilde", "+const p = \"~alice/secret\";"},
			{"sibling workspace", "+const p = \"/workspace-secret/key\";"},
			{"workspace escape", "+const p = \"/workspace/../secret\";"},
			{"dev non-null", "+const p = \"/dev/disk0\";"},
			{"header dolgorae", "--- a/.dolgorae/state\n+++ b/src/main.go\n@@ -1 +1 @@\n+ok"},
			{"body dolgorae", "+read .dolgorae/canary"},
			{"body obfuscated dolgorae", "+read .dol''gorae/canary"},
			{"header abs path", "--- /etc/hosts\n+++ b/hosts\n@@ -1 +1 @@\n+ok"},
			{"quoted header users path", "--- \"/Users/alice/secret file.txt\"\n+++ b/ok.txt\n@@ -1 +1 @@\n+ok"},
			{"quoted header etc path", "--- a/ok.txt\n+++ \"/etc/passwd\"\n@@ -1 +1 @@\n+ok"},
			{"quoted header traversal", "--- \"../../etc/passwd\"\n+++ b/ok.txt\n@@ -1 +1 @@\n+ok"},
			{"quoted header octal escape", "--- \"\\057etc/passwd\"\n+++ b/ok.txt\n@@ -1 +1 @@\n+ok"},
			{"quoted header octal dolgorae", "--- \"a/\\056dolgorae/state\"\n+++ b/ok.txt\n@@ -1 +1 @@\n+ok"},
			{"quoted diff --git", "diff --git \"/Users/alice/a\" \"/etc/passwd\"\n@@ -1 +1 @@\n+ok"},
			{"quoted rename from", "rename from \"/etc/passwd\"\nrename to b/ok.txt"},
			{"literal workspace escape header", "--- [workspace]/../../etc/passwd\n+++ b/ok.txt\n@@ -1 +1 @@\n+ok"},
			{"literal workspace dolgorae header", "--- [workspace]/.dolgorae/state\n+++ b/ok.txt\n@@ -1 +1 @@\n+ok"},
			{"second file header after hunk ends", "--- a/first.sql\n+++ b/first.sql\n@@ -1,1 +1,1 @@\n--- old\n+-- new\n--- \"../../etc/passwd\"\n+++ b/second.sql\n@@ -1 +1 @@\n+ok"},
			{"host path inside deleted sql comment", "--- a/first.sql\n+++ b/first.sql\n@@ -1,1 +1,1 @@\n--- /etc/passwd\n+-- ok"},
			{"backtick users path", "+const p = `/Users/alice/.ssh/id_ed25519`;"},
			{"backtick tilde path", "+const p = `~/.ssh/id_rsa`;"},
			{"colon PATH users path", "+PATH=./bin:/Users/alice/secret"},
			{"colon target private path", "+target:/private/controller-carrier"},
			{"pipe etc path", "+cmd|/etc/passwd"},
			{"file uri body path", "+const u = \"file:///Users/alice/secret\";"},
			{"file uri after colon", "+url:file:///Users/alice/secret"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				b, run, raw, caps := interactionProjectionFixture("file")
				raw.GetFileChangeApproval().GetInlineChanges().Items[0].UnifiedDiff = tc.diff
				if _, err := DecodeCardDetailV2(b, run, raw, caps); err == nil {
					t.Fatalf("unsafe diff %s was admitted", tc.name)
				}
			})
		}

		// MovePath == "." must be rejected just like Path == ".".
		b, run, raw, caps = interactionProjectionFixture("file")
		raw.GetFileChangeApproval().GetInlineChanges().Items[0].MovePath = &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: "."}}
		if _, err := DecodeCardDetailV2(b, run, raw, caps); err == nil {
			t.Fatal("MovePath '.' admitted")
		}
	})

	t.Run("commandDisplayText multi-arg shell wrappers, quote-obfuscation, /dev/null and relative flags", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			command []string
			want    []string
		}{
			{"multi-arg zsh -lc valid", []string{"/bin/zsh", "-lc", "cat /workspace/src/main.go 2>/dev/null"}, []string{"/bin/zsh", "-lc", "cat [workspace]/src/main.go 2>/dev/null"}},
			{"multi-arg sh -c valid", []string{"sh", "-c", "cc -I./include --config=a/b main.c >/dev/null"}, []string{"sh", "-c", "cc -I./include --config=a/b main.c >/dev/null"}},
			{"single-arg sh -c valid", []string{`sh -c "cat /workspace/src/main.go >/dev/null"`}, []string{`sh -c "cat [workspace]/src/main.go >/dev/null"`}},
			{"direct relative flag", []string{"cc", "-I./include", "--config=a/b", "main.c"}, []string{"cc", "-I./include", "--config=a/b", "main.c"}},
			{"multi-arg quote-split dolgorae", []string{"zsh", "-lc", "cat .dol''gorae/canary"}, nil},
			{"multi-arg double-quote-split dolgorae", []string{"/bin/sh", "-c", `cat .dol""gorae/canary`}, nil},
			{"single-arg sh -c quote-split dolgorae", []string{`sh -c "cat .dol\"\"gorae/canary"`}, nil},
			{"multi-arg shell private path", []string{"/bin/bash", "-lc", "cat /private/secret"}, nil},
			{"relative flag parent escape", []string{"cc", "-I./../private", "main.c"}, nil},
			{"multi-letter flag absolute attach", []string{"cc", "-isystem/private/include", "main.c"}, nil},
			{"relative flag tilde", []string{"cc", "-I~/include", "main.c"}, nil},
			{"dev/null traversal", []string{"cat", "/dev/null/../../etc/passwd"}, nil},
			{"dev/null quoted continuation", []string{`cat /dev/null""-other`}, nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				b, run, raw, caps := interactionProjectionFixture("command")
				raw.GetCommandApproval().Command = tc.command
				card, err := DecodeCardDetailV2(b, run, raw, caps)
				if tc.want == nil {
					if err == nil {
						t.Fatalf("unsafe command %v admitted as %v", tc.command, card.CommandApproval.Command)
					}
					return
				}
				if err != nil || !slices.Equal(card.CommandApproval.Command, tc.want) {
					t.Fatalf("command %v got %+v err=%v, want %v", tc.command, card.CommandApproval, err, tc.want)
				}
			})
		}
	})

	t.Run("case-insensitive private checks in safeCommand and Decode", func(t *testing.T) {
		for _, bad := range [][]string{{"cat", ".DOLGORAE/x"}, {"cat", "sub/.Dolgorae"}, {"cat", ".GIT/config"}, {"ls", ".Git"}} {
			if _, err := safeCommand(bad); err == nil {
				t.Fatalf("safeCommand admitted %v", bad)
			}
		}
		if _, err := safeCommand([]string{"git", "status"}); err != nil {
			t.Fatalf("safeCommand rejected git status: %v", err)
		}
	})
}

type snapshotRacePort struct {
	PublicV2Port
	caps        *pb.GetCapabilitiesResponse
	run         *pb.RunProjection
	pending     *pb.ListPendingInteractionsResponse
	interaction *pb.ControllerInteraction
	verify      *pb.VerifyControllerResponse
	agg         *pb.GetOrchestratedSessionResponse
	writer      *pb.GetWorkspaceWriterStatusResponse
}

func (p *snapshotRacePort) GetCapabilities(context.Context, *pb.GetCapabilitiesRequest) (*pb.GetCapabilitiesResponse, error) {
	return p.caps, nil
}
func (p *snapshotRacePort) GetRun(context.Context, *pb.GetRunRequest) (*pb.GetRunResponse, error) {
	return &pb.GetRunResponse{Run: p.run}, nil
}
func (p *snapshotRacePort) ListPendingInteractions(context.Context, *pb.ListPendingInteractionsRequest) (*pb.ListPendingInteractionsResponse, error) {
	return p.pending, nil
}
func (p *snapshotRacePort) GetControllerInteraction(context.Context, *pb.GetControllerInteractionRequest) (*pb.GetControllerInteractionResponse, error) {
	return &pb.GetControllerInteractionResponse{Interaction: p.interaction}, nil
}
func (p *snapshotRacePort) VerifyController(context.Context, *pb.VerifyControllerRequest) (*pb.VerifyControllerResponse, error) {
	return p.verify, nil
}
func (p *snapshotRacePort) GetOrchestratedSession(context.Context, *pb.GetOrchestratedSessionRequest) (*pb.GetOrchestratedSessionResponse, error) {
	return p.agg, nil
}
func (p *snapshotRacePort) GetWorkspaceWriterStatus(context.Context, *pb.GetWorkspaceWriterStatusRequest) (*pb.GetWorkspaceWriterStatusResponse, error) {
	return p.writer, nil
}

func TestV2AdapterSnapshotRaceReturnsConflictNotInvalid(t *testing.T) {
	b, run, raw, caps := interactionProjectionFixture("command")
	caps.Context = &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: "srv-1"}
	caps.DescriptorSha256 = H1Descriptor
	caps.SupportedMethods = RequiredT2MethodsV2()
	run.PendingInteractionCount = 1
	run.Controller.InstanceId = "instance-1"
	b.Carrier.ControllerID = "controller"
	b.Carrier.Generation = 1
	b.Binding.ProviderSessionID = "provider-session"
	b.PrincipalRef = ""

	t.Run("CardDetail stamp divergence returns ErrSnapshotRace", func(t *testing.T) {
		staleStamp := proto.Clone(run.Stamp).(*pb.ProjectionStamp)
		staleStamp.RunStateRevision++
		adapter := &V2Adapter{Port: &snapshotRacePort{
			caps:        caps,
			run:         run,
			pending:     &pb.ListPendingInteractionsResponse{Stamp: staleStamp, Items: []*pb.InteractionSummary{raw.Summary}},
			interaction: raw,
		}}
		_, err := adapter.CardDetail(t.Context(), b, raw.Summary.InteractionId)
		if !errors.Is(err, ErrSnapshotRace) || errors.Is(err, ErrInvalid) {
			t.Fatalf("CardDetail stamp race returned %v, want ErrSnapshotRace (not ErrInvalid)", err)
		}
	})

	t.Run("OperatorView pending count divergence returns ErrSnapshotRace", func(t *testing.T) {
		subject := b.Binding.SubjectID
		adapter := &V2Adapter{Port: &snapshotRacePort{
			caps:    caps,
			run:     run,
			pending: &pb.ListPendingInteractionsResponse{Stamp: run.Stamp, Items: nil},
			verify: &pb.VerifyControllerResponse{
				RunId:      b.Binding.RunID,
				VerifiedAt: timestamppb.Now(),
				Controller: &pb.ControllerProjection{
					ControllerId: b.Carrier.ControllerID,
					Generation:   b.Carrier.Generation,
					InstanceId:   "instance-1",
					Kind:         pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT,
					SubjectId:    &subject,
				},
			},
			agg: &pb.GetOrchestratedSessionResponse{
				Session: &pb.OrchestratedSessionProjection{
					SessionId:              b.Binding.ProviderSessionID,
					PrimaryRun:             &pb.RunRef{RunId: b.Binding.RunID, Workspace: &pb.WorkspaceRef{ExpectedWorkspaceId: b.Workspace.ProviderID}},
					AggregateRevision:      1,
					SourceRevision:         1,
					CapturedAt:             timestamppb.Now(),
					Lifecycle:              pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ACTIVE,
					CloseIntent:            pb.SessionCloseIntent_SESSION_CLOSE_INTENT_NONE,
					CloseProgress:          pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_NONE,
					RequiredAction:         pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE,
					RecoveryClassification: pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE,
					Availability:           pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE,
				},
			},
			writer: &pb.GetWorkspaceWriterStatusResponse{
				Writer: &pb.WriterState{
					WorkspaceId:    b.Workspace.ProviderID,
					AuthorityState: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE,
					StateRevision:  1,
					Stamp:          &pb.ProjectionStamp{WriterStateRevision: 1},
				},
			},
		}}
		_, err := adapter.OperatorView(t.Context(), b)
		if !errors.Is(err, ErrSnapshotRace) || errors.Is(err, ErrInvalid) {
			t.Fatalf("OperatorView count race returned %v, want ErrSnapshotRace (not ErrInvalid)", err)
		}
		var rf *ReadFailure
		if !errors.As(err, &rf) || rf.Disposition().Code != "RUN_STATE_CONFLICT" || rf.Disposition().Action != "REFRESH_SNAPSHOT" {
			t.Fatalf("OperatorView race disposition mismatch: %+v", rf)
		}
	})
}
