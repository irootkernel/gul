package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/gateway"
	"github.com/rootkernel/gul/internal/host"
	"google.golang.org/protobuf/encoding/protojson"
)

const groupRequestSchema = "gul.native-group-request/v1"

type groupReceipt struct {
	Schema           string   `json:"schema"`
	Approval         string   `json:"approval_sha256"`
	Outcome          string   `json:"outcome"`
	Root             string   `json:"root_run_id"`
	Session          string   `json:"provider_session_id"`
	Group            string   `json:"group_id"`
	Members          []string `json:"members"`
	PartialMerge     string   `json:"partial_merge_id"`
	PartialArtifact  string   `json:"partial_artifact_id"`
	CompleteMerge    string   `json:"complete_merge_id"`
	CompleteArtifact string   `json:"complete_artifact_id"`
	SynthesisTask    string   `json:"synthesis_task_id"`
	Full             bool     `json:"full_f7_pass"`
	Stage            string   `json:"stage"`
	Code             string   `json:"transport_code"`
	Failure          string   `json:"failure_class"`
}

func groupCandidate(schema string, cases []string, candidate, commit string, images map[string]image) error {
	if schema != groupRequestSchema || len(cases) != 1 || cases[0] != "group-results" {
		return errors.New("closed group request required")
	}
	return specialistImageTuple(candidate, commit, images)
}
func groupWaitJSON(home, name string, out any, budget time.Duration) {
	deadline := time.Now().Add(budget)
	for {
		err := readM2PrivateJSON(filepath.Join(home, name), out)
		if err == nil {
			return
		}
		if !os.IsNotExist(err) {
			panic("invalid private group rendezvous: " + name)
		}
		if name != "group-result.json" {
			var failure groupReceipt
			if readM2PrivateJSON(filepath.Join(home, "group-result.json"), &failure) == nil && failure.Outcome == "failed" {
				panic("group fixture failed before rendezvous: " + failure.Stage)
			}
		}
		if time.Now().After(deadline) {
			panic("bounded group rendezvous expired: " + name)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
func (r *runner) groupReceipt(approval string) groupReceipt {
	var proof groupReceipt
	groupWaitJSON(r.input.Home, "group-result.json", &proof, 180*time.Second)
	if proof.Schema != "gul.native-group-result/v1" || proof.Approval != approval || proof.Outcome != "complete" ||
		proof.Root == "" || proof.Session == "" || proof.Group == "" || proof.PartialArtifact == "" ||
		proof.CompleteArtifact == "" || proof.PartialArtifact == proof.CompleteArtifact || proof.SynthesisTask == "" ||
		len(proof.Members) < 1 || len(proof.Members) > 2 || proof.Full {
		panic("native group proof not complete")
	}
	return proof
}
func (r *runner) groupContent(id, kind, source, result, selector string, length uint64, hash string) []byte {
	if length == 0 || length > 64<<10 || len(hash) != 64 {
		panic("bounded group content required")
	}
	client := gulv2connect.NewConversationServiceClient(r.http, r.origin)
	var full bytes.Buffer
	for uint64(full.Len()) < length {
		offset := uint64(full.Len())
		response, err := client.ReadResultChunk(context.Background(), auth(r, &v2.ReadResultChunkRequest{
			SessionId: id, Kind: kind, SourceId: source, ResultId: result, Selector: selector, Offset: offset, Length: 64 << 10,
			ExpectedByteLength: length, ExpectedSha256: hash}, false))
		must(err)
		part := response.Msg
		if part.Offset != offset || part.TotalByteLength != length || part.Sha256 != hash || len(part.Data) == 0 ||
			uint64(full.Len()+len(part.Data)) > length || part.Eof != (uint64(full.Len()+len(part.Data)) == length) {
			panic("group content chunk identity differs")
		}
		full.Write(part.Data)
	}
	sum := sha256.Sum256(full.Bytes())
	if hex.EncodeToString(sum[:]) != hash {
		panic("group complete content digest differs")
	}
	must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "group-complete-content-verified",
		"read_kind": kind, "source": source, "result": result, "selector": selector, "byte_length": length, "sha256": hash}))
	return full.Bytes()
}
func (r *runner) readGroupResults(id string, proof groupReceipt, phase string) {
	client := gulv2connect.NewConversationServiceClient(r.http, r.origin)
	first, err := client.GetResultGroup(context.Background(), auth(r, &v2.GetResultGroupRequest{SessionId: id, GroupId: proof.Group, Limit: 1}, false))
	must(err)
	group := first.Msg
	if group.GroupId != proof.Group || group.Availability != "available" || group.SourceRevision == 0 ||
		group.NextPageCursor == "" || len(group.Results) != 1 {
		panic("actual Gul group first page differs")
	}
	r.record("group-"+phase+"-page1", group)
	second, err := client.GetResultGroup(context.Background(), auth(r, &v2.GetResultGroupRequest{SessionId: id, GroupId: proof.Group, Limit: 1, PageCursor: group.NextPageCursor}, false))
	must(err)
	if second.Msg.GroupId != proof.Group || second.Msg.Availability != "available" || second.Msg.NextPageCursor != "" ||
		second.Msg.SourceRevision != group.SourceRevision || second.Msg.GroupAssignmentDigest != group.GroupAssignmentDigest ||
		second.Msg.AssignmentJson != group.AssignmentJson || len(second.Msg.Results) != 1 ||
		second.Msg.Results[0].ResultId == group.Results[0].ResultId {
		panic("actual Gul group pagination identity differs")
	}
	r.record("group-"+phase+"-page2", second.Msg)
	var assignment pb.GroupAssignmentIdentity
	must(protojson.Unmarshal([]byte(group.AssignmentJson), &assignment))
	if assignment.ScopeKind != "orchestrated_session" || assignment.ScopeRef != proof.Session {
		panic("Gul group scope differs")
	}
	var accepted pb.AssignGroupResponse
	must(groupProducer(r.input.Home, "group-assigned.json", &accepted))
	sources := map[string]*pb.GroupSource{}
	for _, source := range accepted.GetGroup().GetCoverage() {
		sources[source.GetTaskRef()] = source
	}
	seenEntries := map[string]bool{}
	for _, document := range []*v2.ResultDocument{group.Results[0], second.Msg.Results[0]} {
		sourceEntry := sources[document.TaskId]
		if sourceEntry == nil || seenEntries[sourceEntry.EntryKey] {
			panic("Group entry-to-task mapping differs")
		}
		seenEntries[sourceEntry.EntryKey] = true
		var actual pb.CollectSpecialistTaskResponse
		must(groupProducer(r.input.Home, "group-entry-"+sourceEntry.EntryKey+".json", &actual))
		must(groupDocumentIdentity(document, sourceEntry, &actual))
		if document.Availability != "available" || document.ResultId == "" || document.TaskId == "" {
			panic("Gul group result unavailable")
		}
		var identity pb.CompleteResultIdentity
		must(protojson.Unmarshal([]byte(document.IdentityJson), &identity))
		source := identity.GetSource()
		if source.GetScopeKind() != "orchestrated_session" || source.GetScopeRef() != proof.Session || identity.TerminalOutcome != pb.TaskOutcome_TASK_OUTCOME_COMPLETED ||
			source.GetTaskRef() != document.TaskId {
			panic("Gul group result identity differs")
		}
		matched := false
		for _, member := range proof.Members {
			if source.GetWorkerRef() == member {
				matched = true
			}
		}
		if !matched {
			panic("Gul group result worker differs")
		}
		finalSeen := false
		for _, content := range document.Contents {
			if content.Selector != "final" && content.Selector != "structured" {
				continue
			}
			if content.Availability != "available" {
				panic("Gul group original unavailable after release")
			}
			body := r.groupContent(id, "group", proof.Group, document.ResultId, content.Selector, content.ByteLength, content.Sha256)
			var findings struct {
				Schema   string `json:"schema"`
				Findings []struct {
					Key   string `json:"finding_key"`
					Claim string `json:"claim"`
				} `json:"findings"`
			}
			must(json.Unmarshal(body, &findings))
			if findings.Schema != "structured_findings_v1" || len(findings.Findings) != 1 || findings.Findings[0].Key != "gul-group-claim" ||
				findings.Findings[0].Claim != "Fixture claim "+strings.ToUpper(sourceEntry.EntryKey) {
				panic("native group findings bytes differ")
			}
			if content.Selector == "final" {
				finalSeen = true
			}
		}
		if !finalSeen {
			panic("group final content missing")
		}
	}
	for index, artifact := range []string{proof.PartialArtifact, proof.CompleteArtifact} {
		got, e := client.GetMergedResult(context.Background(), auth(r, &v2.GetMergedResultRequest{SessionId: id, ArtifactId: artifact}, false))
		must(e)
		document := got.Msg
		if document.ArtifactId != artifact || document.Availability != "available" || !document.CheckedMergedBody {
			panic("Gul merged artifact not available/checked")
		}
		body := r.groupContent(id, "merged", artifact, "", "body", document.ByteLength, document.Sha256)
		if !bytes.Equal(body, []byte(document.MergedJson)) {
			panic("Gul merged body and complete bytes differ")
		}
		var merge struct {
			Schema    string `json:"schema"`
			Algorithm string `json:"algorithm"`
			Coverage  []struct {
				Entry string `json:"entry_key"`
				State string `json:"state"`
			} `json:"coverage"`
			Groups []struct {
				Key      string `json:"finding_key"`
				Conflict bool   `json:"conflict"`
				Variants []struct {
					Finding struct {
						Claim string `json:"claim"`
					} `json:"finding"`
					Sources []string `json:"source_entry_keys"`
				} `json:"variants"`
			} `json:"groups"`
		}
		must(json.Unmarshal(body, &merge))
		if merge.Algorithm != "merge-exact-findings-v1" || len(merge.Coverage) != 2 || len(merge.Groups) != 1 ||
			merge.Groups[0].Key != "gul-group-claim" {
			panic("merged findings structure differs")
		}
		states := map[string]string{}
		for _, row := range merge.Coverage {
			states[row.Entry] = row.State
		}
		if index == 0 {
			if states["a"] != "completed" || states["b"] != "unknown" || merge.Groups[0].Conflict {
				panic("actual partial merge gap was lost")
			}
		} else if states["a"] != "completed" || states["b"] != "completed" || !merge.Groups[0].Conflict || len(merge.Groups[0].Variants) != 2 {
			panic("actual complete merge conflict was lost")
		}
		variants := map[string]string{}
		for _, variant := range merge.Groups[0].Variants {
			if len(variant.Sources) != 1 || variants[variant.Sources[0]] != "" {
				panic("merged variant source coverage differs")
			}
			variants[variant.Sources[0]] = variant.Finding.Claim
		}
		if variants["a"] != "Fixture claim A" || (index == 0 && len(variants) != 1) ||
			(index == 1 && (len(variants) != 2 || variants["b"] != "Fixture claim B")) {
			panic("actual merged A/B claim provenance differs")
		}
		var upstream pb.MergeGroupResultsResponse
		name := "group-merge-partial.json"
		if index == 1 {
			name = "group-merge-complete.json"
		}
		raw, e := os.ReadFile(filepath.Join(r.input.Home, name))
		must(e)
		must(protojson.Unmarshal(raw, &upstream))
		if upstream.MergedOutput.GetArtifact().GetArtifactId() != artifact ||
			strings.TrimPrefix(upstream.MergedOutput.GetContent().GetSha256(), "sha256:") != document.Sha256 ||
			upstream.MergedOutput.GetContent().GetByteLength() != document.ByteLength {
			panic("Gul merged bytes differ from actual producer artifact reference")
		}
		r.record(fmt.Sprintf("group-%s-merged%d", phase, index), document)
	}
	synthetic, err := client.GetResult(context.Background(), auth(r, &v2.GetResultRequest{SessionId: id, TaskId: proof.SynthesisTask}, false))
	must(err)
	if synthetic.Msg.Availability != "available" || synthetic.Msg.TaskId != proof.SynthesisTask {
		panic("explicit synthesis result unavailable")
	}
	var synthesis pb.CollectSpecialistTaskResponse
	must(groupProducer(r.input.Home, "group-synthesis-complete.json", &synthesis))
	syntheticSource := synthesis.GetTask().GetResult().GetIdentity().GetSource()
	must(groupDocumentIdentity(synthetic.Msg, &pb.GroupSource{TaskRef: &proof.SynthesisTask,
		WorkerRef: &syntheticSource.WorkerRef, AcceptedTaskDigest: &syntheticSource.AcceptedTaskDigest,
		RoleSnapshotDigest: &syntheticSource.RoleSnapshotDigest, AgentConfigurationDigest: &syntheticSource.AgentConfigurationDigest}, &synthesis))
	var synthAccepted pb.AssignSynthesisResponse
	must(groupProducer(r.input.Home, "group-synthesis-accepted.json", &synthAccepted))
	if synthAccepted.GetTask().GetTaskId() != proof.SynthesisTask ||
		synthAccepted.GetTask().GetAcceptedTaskDigest() != synthesis.GetTask().GetAcceptedTaskDigest() ||
		synthAccepted.GetTask().GetMemberId() != synthesis.GetTask().GetMemberId() {
		panic("explicit synthesis accepted identity differs")
	}
	r.record("group-"+phase+"-synthesis", synthetic.Msg)
	found := false
	for _, content := range synthetic.Msg.Contents {
		if content.Selector == "final" {
			body := r.groupContent(id, "individual", proof.SynthesisTask, synthetic.Msg.ResultId, "final", content.ByteLength, content.Sha256)
			if string(body) != "GUL_F7_GROUP_SYNTHESIS_COMPLETE" {
				panic("explicit synthesis native body differs")
			}
			found = true
		}
	}
	if !found {
		panic("explicit synthesis final missing")
	}
}

