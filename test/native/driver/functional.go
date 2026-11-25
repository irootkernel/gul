package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	stdimage "image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/gateway"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const functionalRequestSchema = "gul.native-functional-request/v1"
const releaseLifecycleCase = "release-lifecycle"

func selectFunctionalCase(schema string, cases []string) (string, error) {
	if schema != functionalRequestSchema || len(cases) != 1 {
		return "", errors.New("closed functional request with one case required")
	}
	switch cases[0] {
	case diagnosticsCase, releaseLifecycleCase, releaseHistoryCase, observationCase, historyFaultCase, "core", "accepted-loss-draft", "accepted-deadline-draft", "worker-recovery", "gul-build-replacement", "specialist-bootstrap", "specialist-results", "specialist-disabled", "specialist-queue", collaborationCase:
		return cases[0], nil
	default:
		return "", errors.New("unsupported functional case")
	}
}

func functionalDevelopmentCandidate(selected, candidate, commit string, images map[string]image) (string, error) {
	patchedCandidate := candidate == gateway.FinalCodex169Candidate || candidate == gateway.StartupQuiescenceCandidate || candidate == gateway.H3ReleaseCandidate
	observation := selected == releaseHistoryCase || selected == observationCase || selected == historyFaultCase
	if observation && candidate != gateway.StartupQuiescenceCandidate && candidate != gateway.H3ReleaseCandidate {
		return "", errors.New("functional history and observation require the exact startup-quiescence or H3 release tuple")
	}
	if selected == releaseLifecycleCase && candidate != gateway.Codex169Candidate && !patchedCandidate {
		return "", errors.New("release lifecycle requires the explicit Codex169 tuple")
	}
	expectedCommit := gateway.FixedH3Commit
	pins := map[string]string{
		"h3":        gateway.FixedH3SHA256,
		"codex":     "d8990e3ee7acfbc26f91265b12a1a83f0fee40d0e0f8f1f40a37d4ec21f499cf",
		"companion": "416721e33af8822041dc650793512b3e58d43e0be4f3a5c6187eb4dfaad3148a",
	}
	if candidate == gateway.Codex169Candidate || patchedCandidate {
		if selected != releaseLifecycleCase && !observation && (candidate != gateway.Codex169Candidate || selected != "core") {
			return "", errors.New("Codex169 tuple requires an explicit supported functional case")
		}
		expectedCommit = gateway.Codex169Commit
		pins = map[string]string{
			"h3":        gateway.Codex169SHA256,
			"codex":     "739cda86e15d30a6e2b40cf8dcbbfb988aaf48b305b27065573bb8e9fd41d002",
			"companion": "10feae2abe764bcf2273e241ace67aecc360eb8c28a82a2988bf1d8498a9bacf",
		}
		switch candidate {
		case gateway.FinalCodex169Candidate:
			pins["h3"] = gateway.FinalCodex169SHA256
		case gateway.StartupQuiescenceCandidate:
			pins["h3"] = gateway.StartupQuiescenceSHA256
		case gateway.H3ReleaseCandidate:
			expectedCommit = gateway.H3ReleaseCommit
			pins["h3"] = gateway.H3ReleaseSHA256
			pins["codex"] = "f30a99714dc984876864239ef60563949b1e21421a7c9180422f51fd39186bc6"
			pins["companion"] = "0694f0e5c606a0015786cb94fb527b9526b4d892574cf5ba0e6bc7618cbc0d9d"
		}
	} else if candidate != "" {
		specialist := selected == "specialist-results" || selected == "specialist-disabled" || selected == "specialist-queue" || selected == collaborationCase
		if (!specialist && selected != "core" && selected != "specialist-bootstrap") ||
			(specialist && candidate != gateway.NativeSpecialistCandidate) ||
			(!specialist && candidate != gateway.CurrentQualificationCandidate) {
			return "", errors.New("development candidate requires an explicit supported functional selection")
		}
		expectedCommit = gateway.CurrentQualificationCommit
		providerDigest := gateway.CurrentQualificationSHA256
		if specialist {
			expectedCommit = gateway.NativeSpecialistCommit
			providerDigest = gateway.NativeSpecialistSHA256
		}
		pins = map[string]string{
			"h3":        providerDigest,
			"codex":     "97bc82fd46f117cf10efb95e6ff0c81dc4784f5797bcdc2cb75093ba09e4def0",
			"companion": "45acdb759c3ac0a6b30a5107329b364b7ac1579f2cdf270997f03bc8d6365ef6",
		}
	}
	if (selected == "specialist-bootstrap" || selected == "specialist-results" || selected == "specialist-disabled" || selected == "specialist-queue" || selected == collaborationCase) && candidate == "" {
		return "", errors.New("specialist bootstrap requires the explicit current candidate")
	}
	if commit != expectedCommit {
		return "", errors.New("functional runtime source differs")
	}
	for name, digest := range pins {
		if images[name].SHA256 != digest {
			return "", errors.New("functional runtime tuple differs")
		}
	}
	return candidate, nil
}

