package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/gateway"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestFunctionalSelectionNeverFallsBackToAnotherCampaign(t *testing.T) {
	for _, selected := range []string{diagnosticsCase, releaseHistoryCase, observationCase, historyFaultCase, "core", "accepted-loss-draft", "accepted-deadline-draft", "worker-recovery"} {
		got, err := selectFunctionalCase(functionalRequestSchema, []string{selected})
		if err != nil || got != selected {
			t.Fatal("valid isolated case was not selected", selected, got, err)
		}
	}
	for _, cases := range [][]string{nil, {}, {"core", "worker-recovery"}, {"-m2"}, {"pool"}, {"unknown"}} {
		if _, err := selectFunctionalCase(functionalRequestSchema, cases); err == nil {
			t.Fatal("ambiguous or unsupported case admitted", cases)
		}
	}
	for _, schema := range []string{"", "gul.native-gate-b-request/v4", "gul.native-m2-request/v1"} {
		if _, err := selectFunctionalCase(schema, []string{"core"}); err == nil {
			t.Fatal("another campaign schema admitted", schema)
		}
	}
}

func TestFunctionalObservationRequiresStartupQuiescenceTuple(t *testing.T) {
	images := map[string]image{
		"h3":        {SHA256: gateway.StartupQuiescenceSHA256},
		"codex":     {SHA256: "739cda86e15d30a6e2b40cf8dcbbfb988aaf48b305b27065573bb8e9fd41d002"},
		"companion": {SHA256: "10feae2abe764bcf2273e241ace67aecc360eb8c28a82a2988bf1d8498a9bacf"},
	}
	h3Images := map[string]image{
		"h3":        {SHA256: gateway.H3ReleaseSHA256},
		"codex":     {SHA256: "f30a99714dc984876864239ef60563949b1e21421a7c9180422f51fd39186bc6"},
		"companion": {SHA256: "0694f0e5c606a0015786cb94fb527b9526b4d892574cf5ba0e6bc7618cbc0d9d"},
	}
	for _, selected := range []string{releaseHistoryCase, observationCase, historyFaultCase} {
		if _, err := functionalDevelopmentCandidate(selected, gateway.StartupQuiescenceCandidate, gateway.Codex169Commit, images); err != nil {
			t.Fatal(selected, err)
		}
		if _, err := functionalDevelopmentCandidate(selected, gateway.H3ReleaseCandidate, gateway.H3ReleaseCommit, h3Images); err != nil {
			t.Fatal(selected, err)
		}
		if _, err := functionalDevelopmentCandidate(selected, gateway.H3ReleaseCandidate, gateway.H3ReleaseCommit, images); err == nil {
			t.Fatal("H3 release candidate admitted older Codex 0.169.0 tuple", selected)
		}
		for _, other := range []string{"", gateway.Codex169Candidate, gateway.FinalCodex169Candidate} {
			if _, err := functionalDevelopmentCandidate(selected, other, gateway.Codex169Commit, images); err == nil {
				t.Fatal("alternate provider admitted", selected, other)
			}
		}
	}
}