// A fixture failure cannot fall straight into Root Close while its B response or
// accepted member work remains live. Unknown/untracked work retains custody.
func (r *runner) drainGroupFailure(id, root, approval string, releaseDispatched *bool) (result error) {
	defer func() {
		if recover() != nil {
			result = errors.New("group failure settlement incomplete; preserve fixture custody")
		}
	}()
	home := r.input.Home
	notice := filepath.Join(home, "group-release-b.json")
	if !browserMarker(home, "group-release-b.json") {
		must(writeM2PrivateReceiptAtomic(notice, map[string]any{"schema": "gul.native-group-notice/v1", "approval_sha256": approval, "marker": "abort"}))
	}
	var assigned pb.AssignGroupResponse
	raw, err := os.ReadFile(filepath.Join(home, "group-assigned.json"))
	if err != nil {
		if os.IsNotExist(err) && groupFailedBeforeAssignment(home, approval) {
			return nil
		}
		return errors.New("accepted Group identity unavailable; preserve fixture custody")
	}
	if protojson.Unmarshal(raw, &assigned) != nil || assigned.Group == nil || len(assigned.Group.Coverage) != 2 {
		return errors.New("Group identity invalid")
	}
	if *releaseDispatched {
		var released map[string]json.RawMessage
		groupWaitJSON(home, "group-native-releases.json", &released, 120*time.Second)
		r.final(id)
		return nil
	}
	client := gulv2connect.NewConversationServiceClient(r.http, r.origin)
	deadline := time.Now().Add(120 * time.Second)
	var view *v2.ResultGroupDocument
	for {
		response, e := client.GetResultGroup(context.Background(), auth(r, &v2.GetResultGroupRequest{SessionId: id, GroupId: assigned.Group.GroupId, Limit: 2}, false))
		if e == nil {
			view = response.Msg
			var rows []struct {
				State string `json:"state"`
			}
			if json.Unmarshal([]byte(view.CoverageJson), &rows) == nil && len(rows) == 2 {
				terminal := true
				for _, row := range rows {
					switch strings.TrimPrefix(row.State, "TASK_OUTCOME_") {
					case "completed", "failed", "cancelled", "expired", "COMPLETED", "FAILED", "CANCELLED", "EXPIRED":
					default:
						terminal = false
					}
				}
				if terminal {
					break
				}
			}
		}
		if time.Now().After(deadline) {
			return errors.New("accepted Group Tasks remain unsettled")
		}
		time.Sleep(100 * time.Millisecond)
	}
	// A known explicit synthesis must also drain; response-loss without an actual
	// task identity is unresolved and cannot authorize an interrupting release.
	if raw, e := os.ReadFile(filepath.Join(home, "group-synthesis-accepted.json")); e == nil {
		var accepted pb.AssignSynthesisResponse
		if protojson.Unmarshal(raw, &accepted) != nil || accepted.GetTask().GetTaskId() == "" {
			return errors.New("synthesis identity unavailable")
		}
		for {
			got, e := client.GetResult(context.Background(), auth(r, &v2.GetResultRequest{SessionId: id, TaskId: accepted.Task.TaskId}, false))
			if e == nil && got.Msg.Availability == "available" {
				break
			}
			if time.Now().After(deadline) {
				return errors.New("synthesis remains unsettled")
			}
			time.Sleep(100 * time.Millisecond)
		}
	} else {
		var failed groupReceipt
		if e := readM2PrivateJSON(filepath.Join(home, "group-result.json"), &failed); e != nil || failed.Stage == "synthesis" {
			return errors.New("fixture mutation outcome untracked")
		}
	}
	if !browserMarker(home, "group-release-plan.json") {
		members := map[string]bool{}
		for _, row := range assigned.Group.Coverage {
			if row.GetWorkerRef() == "" {
				return errors.New("member identity unavailable")
			}
			members[row.GetWorkerRef()] = true
		}
		ids := make([]string, 0, len(members))
		for member := range members {
			ids = append(ids, member)
		}
		sort.Strings(ids)
		var assignment pb.GroupAssignmentIdentity
		if protojson.Unmarshal([]byte(view.AssignmentJson), &assignment) != nil || assignment.ScopeRef == "" {
			return errors.New("current membership fence unavailable")
		}
		must(writeM2PrivateReceiptAtomic(filepath.Join(home, "group-release-plan.json"), map[string]any{
			"schema": "gul.native-group-release-plan/v1", "approval_sha256": approval, "scope_kind": "orchestrated_session",
			"scope_ref": assignment.ScopeRef, "group_id": assigned.Group.GroupId, "source_revision": view.SourceRevision, "members": ids}))
	}
	*releaseDispatched = true
	r.send(id, "GUL_F7_GROUP_RELEASE", "gul-group-root-release")
	r.final(id)
	var released map[string]json.RawMessage
	groupWaitJSON(home, "group-native-releases.json", &released, 30*time.Second)
	return nil
}