func runFunctionalMain(body []byte, approval string) {
	requireNativeDriverBuild()
	var input struct {
		request
		Cases                []string `json:"cases"`
		DevelopmentCandidate string   `json:"development_candidate"`
		H3Commit             string   `json:"h3_commit"`
	}
	must(json.Unmarshal(body, &input))
	selected, err := selectFunctionalCase(input.Schema, input.Cases)
	must(err)
	names, err := functionalImageNames(selected, input.PreviousGulSourceCommit, input.Images)
	must(err)
	candidate, err := functionalDevelopmentCandidate(selected, input.DevelopmentCandidate, input.H3Commit, input.Images)
	must(err)
	for _, name := range names {
		if digestFile(input.Images[name].Path) != input.Images[name].SHA256 {
			panic("functional image changed: " + name)
		}
	}
	if selected == releaseLifecycleCase || selected == releaseHistoryCase {
		must(checkReleaseLifecycleImage(input.Images["gul"].Path))
	}
	if selected == observationCase || selected == historyFaultCase {
		must(checkObservationImage(input.Images["gul"].Path))
	}
	evidence, err := os.OpenFile(filepath.Join(input.Home, "functional-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	defer evidence.Close()
	r := &runner{input: input.request, developmentCandidate: candidate, evidence: evidence, lastTurn: map[string]string{},
		preexistingNative: nativeCandidates(string(nativeProcessTable()), input.Images["codex"].Path, os.Getuid(), nil)}
	m := &m2Runner{runner: r, approval: approval}
	defer func() {
		failure := recover()
		logical := true
		for _, id := range r.sessions {
			if prior := r.closes[id]; prior != nil && prior.ObservedClosed {
				continue
			}
			if r.command == nil || r.http == nil {
				logical = false
				continue
			}
			if err := r.settleFunctionalSession(selected, id); err != nil {
				logical = false
				_ = json.NewEncoder(evidence).Encode(map[string]any{"kind": "functional-close-failure",
					"session_id": id, "transport_code": connect.CodeOf(err).String()})
			}
		}
		if selected != collaborationCase || logical {
			if err := r.stop(); err != nil {
				logical = false
			}
		} // An unresolved C1 Close preserves the same owned host for recovery.
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"schema": "gul.native-functional-driver-result/v1", "selected_case": selected,
			"functional_complete": failure == nil && len(m.evidenceNeeded) == 0,
			"logical_cleanup":     logical, "evidence_needed": m.evidenceNeeded,
			"failure": fmt.Sprint(failure), "approval_sha256": approval,
			"full_m2_pass": false, "full_task_pass": false, "headed_browser_pass": false,
		})
		if failure != nil || !logical || len(m.evidenceNeeded) != 0 {
			os.Exit(1)
		}
	}()
	provisioning, err := os.ReadFile(input.ProvisioningFile)
	must(err)
	target, err := os.OpenFile(filepath.Join(input.Data, "provisioning-input.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	_, err = target.Write(provisioning)
	must(err)
	must(target.Close())
	if selected == diagnosticsCase {
		r.runFunctionalDiagnostics()
		return
	}
	if selected == "core" {
		r.run()
		return
	}
	if selected == releaseLifecycleCase {
		must(json.NewEncoder(evidence).Encode(map[string]any{"kind": "qualification-scope", "case": selected, "injected_replay": false, "expected_write_effects": 2}))
		r.runLifecycle(false)
		return
	}
	if selected == "gul-build-replacement" {
		m.runFunctionalBuildReplacement()
		return
	}
	must(r.start())
	workspaceID := r.readyWorkspace()
	switch selected {
	case releaseHistoryCase:
		m.runReleaseHistory(workspaceID)
		return
	case observationCase:
		m.runWatchHandoff(workspaceID)
		return
	case historyFaultCase:
		m.runHistoryFault(workspaceID)
		return
	}
	if selected == collaborationCase {
		r.runFunctionalCollaboration(workspaceID, approval)
		return
	}
	if selected == "specialist-queue" {
		r.runFunctionalQueue(workspaceID)
		return
	}
	if selected == "specialist-results" || selected == "specialist-disabled" {
		r.runFunctionalSpecialists(workspaceID, selected)
		return
	}
	if selected == "specialist-bootstrap" {
		created := r.createMode(workspaceID, "specialist-bootstrap", "GUL_F7_BOOTSTRAP", v2.SessionMode_SESSION_MODE_READ_ONLY)
		if created.Session.Mode != v2.SessionMode_SESSION_MODE_READ_ONLY {
			panic("bootstrap Session mode changed")
		}
		r.final(created.Session.SessionId)
		body, err := os.ReadFile(filepath.Join(input.Home, "specialist-bootstrap.json"))
		must(err)
		must(validateFunctionalBootstrapReceipt(body))
		return
	}
	if selected == "worker-recovery" {
		m.runCase3WorkerLossOrphanedAdmission(workspaceID)
		return
	}
	m.runFunctionalDraftLoss(workspaceID, selected)
}

func validateFunctionalBootstrapReceipt(body []byte) error {
	var receipt struct {
		Schema  string `json:"schema"`
		Outcome string `json:"outcome"`
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		return err
	}
	if receipt.Schema != "gul.native-specialist-bootstrap/v1" {
		return errors.New("bootstrap receipt identity differs")
	}
	switch receipt.Outcome {
	case "not_advertised", "typed_refusal", "native_only", "delegated":
		return nil
	default:
		return errors.New("bootstrap native protocol did not complete")
	}
}

func functionalJPEG(shade uint8) []byte {
	img := stdimage.NewRGBA(stdimage.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: shade, B: 255 - shade, A: 255})
		}
	}
	var body bytes.Buffer
	must(jpeg.Encode(&body, img, &jpeg.Options{Quality: 90}))
	return body.Bytes()
}