func TestFunctionalDevelopmentCandidateBindsCaseAndCompleteRuntimeTuple(t *testing.T) {
	images := map[string]image{
		"h3":        {SHA256: gateway.CurrentQualificationSHA256},
		"codex":     {SHA256: "97bc82fd46f117cf10efb95e6ff0c81dc4784f5797bcdc2cb75093ba09e4def0"},
		"companion": {SHA256: "45acdb759c3ac0a6b30a5107329b364b7ac1579f2cdf270997f03bc8d6365ef6"},
	}
	candidate, err := functionalDevelopmentCandidate("core", gateway.CurrentQualificationCandidate, gateway.CurrentQualificationCommit, images)
	if err != nil || candidate != gateway.CurrentQualificationCandidate {
		t.Fatal("qualified core tuple refused", candidate, err)
	}
	if _, err := functionalDevelopmentCandidate("specialist-bootstrap", candidate, gateway.CurrentQualificationCommit, images); err != nil {
		t.Fatal("explicit bootstrap tuple refused", err)
	}
	if _, err := functionalDevelopmentCandidate("specialist-bootstrap", "", gateway.FixedH3Commit, nil); err == nil {
		t.Fatal("bootstrap admitted without explicit current selection")
	}
	for _, selected := range []string{diagnosticsCase, "accepted-loss-draft", "accepted-deadline-draft", "worker-recovery", "gul-build-replacement"} {
		if _, err := functionalDevelopmentCandidate(selected, candidate, gateway.CurrentQualificationCommit, images); err == nil {
			t.Fatal("new tuple escaped core", selected)
		}
	}
	for _, selection := range []string{"", "unknown", gateway.FixedH3Candidate} {
		if _, err := functionalDevelopmentCandidate("core", selection, gateway.CurrentQualificationCommit, images); err == nil {
			t.Fatal("implicit or unknown new tuple admitted", selection)
		}
	}
	if _, err := functionalDevelopmentCandidate("core", candidate, gateway.FixedH3Commit, images); err == nil {
		t.Fatal("old source claimed new runtime")
	}
	for _, name := range []string{"h3", "codex", "companion"} {
		original := images[name]
		images[name] = image{SHA256: "wrong"}
		if _, err := functionalDevelopmentCandidate("core", candidate, gateway.CurrentQualificationCommit, images); err == nil {
			t.Fatal("mixed runtime admitted", name)
		}
		images[name] = original
	}
}

func TestFunctionalSpecialistTupleRejectsOtherCasesAndMixedImages(t *testing.T) {
	images := map[string]image{
		"h3":        {SHA256: gateway.NativeSpecialistSHA256},
		"codex":     {SHA256: "97bc82fd46f117cf10efb95e6ff0c81dc4784f5797bcdc2cb75093ba09e4def0"},
		"companion": {SHA256: "45acdb759c3ac0a6b30a5107329b364b7ac1579f2cdf270997f03bc8d6365ef6"},
	}
	for _, selected := range []string{"specialist-results", "specialist-disabled", "specialist-queue", collaborationCase} {
		if _, err := functionalDevelopmentCandidate(selected, gateway.NativeSpecialistCandidate, gateway.NativeSpecialistCommit, images); err != nil {
			t.Fatal(err)
		}
		if _, err := functionalDevelopmentCandidate(selected, "", gateway.FixedH3Commit, images); err == nil {
			t.Fatal("implicit specialist input")
		}
		for name, original := range images {
			images[name] = image{SHA256: "wrong"}
			if _, err := functionalDevelopmentCandidate(selected, gateway.NativeSpecialistCandidate, gateway.NativeSpecialistCommit, images); err == nil {
				t.Fatal("mixed image", name)
			}
			images[name] = original
		}
	}
	for _, selected := range []string{"core", "specialist-bootstrap", "accepted-loss-draft", "worker-recovery", "gul-build-replacement"} {
		if _, err := functionalDevelopmentCandidate(selected, gateway.NativeSpecialistCandidate, gateway.NativeSpecialistCommit, images); err == nil {
			t.Fatal("third input escaped case", selected)
		}
	}
}

