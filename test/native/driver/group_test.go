package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/gateway"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestGroupPreAssignmentFailureSettlesOnlyCorrelatedUndispatchedWork(t *testing.T) {
	home, err := os.MkdirTemp("/tmp", "gul-group-failure-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	write := func(name string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	approval := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	write("group-capture.json", map[string]any{"schema": "gul.native-group-capture/v1", "approval_sha256": approval,
		"root_run_id": "root", "request_sha256": "request", "server_instance_id": "server", "workspace_id": "workspace", "start_key_sha256": "key"})
	fresh := &pb.GetOrchestratedSessionResponse{Session: &pb.OrchestratedSessionProjection{SessionId: "session", NonretiredMemberCount: 1,
		PrimaryRun: &pb.RunRef{RunId: "root", Workspace: &pb.WorkspaceRef{ExpectedWorkspaceId: "workspace"}}}}
	raw, err := protojson.Marshal(fresh)
	if err != nil {
		t.Fatal(err)
	}
	write("group-fresh-session.json", json.RawMessage(raw))
	for _, stage := range []string{"plan", "fresh-session", "assign", "held-boundary", "synthesis"} {
		write("group-result.json", groupReceipt{Schema: "gul.native-group-result/v1", Approval: approval, Root: "root", Outcome: "failed", Stage: stage})
		if groupFailedBeforeAssignment(home, approval) != (stage == "plan" || stage == "fresh-session") {
			t.Fatal("failure stage incorrectly classified", stage)
		}
	}
	write("group-result.json", groupReceipt{Schema: "gul.native-group-result/v1", Approval: approval, Root: "root", Outcome: "failed", Stage: "plan"})
	if groupFailedBeforeAssignment(home, "foreign") {
		t.Fatal("foreign failure approval admitted")
	}
	t.Run("failed-cue-does-not-wait-for-timeout", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("failed worker cue ignored")
			}
		}()
		var plan map[string]any
		groupWaitJSON(home, "group-release-plan.json", &plan, time.Hour)
	})
	fresh.Session.NonretiredMemberCount = 2
	raw, err = protojson.Marshal(fresh)
	if err != nil {
		t.Fatal(err)
	}
	write("group-fresh-session.json", json.RawMessage(raw))
	if groupFailedBeforeAssignment(home, approval) {
		t.Fatal("unknown preexisting member allowed automatic Root Close")
	}
}

func TestGroupRequestCannotMasqueradeAsAnotherNativeMode(t *testing.T) {
	images := map[string]image{}
	for _, name := range []string{"gul", "driver", "h3", "codex", "companion"} {
		images[name] = image{Path: "/" + name, SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	}
	for name, digest := range map[string]string{
		"h3":        gateway.NativeSpecialistSHA256,
		"codex":     "97bc82fd46f117cf10efb95e6ff0c81dc4784f5797bcdc2cb75093ba09e4def0",
		"companion": "45acdb759c3ac0a6b30a5107329b364b7ac1579f2cdf270997f03bc8d6365ef6",
	} {
		value := images[name]
		value.SHA256 = digest
		images[name] = value
	}
	if err := groupCandidate(groupRequestSchema, []string{"group-results"}, gateway.NativeSpecialistCandidate, gateway.NativeSpecialistCommit, images); err != nil {
		t.Fatal(err)
	}
	for _, schema := range []string{browserRequestSchema, "gul.native-functional-request/v1", ""} {
		if groupCandidate(schema, []string{"group-results"}, gateway.NativeSpecialistCandidate, gateway.NativeSpecialistCommit, images) == nil {
			t.Fatal("other native mode admitted")
		}
	}
	if groupCandidate(groupRequestSchema, []string{"group-results", "existing-session"}, gateway.NativeSpecialistCandidate, gateway.NativeSpecialistCommit, images) == nil {
		t.Fatal("multiple cases admitted")
	}
	delete(images, "companion")
	if groupCandidate(groupRequestSchema, []string{"group-results"}, gateway.NativeSpecialistCandidate, gateway.NativeSpecialistCommit, images) == nil {
		t.Fatal("incomplete native tuple admitted")
	}
}

func TestGroupResultOracleBindsAcceptedEntryAndActualCompleteIdentity(t *testing.T) {
	source := &pb.GroupSource{EntryKey: "a", WorkerRef: proto.String("member"), TaskRef: proto.String("task"),
		AcceptedTaskDigest: proto.String("accepted"), RoleSnapshotDigest: proto.String("role"), AgentConfigurationDigest: proto.String("config")}
	identity := &pb.CompleteResultIdentity{Source: &pb.ResultSource{WorkerRef: "member", TaskRef: "task",
		AcceptedTaskDigest: "accepted", RoleSnapshotDigest: "role", AgentConfigurationDigest: "config"},
		TerminalOutcome: pb.TaskOutcome_TASK_OUTCOME_COMPLETED}
	result := &pb.CompleteResult{ResultId: "result", ResultDigest: "sha256:actual", Identity: identity}
	actual := &pb.CollectSpecialistTaskResponse{Task: &pb.TaskProjection{TaskId: "task", MemberId: "member",
		AcceptedTaskDigest: "accepted", Result: result}}
	body, err := protojson.Marshal(identity)
	if err != nil {
		t.Fatal(err)
	}
	document := &v2.ResultDocument{TaskId: "task", ResultId: "result", ResultDigest: "sha256:actual", IdentityJson: string(body), Availability: "available"}
	if err := groupDocumentIdentity(document, source, actual); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*pb.CollectSpecialistTaskResponse){
		func(a *pb.CollectSpecialistTaskResponse) { a.Task.MemberId = "other" },
		func(a *pb.CollectSpecialistTaskResponse) { a.Task.AcceptedTaskDigest = "other" },
		func(a *pb.CollectSpecialistTaskResponse) { a.Task.Result.Identity.Source.TaskRef = "other" },
		func(a *pb.CollectSpecialistTaskResponse) { a.Task.Result.Identity.Source.RoleSnapshotDigest = "other" },
		func(a *pb.CollectSpecialistTaskResponse) { a.Task.Result.ResultId = "other" },
		func(a *pb.CollectSpecialistTaskResponse) { a.Task.Result.ResultDigest = "sha256:other" },
	} {
		changed := proto.Clone(actual).(*pb.CollectSpecialistTaskResponse)
		mutate(changed)
		if groupDocumentIdentity(document, source, changed) == nil {
			t.Fatal("foreign entry/result identity admitted")
		}
	}
}
