package main

import (
	"encoding/json"
	"errors"
	"path/filepath"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func groupProducer(home, name string, output proto.Message) error {
	var raw json.RawMessage
	if err := readM2PrivateJSON(filepath.Join(home, name), &raw); err != nil {
		return err
	}
	return protojson.Unmarshal(raw, output)
}

// Join the Gul document to the actual accepted task and complete producer identity.
func groupDocumentIdentity(document *v2.ResultDocument, source *pb.GroupSource, actual *pb.CollectSpecialistTaskResponse) error {
	task := actual.GetTask()
	result := task.GetResult()
	origin := result.GetIdentity().GetSource()
	var identity pb.CompleteResultIdentity
	if document == nil || document.Availability != "available" || document.TaskId != source.GetTaskRef() ||
		task.GetTaskId() != source.GetTaskRef() || task.GetMemberId() != source.GetWorkerRef() ||
		task.GetAcceptedTaskDigest() != source.GetAcceptedTaskDigest() ||
		origin.GetWorkerRef() != source.GetWorkerRef() || origin.GetTaskRef() != source.GetTaskRef() ||
		origin.GetAcceptedTaskDigest() != source.GetAcceptedTaskDigest() ||
		origin.GetRoleSnapshotDigest() != source.GetRoleSnapshotDigest() ||
		origin.GetAgentConfigurationDigest() != source.GetAgentConfigurationDigest() ||
		document.ResultId == "" || document.ResultId != result.GetResultId() ||
		document.ResultDigest != result.GetResultDigest() ||
		protojson.Unmarshal([]byte(document.IdentityJson), &identity) != nil || !proto.Equal(&identity, result.GetIdentity()) {
		return errors.New("Gul result differs from its actual Group task/worker/complete identity")
	}
	return nil
}

// Only a correlated worker failure before the AssignGroup stage proves there
// was no Group mutation to drain. Assign response loss retains custody.
func groupFailedBeforeAssignment(home, approval string) bool {
	var failed groupReceipt
	if readM2PrivateJSON(filepath.Join(home, "group-result.json"), &failed) != nil ||
		failed.Schema != "gul.native-group-result/v1" || failed.Approval != approval || failed.Outcome != "failed" ||
		(failed.Stage != "plan" && failed.Stage != "fresh-session") || failed.Root == "" {
		return false
	}
	var capture map[string]any
	if readM2PrivateJSON(filepath.Join(home, "group-capture.json"), &capture) != nil {
		return false
	}
	var fresh pb.GetOrchestratedSessionResponse
	if groupProducer(home, "group-fresh-session.json", &fresh) != nil || fresh.GetSession().GetNonretiredMemberCount() != 1 ||
		fresh.GetSession().GetSessionId() == "" || fresh.GetSession().GetPrimaryRun().GetRunId() != failed.Root ||
		fresh.GetSession().GetPrimaryRun().GetWorkspace().GetExpectedWorkspaceId() != capture["workspace_id"] {
		return false // Unexpected preexisting members or missing fresh observation retain custody.
	}
	return capture["schema"] == "gul.native-group-capture/v1" && capture["approval_sha256"] == approval && capture["root_run_id"] == failed.Root
}

func groupReleaseCue(home, approval string, scope, group string, members []string) error {
	var assigned pb.AssignGroupResponse
	if err := groupProducer(home, "group-assigned.json", &assigned); err != nil {
		return err
	}
	if assigned.GetGroup().GetGroupId() != group || assigned.GetGroup().GetAssignment().GetScopeRef() != scope ||
		assigned.GetGroup().GetAssignment().GetScopeKind() != "orchestrated_session" || len(assigned.GetGroup().GetCoverage()) != 2 {
		return errors.New("release cue Group/scope differs")
	}
	expected := map[string]bool{}
	for _, source := range assigned.Group.Coverage {
		expected[source.GetWorkerRef()] = true
	}
	if len(members) != len(expected) || len(members) < 1 || len(members) > 2 {
		return errors.New("release cue member set differs")
	}
	for _, member := range members {
		if !expected[member] || member == "" {
			return errors.New("release cue member identity differs")
		}
		delete(expected, member)
	}
	var binding struct {
		Schema   string            `json:"schema"`
		Approval string            `json:"approval_sha256"`
		Scope    string            `json:"scope_ref"`
		Root     string            `json:"root_run_id"`
		Members  map[string]string `json:"members"`
	}
	if err := readM2PrivateJSON(filepath.Join(home, "group-member-bindings.json"), &binding); err != nil {
		return err
	}
	if binding.Schema != "gul.native-group-member-bindings/v1" || binding.Approval != approval || binding.Scope != scope ||
		binding.Root == "" || len(binding.Members) != len(members) {
		return errors.New("release cue actual Run bindings differ")
	}
	runs := map[string]bool{}
	for _, member := range members {
		run := binding.Members[member]
		if run == "" || run == binding.Root || runs[run] {
			return errors.New("release cue Run identity differs")
		}
		runs[run] = true
	}
	return nil
}