// Read only this run's Gul attachment directory, never provider private state.
func functionalAttachmentExists(data, digest string) bool {
	paths, err := filepath.Glob(filepath.Join(data, "v2-writes", "attachments", "*"))
	must(err)
	for _, path := range paths {
		if digestFile(path) == digest {
			return true
		}
	}
	return false
}

func verifyFunctionalDraft(draft *v2.GetDraftResponse, revision uint64, shared *v2.DraftAttachment) error {
	if draft == nil || draft.Revision != revision || draft.Content != "functional newer draft B" ||
		len(draft.Attachments) != 1 || !proto.Equal(draft.Attachments[0], shared) {
		return errors.New("newer draft revision, content or shared attachment changed")
	}
	return nil
}

type functionalDeadlineBoundary struct {
	m2SubmitBoundary
	Cause string `json:"cause"`
}

func validateFunctionalDeadline(deadline functionalDeadlineBoundary, pending, accepted m2SubmitBoundary) error {
	if pending.Schema != "gul.native-m2-pending/v1" || accepted.Schema != "gul.native-m2-accepted-boundary/v1" ||
		deadline.Schema != "gul.native-m2-accepted-deadline/v1" || deadline.Cause != "DEADLINE_EXCEEDED" ||
		deadline.Approval != pending.Approval || deadline.Run != pending.Run || deadline.Key != pending.Key ||
		deadline.Request != pending.Request || !deadline.Forwarded || deadline.Turn == "" ||
		deadline.Turn != accepted.Turn || deadline.Correlation != accepted.Correlation ||
		accepted.Approval != pending.Approval || accepted.Run != pending.Run || accepted.Key != pending.Key ||
		accepted.Request != pending.Request || !accepted.Forwarded {
		return errors.New("deadline proof differs from the actual original accepted boundary")
	}
	return nil
}

func (m *m2Runner) functionalDraft(id string) *v2.GetDraftResponse {
	got, err := m.sessionClient().GetDraft(context.Background(), auth(m.runner, &v2.GetDraftRequest{SessionId: id}, false))
	must(err)
	return got.Msg
}