func runGroupMain(body []byte, approval string) {
	requireNativeDriverBuild()
	var input struct {
		request
		Root      string   `json:"run_root"`
		Cases     []string `json:"cases"`
		Candidate string   `json:"development_candidate"`
		Commit    string   `json:"h3_commit"`
	}
	must(json.Unmarshal(body, &input))
	must(groupCandidate(input.Schema, input.Cases, input.Candidate, input.Commit, input.Images))
	for name, img := range input.Images {
		if digestFile(img.Path) != img.SHA256 {
			panic("group image changed: " + name)
		}
	}
	evidence, err := os.OpenFile(filepath.Join(input.Home, "group-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	defer evidence.Close()
	r := &runner{input: input.request, developmentCandidate: input.Candidate, evidence: evidence, lastTurn: map[string]string{},
		preexistingNative: nativeCandidates(string(nativeProcessTable()), input.Images["codex"].Path, os.Getuid(), nil)}
	id := ""
	closed := false
	released := false
	releaseDispatched := false
	defer func() {
		failure := recover()
		if failure != nil && id != "" && !released && r.http != nil {
			released = r.drainGroupFailure(id, input.Root, approval, &releaseDispatched) == nil
		}
		logical := closed
		if id != "" && !closed && released && r.http != nil {
			if !browserMarker(input.Root, "ui-close-started") {
				_ = r.close(id, "group-failure-cleanup-"+id)
			}
			logical = r.browserClosed(id) == nil
		}
		stopped := false
		if id == "" || logical {
			stopped = r.stop() == nil
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"schema": "gul.native-group-driver-result/v1",
			"functional_complete": failure == nil, "logical_cleanup": logical, "owned_gul_stopped": stopped,
			"native_members_released": released, "failure": fmt.Sprint(failure), "approval_sha256": approval, "full_task_pass": false})
		if failure != nil || !logical || !stopped {
			os.Exit(1)
		}
	}()
	inputs, err := engine.LoadProvisioningInputs(input.ProvisioningFile)
	must(err)
	if len(inputs) != 2 || inputs[0].GetWorkspace().GetAbsolutePath() != input.Workspace {
		panic("group provisioning workspace differs")
	}
	spec := map[string]any{"schema": "gul.native-group-spec/v1", "approval_sha256": approval,
		"request_sha256": os.Getenv("GUL_NATIVE_APPROVED_REQUEST_SHA256"), "h3_sha256": gateway.NativeSpecialistSHA256,
		"workspace": input.Workspace, "workspace_id": inputs[0].Workspace.ExpectedWorkspaceId}
	must(writeM2PrivateReceiptAtomic(filepath.Join(input.Home, "group-spec.json"), spec))
	provisioning, err := os.ReadFile(input.ProvisioningFile)
	must(err)
	target, err := os.OpenFile(filepath.Join(input.Data, "provisioning-input.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	_, err = target.Write(provisioning)
	must(err)
	must(target.Close())
	must(r.start())
	created := r.createMode(r.readyWorkspace(), "group-results", "GUL_F7_GROUP_PRIMARY", v2.SessionMode_SESSION_MODE_READ_ONLY)
	id = created.Session.SessionId
	r.final(id)
	r.observeNativeHome()
	var prepared json.RawMessage
	groupWaitJSON(input.Home, "group-plan-prepared.json", &prepared, 30*time.Second)
	must(writeM2PrivateReceiptAtomic(filepath.Join(input.Home, "group-plan.json"), prepared))
	var releasePlan struct {
		Schema   string   `json:"schema"`
		Approval string   `json:"approval_sha256"`
		Kind     string   `json:"scope_kind"`
		Scope    string   `json:"scope_ref"`
		Group    string   `json:"group_id"`
		Revision uint64   `json:"source_revision"`
		Members  []string `json:"members"`
	}
	groupWaitJSON(input.Home, "group-release-plan.json", &releasePlan, 180*time.Second)
	if releasePlan.Schema != "gul.native-group-release-plan/v1" || releasePlan.Approval != approval ||
		releasePlan.Kind != "orchestrated_session" || releasePlan.Scope == "" || releasePlan.Group == "" ||
		len(releasePlan.Members) < 1 || len(releasePlan.Members) > 2 {
		panic("native group release plan differs")
	}
	must(groupReleaseCue(input.Home, approval, releasePlan.Scope, releasePlan.Group, releasePlan.Members))
	r.observeNativeCodeHome(input.ObserverCodexHome)
	releaseDispatched = true
	r.send(id, "GUL_F7_GROUP_RELEASE", "gul-group-root-release")
	r.final(id)
	proof := r.groupReceipt(approval)
	released = true
	r.readGroupResults(id, proof, "before-restart")
	must(r.stop())
	must(r.start())
	r.readGroupResults(id, proof, "after-restart")
	browser := filepath.Join(input.Root, "browser")
	state, err := browserState(r.origin, r.browserCookie)
	must(err)
	must(writeM2PrivateReceiptAtomic(filepath.Join(browser, "auth-state.json"), state))
	attachment, err := host.Attach(context.Background(), input.Data)
	must(err)
	cert, err := x509.ParseCertificate(attachment.CertificateDER)
	must(err)
	pin := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	must(writeM2PrivateReceiptAtomic(filepath.Join(input.Home, "browser-ready.json"), map[string]any{
		"origin": r.origin, "session_id": id, "group_id": proof.Group, "partial_artifact_id": proof.PartialArtifact,
		"complete_artifact_id": proof.CompleteArtifact, "synthesis_task_id": proof.SynthesisTask,
		"spki_pin": base64.StdEncoding.EncodeToString(pin[:])}))
	deadline := time.Now().Add(600 * time.Second)
	for !browserMarker(input.Root, "browser-stop") {
		if time.Now().After(deadline) {
			panic("bounded group browser inspection expired")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !browserMarker(input.Root, "ui-close-started") {
		panic("group UI Close was not started")
	}
	must(r.browserClosed(id))
	closed = true
	r.readGroupResults(id, proof, "after-close")
}