func TestFunctionalSpecialistDocumentUsesPublicSelectorAndNativeIdentity(t *testing.T) {
	body := []byte("GUL_F7_SPECIALIST_INLINE")
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	receipt := &functionalSpecialistReceipt{
		Member: &functionalSpecialistMember{Member: "member", RoleDigest: "role", ConfigDigest: "config"},
		Task:   &functionalSpecialistTask{Task: "task", Accepted: "accepted", Result: "result-digest"},
	}
	receipt.Scope.Kind = "orchestrated_session"
	receipt.Scope.Ref = "root"
	identity := &pb.CompleteResultIdentity{
		Source: &pb.ResultSource{ScopeKind: receipt.Scope.Kind, ScopeRef: receipt.Scope.Ref,
			WorkerRef: "member", TaskRef: "task", RoleSnapshotDigest: "role",
			AgentConfigurationDigest: "config", AcceptedTaskDigest: "accepted"},
		TerminalOutcome: pb.TaskOutcome_TASK_OUTCOME_COMPLETED,
		FinalResponse:   &pb.BytesRef{ByteLength: uint64(len(body)), Sha256: "sha256:" + hash},
	}
	raw, err := protojson.Marshal(identity)
	if err != nil {
		t.Fatal(err)
	}
	document := &v2.ResultDocument{ResultId: "result", TaskId: "task", ResultDigest: "result-digest",
		IdentityJson: string(raw), Availability: "available", Contents: []*v2.ResultContent{
			{Selector: "final", Availability: "available", ByteLength: uint64(len(body)), Sha256: hash}}}
	if err := verifySpecialistDocument(document, receipt, body); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*v2.ResultDocument){
		func(d *v2.ResultDocument) { d.Contents[0].Selector = "final_response" },
		func(d *v2.ResultDocument) {
			d.Contents = append(d.Contents, proto.Clone(d.Contents[0]).(*v2.ResultContent))
		},
		func(d *v2.ResultDocument) { d.Contents[0].Sha256 = "wrong" },
		func(d *v2.ResultDocument) { d.TaskId = "foreign" },
		func(d *v2.ResultDocument) { d.ResultDigest = "foreign" },
		func(d *v2.ResultDocument) { d.IdentityJson = "{}" },
	} {
		bad := proto.Clone(document).(*v2.ResultDocument)
		change(bad)
		if verifySpecialistDocument(bad, receipt, body) == nil {
			t.Fatal("conflicting result document admitted")
		}
	}
}

func TestFunctionalSpecialistRejectsFailureReceiptDespiteFinalMarker(t *testing.T) {
	for _, body := range []string{"GUL_GATE_B_FINAL", "{}", `{"schema":"gul.native-specialist-results/v1","case":"disabled","outcome":"protocol_failure"}`} {
		if _, err := decodeSpecialistReceipt([]byte(body), "disabled"); err == nil {
			t.Fatal("failed native protocol admitted")
		}
	}
}

func TestFunctionalBootstrapRejectsFinalMarkerWithoutCompletedReceipt(t *testing.T) {
	for _, outcome := range []string{"not_advertised", "typed_refusal", "native_only", "delegated"} {
		body, _ := json.Marshal(map[string]any{"schema": "gul.native-specialist-bootstrap/v1", "outcome": outcome})
		if err := validateFunctionalBootstrapReceipt(body); err != nil {
			t.Fatal(outcome, err)
		}
	}
	for _, body := range [][]byte{nil, []byte("GUL_GATE_B_FINAL"), []byte(`{}`), []byte(`{"schema":"gul.native-specialist-bootstrap/v1","outcome":"protocol_failure"}`), []byte(`{"schema":"foreign","outcome":"typed_refusal"}`)} {
		if validateFunctionalBootstrapReceipt(body) == nil {
			t.Fatal("incomplete probe receipt admitted", string(body))
		}
	}
}

func TestFunctionalNewerDraftProofRejectsLostRevisionOrSharedAttachment(t *testing.T) {
	shared := &v2.DraftAttachment{AttachmentId: "shared", MediaType: "image/jpeg", ByteLength: 12, Sha256: "original"}
	good := &v2.GetDraftResponse{Revision: 8, Content: "functional newer draft B", Attachments: []*v2.DraftAttachment{shared}}
	if err := verifyFunctionalDraft(good, 8, shared); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*v2.GetDraftResponse){
		func(d *v2.GetDraftResponse) { d.Revision-- },
		func(d *v2.GetDraftResponse) { d.Content = "old draft A" },
		func(d *v2.GetDraftResponse) { d.Attachments = nil },
		func(d *v2.GetDraftResponse) {
			d.Attachments = append(d.Attachments, &v2.DraftAttachment{AttachmentId: "A-only"})
		},
		func(d *v2.GetDraftResponse) { d.Attachments[0].Sha256 = "replaced bytes" },
		func(d *v2.GetDraftResponse) { d.Attachments[0].AttachmentId = "different owner" },
	} {
		draft := proto.Clone(good).(*v2.GetDraftResponse)
		change(draft)
		if err := verifyFunctionalDraft(draft, 8, shared); err == nil {
			t.Fatal("invalid draft preservation proof admitted", draft)
		}
	}
	if err := verifyFunctionalDraft(nil, 8, shared); err == nil {
		t.Fatal("absent draft admitted")
	}
}