func (m *m2Runner) runFunctionalDraftLoss(workspaceID, selected string) {
	created := m.create(workspaceID, "functional-draft-loss", "M2_WARMUP")
	id := created.Session.SessionId
	m.finalM2(id)
	files := gulv2connect.NewFileServiceClient(m.http, m.origin)
	draft := m.functionalDraft(id)
	var shared *v2.DraftAttachment
	var aOnlyDigest string
	for index, shade := range []uint8{48, 208} {
		image := functionalJPEG(shade)
		staged, err := files.StageAttachment(context.Background(), auth(m.runner, &v2.StageAttachmentRequest{
			SessionId: id, ExpectedRevision: draft.Revision, Jpeg: image, Detail: "low",
		}, true))
		must(err)
		if staged.Msg.Conflict || len(staged.Msg.Attachments) != index+1 {
			panic("functional attachment staging did not advance the original draft")
		}
		draft = m.functionalDraft(id)
		if index == 0 {
			shared = proto.Clone(draft.Attachments[0]).(*v2.DraftAttachment)
		} else {
			aOnlyDigest = draft.Attachments[1].Sha256
		}
	}
	prompt := "M2_FUNCTIONAL_ACCEPTED_DEADLINE"
	if selected == "accepted-loss-draft" {
		prompt = "M2_MID_SUBMIT_KILL_GATEWAY functional draft"
	}
	sum := sha256.Sum256([]byte(prompt))
	must(writeM2PrivateReceiptAtomic(filepath.Join(m.input.Home, "m2-mid-submit-fault.json"), map[string]string{
		"schema": "gul.native-m2-mid-submit-fault/v1", "approval_sha256": m.approval,
		"h3_sha256": m.input.Images["h3"].SHA256, "workspace": m.input.Workspace,
		"message_sha256": hex.EncodeToString(sum[:]),
	}))
	saved := m.save(id, prompt)
	m.waitSendEligible(id)
	request := auth(m.runner, &v2.SubmitRequest{SessionId: id, ConsumedDraftRevision: saved.Revision,
		ClientAttemptId: "functional-original-submit"}, true)
	type submitResult struct {
		response *connect.Response[v2.SubmitResponse]
		err      error
	}
	done := make(chan submitResult, 1)
	submitContext, cancelSubmit := context.WithCancel(context.Background())
	go func() {
		defer close(done)
		response, err := m.mutationSessionClient().Submit(submitContext, request)
		done <- submitResult{response, err}
	}()
	defer func() {
		cancelSubmit()
		<-done // Join the only outstanding request before whole-session cleanup.
	}()
	var pending m2SubmitBoundary
	must(waitM2PrivateJSON(context.Background(), filepath.Join(m.input.Home, "m2-mid-submit-pending.json"), &pending, 30*time.Second))
	requestDigest, digestErr := hex.DecodeString(pending.Request)
	if digestErr != nil || len(requestDigest) != sha256.Size || pending.Schema != "gul.native-m2-pending/v1" || pending.Approval != m.approval ||
		pending.Run == "" || pending.Key == "" || pending.Forwarded || len(pending.Request) != 64 {
		panic("functional pending boundary lacks original immutable request identity")
	}
	newer, err := m.mutationSessionClient().SaveDraft(context.Background(), auth(m.runner, &v2.SaveDraftRequest{
		SessionId: id, ExpectedRevision: saved.Revision, Content: "functional newer draft B",
		ReplaceAttachments: true, AttachmentIds: []string{shared.AttachmentId},
	}, true))
	must(err)
	if newer.Msg.Conflict || newer.Msg.Revision <= saved.Revision {
		panic("functional newer draft B did not win its CAS")
	}
	revisionB := newer.Msg.Revision
	must(verifyFunctionalDraft(m.functionalDraft(id), revisionB, shared))
	stale, err := m.mutationSessionClient().SaveDraft(context.Background(), auth(m.runner, &v2.SaveDraftRequest{
		SessionId: id, ExpectedRevision: saved.Revision, Content: "stale must not replace B",
		ReplaceAttachments: true,
	}, true))
	must(err)
	if !stale.Msg.Conflict {
		panic("functional stale CAS was accepted")
	}
	must(verifyFunctionalDraft(m.functionalDraft(id), revisionB, shared))
	first := <-done
	must(first.err)
	m.record("functional-initial-unknown", first.response.Msg)
	original := first.response.Msg.GetAttempt()
	if original == nil || original.Status != v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN ||
		original.ConsumedDraftRevision != saved.Revision || original.ClientAttemptId != "functional-original-submit" ||
		pending.Key != "submit-"+original.AttemptId || len(original.Attachments) != 2 {
		panic("functional lost response changed original attempt, consumed revision or attachments")
	}
	if !functionalAttachmentExists(m.input.Data, shared.Sha256) || !functionalAttachmentExists(m.input.Data, aOnlyDigest) {
		panic("unresolved attempt released referenced attachment content")
	}
	expectedAcceptedTurn := ""
	if selected == "accepted-loss-draft" {
		var loss m2GatewayLossReceipt
		must(waitM2PrivateJSON(context.Background(), filepath.Join(m.input.Home, "m2-mid-submit-gateway-loss-receipt.json"), &loss, 20*time.Second))
		if !loss.matches(pending, m.input.Home, m.input.Images["h3"].SHA256) {
			panic("functional gateway loss lacks exact owned process proof")
		}
		must(m.stop())
		must(m.start())
	} else {
		var accepted m2SubmitBoundary
		must(readM2PrivateJSON(filepath.Join(m.input.Home, "m2-accepted-boundary.json"), &accepted))
		if accepted.Schema != "gul.native-m2-accepted-boundary/v1" || accepted.Approval != pending.Approval ||
			accepted.Run != pending.Run || accepted.Key != pending.Key || accepted.Request != pending.Request ||
			!accepted.Forwarded || accepted.Turn == "" {
			panic("functional deadline lacks actual native acceptance")
		}
		var deadline functionalDeadlineBoundary
		must(readM2PrivateJSON(filepath.Join(m.input.Home, "m2-accepted-deadline.json"), &deadline))
		must(validateFunctionalDeadline(deadline, pending, accepted))
		expectedAcceptedTurn = accepted.Turn
		must(json.NewEncoder(m.evidence).Encode(map[string]any{
			"kind": "functional-local-deadline-after-acceptance", "run_id": pending.Run,
			"attempt_id": original.AttemptId, "accepted_turn_id": accepted.Turn, "cause": deadline.Cause,
		}))
	}
	must(verifyFunctionalDraft(m.functionalDraft(id), revisionB, shared))
	deadline := time.Now().Add(90 * time.Second)
	var current *v2.SubmitAttemptSummary
	for {
		checked, err := m.mutationSessionClient().ResolveUnknownSubmit(context.Background(), auth(m.runner, &v2.ResolveUnknownSubmitRequest{
			SessionId: id, AttemptId: original.AttemptId, Action: v2.SubmitRecoveryAction_SUBMIT_RECOVERY_ACTION_CHECK_STATUS,
		}, true))
		if err != nil && (connect.CodeOf(err) == connect.CodeUnavailable || connect.CodeOf(err) == connect.CodeDeadlineExceeded) && time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		must(err)
		m.record("functional-original-key-check", checked.Msg)
		current = checked.Msg.GetAttempt()
		if current == nil || current.AttemptId != original.AttemptId || current.ClientAttemptId != original.ClientAttemptId {
			panic("functional lookup changed original attempt")
		}
		if current.Status == v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
			break
		}
		if current.ReplayAllowed || time.Now().After(deadline) {
			panic("functional accepted-loss case cannot pass with Absent or replay")
		}
		time.Sleep(200 * time.Millisecond)
	}
	body, err := os.ReadFile(filepath.Join(m.input.Home, "m2-mid-submit-lookups.jsonl"))
	must(err)
	matched := false
	for _, line := range bytes.Split(body, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		lookup := new(pb.LookupOperationResponse)
		must(protojson.Unmarshal(line, lookup))
		if validateM2AcceptedLookup(lookup, pending, current.AcceptedTurnId) == nil {
			matched = true
			m.record("functional-provider-accepted-lookup", lookup)
		}
	}
	if !matched || (expectedAcceptedTurn != "" && current.AcceptedTurnId != expectedAcceptedTurn) {
		panic("functional recovery lacks actual original Run/key/Turn receipt")
	}
	must(verifyFunctionalDraft(m.functionalDraft(id), revisionB, shared))
	if !functionalAttachmentExists(m.input.Data, shared.Sha256) || functionalAttachmentExists(m.input.Data, aOnlyDigest) {
		panic("accepted attempt cleanup did not preserve exactly the shared attachment")
	}
	m.lastTurn[id] = current.AcceptedTurnId
	m.finalM2(id)
	m.record("functional-newer-draft-preserved", m.functionalDraft(id))
	must(m.close(id, "functional-draft-close"))
}