func TestFunctionalDeadlineProofBindsActualOriginalAcceptance(t *testing.T) {
	pending := m2SubmitBoundary{Schema: "gul.native-m2-pending/v1", Approval: "approval", Run: "run", Key: "key", Request: "request"}
	accepted := pending
	accepted.Schema = "gul.native-m2-accepted-boundary/v1"
	accepted.Forwarded, accepted.Turn, accepted.Correlation = true, "accepted-turn", "first-response"
	good := functionalDeadlineBoundary{m2SubmitBoundary: accepted, Cause: "DEADLINE_EXCEEDED"}
	good.Schema = "gul.native-m2-accepted-deadline/v1"
	if err := validateFunctionalDeadline(good, pending, accepted); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*functionalDeadlineBoundary){
		func(d *functionalDeadlineBoundary) { d.Schema = accepted.Schema },
		func(d *functionalDeadlineBoundary) { d.Cause = "CANCELED" },
		func(d *functionalDeadlineBoundary) { d.Approval = "other-approval" },
		func(d *functionalDeadlineBoundary) { d.Run = "other-run" },
		func(d *functionalDeadlineBoundary) { d.Key = "fresh-key" },
		func(d *functionalDeadlineBoundary) { d.Request = "changed-input" },
		func(d *functionalDeadlineBoundary) { d.Forwarded = false },
		func(d *functionalDeadlineBoundary) { d.Turn = "other-turn" },
		func(d *functionalDeadlineBoundary) { d.Correlation = "later-response" },
	} {
		bad := good
		change(&bad)
		if err := validateFunctionalDeadline(bad, pending, accepted); err == nil {
			t.Fatal("mismatched deadline evidence accepted", bad)
		}
	}
	accepted.Turn = "different-lookup-turn"
	if err := validateFunctionalDeadline(good, pending, accepted); err == nil {
		t.Fatal("different accepted Turn admitted")
	}
}

func TestFunctionalDeadlineReaderRetainsPrivacyAndStrictJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "deadline.json")
	valid := functionalDeadlineBoundary{m2SubmitBoundary: m2SubmitBoundary{Schema: "fixture"}, Cause: "DEADLINE_EXCEEDED"}
	body, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	var got functionalDeadlineBoundary
	if err := readM2PrivateJSON(path, &got); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := readM2PrivateJSON(path, &got); err == nil {
		t.Fatal("public diagnostic file accepted")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	if err := readM2PrivateJSON(alias, &got); err == nil {
		t.Fatal("aliased diagnostic file accepted")
	}
	link := filepath.Join(dir, "hardlink")
	if err := os.Link(path, link); err != nil {
		t.Fatal(err)
	}
	if err := readM2PrivateJSON(path, &got); err == nil {
		t.Fatal("multiply linked diagnostic file accepted")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]byte{append(append([]byte(nil), body...), []byte("{}")...), []byte("{\"schema\":\"fixture\",\"unadvertised\":true}")} {
		if err := os.WriteFile(path, invalid, 0600); err != nil {
			t.Fatal(err)
		}
		if err := readM2PrivateJSON(path, &got); err == nil {
			t.Fatal("unbounded diagnostic shape accepted")
		}
	}
}

func TestFunctionalAttachmentsAreDistinctValidBoundedJPEGs(t *testing.T) {
	first, second := functionalJPEG(48), functionalJPEG(208)
	if bytes.Equal(first, second) {
		t.Fatal("shared and A-only fixture content must differ")
	}
	for _, body := range [][]byte{first, second} {
		decoded, err := jpeg.Decode(bytes.NewReader(body))
		if err != nil || decoded.Bounds().Dx() != 8 || decoded.Bounds().Dy() != 8 || len(body) > 4096 {
			t.Fatal("fixture is not a bounded real JPEG", err)
		}
	}
}
