package contracts

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

func TestPodwayV0220SessionContextProjectionAndCompat(t *testing.T) {
	// Compatibility matrix: v0.2.20 digest requires session.context; v0.2.19/PANEL do not.
	if !PodwayRequiresSessionContext(Handshake{Version: "v0.2.20", ContractManifestDigest: PodwayV0220Digest}) {
		t.Fatal("v0.2.20 digest must require session.context")
	}
	if PodwayRequiresSessionContext(Handshake{Version: "v0.2.19", ContractManifestDigest: PodwayV0219Digest}) {
		t.Fatal("v0.2.19 must NOT require session.context")
	}
	if PodwayRequiresSessionContext(Handshake{Version: "v0.2.19", ContractManifestDigest: "sha256:59ac63a58840bf78726d8c4b5e33318344a06b2ed09bdea00e275e797a8a90af"}) {
		t.Fatal("v0.2.19 PANEL must NOT require session.context")
	}

	pubRef := "aq:git:repo:" + strings.Repeat("a", 64)
	handleCanary := "aq:haepari:lock-request:req-podway-secret-1"
	wsUUID := "11111111-1111-4111-8111-111111111111"
	sessUUID := "22222222-2222-4222-8222-222222222222"

	reg := ReadRegistration{
		Tool:      domain.ToolPodway,
		ID:        PodwayContextShowID,
		Profile:   ProfilePodway,
		Operation: "session.context",
		Schemas:   []string{PodwaySessionContextV1},
		Remote:    true,
	}

	// Valid payload with mixed public + private handle -> stripped on BOTH local and remote!
	body := `{"schema":"podway.output/v4","command":"session.context","request_id":"r1","generated_at":"2026-12-21T00:00:00Z","workspace":{"uuid":"` + wsUUID + `","latest_workspace_sequence":1},"result":{"schema":"podway.session-context-result/v1","workspace":"` + wsUUID + `","session":"` + sessUUID + `","session_location":"current","session_ref":"aq:podway:session:` + sessUUID + `","context_refs":["` + pubRef + `","` + handleCanary + `"]},"warnings":[]}`
	zero := 0
	res, err := DecodeRead(reg, ReadInput{Body: []byte(body), ExitCode: &zero})
	if err != nil {
		t.Fatalf("DecodeRead(session.context): %v", err)
	}
	for _, remote := range []bool{false, true} {
		out, err := ProjectCLIRead(res, remote)
		if err != nil {
			t.Fatalf("ProjectCLIRead(remote=%t): %v", remote, err)
		}
		if strings.Contains(string(out), "req-podway-secret-1") || strings.Contains(string(out), "lock-request") {
			t.Fatalf("ProjectCLIRead(remote=%t) leaked handle canary: %s", remote, out)
		}
		var doc struct {
			Workspace       string   `json:"workspace"`
			Session         string   `json:"session"`
			SessionLocation string   `json:"session_location"`
			ContextRefs     []string `json:"context_refs"`
		}
		if err := json.Unmarshal(out, &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Workspace != wsUUID || doc.Session != sessUUID || doc.SessionLocation != "current" || !slices.Equal(doc.ContextRefs, []string{pubRef}) {
			t.Fatalf("unexpected projected session.context (remote=%t): %+v", remote, doc)
		}
	}

	// Empty array preserves []string{} (never nil).
	emptyBody := `{"schema":"podway.output/v4","command":"session.context","request_id":"r2","generated_at":"2026-12-21T00:00:00Z","workspace":{"uuid":"` + wsUUID + `","latest_workspace_sequence":2},"result":{"schema":"podway.session-context-result/v1","workspace":"` + wsUUID + `","session":"` + sessUUID + `","session_location":"archived","session_ref":"aq:podway:session:` + sessUUID + `","context_refs":[]},"warnings":[]}`
	resEmpty, err := DecodeRead(reg, ReadInput{Body: []byte(emptyBody), ExitCode: &zero})
	if err != nil {
		t.Fatalf("DecodeRead(empty): %v", err)
	}
	outEmpty, err := ProjectCLIRead(resEmpty, false)
	if err != nil {
		t.Fatalf("ProjectCLIRead(empty): %v", err)
	}
	if !strings.Contains(string(outEmpty), `"context_refs":[]`) {
		t.Fatalf("expected non-null empty context_refs array, got %s", outEmpty)
	}

	// Malformed context_refs fails closed!
	badBody := `{"schema":"podway.output/v4","command":"session.context","request_id":"r3","generated_at":"2026-12-21T00:00:00Z","workspace":{"uuid":"` + wsUUID + `","latest_workspace_sequence":3},"result":{"schema":"podway.session-context-result/v1","workspace":"` + wsUUID + `","session":"` + sessUUID + `","session_location":"current","context_refs":"not-an-array"},"warnings":[]}`
	resBad, err := DecodeRead(reg, ReadInput{Body: []byte(badBody), ExitCode: &zero})
	if err != nil {
		t.Fatalf("DecodeRead(bad): %v", err)
	}
	if _, err := ProjectCLIRead(resBad, false); err == nil {
		t.Fatal("expected malformed context_refs to fail closed")
	}
}

func TestHaeryongK10ContextRefsProjectionsAndDraftExclusion(t *testing.T) {
	pubRef := "aq:git:repo:" + strings.Repeat("b", 64)
	handleCanary := "aq:haepari:lock-request:req-haeryong-secret"

	// 1. Capabilities projects features.context_refs.
	capReg := ReadRegistration{Tool: domain.ToolHaeryong, ID: "library-capabilities", Profile: ProfileHaeryong, Schemas: []string{HaeryongLibrarySchema}, Remote: true}
	capRaw := `{"request_id":"req-1","data":{"library_id":"lib-1","api_version":"1.0","features":{"ai":true,"context_refs":true,"drafts":true}}}`
	capRes, err := DecodeRead(capReg, ReadInput{Body: []byte(capRaw), HTTPStatus: http.StatusOK})
	if err != nil {
		t.Fatalf("DecodeRead(capabilities): %v", err)
	}
	capOut, err := ProjectRemote(capRes)
	if err != nil {
		t.Fatalf("ProjectRemote(capabilities): %v", err)
	}
	if !strings.Contains(string(capOut), `"context_refs":true`) {
		t.Fatalf("capabilities projection dropped features.context_refs: %s", capOut)
	}

	// 2. Document + version project filtered context_refs and strip private handles.
	docReg := ReadRegistration{Tool: domain.ToolHaeryong, ID: "library-document", Profile: ProfileHaeryong, Schemas: []string{HaeryongLibrarySchema}, Remote: true}
	docRaw := `{"request_id":"req-2","data":{"document_id":"doc-1","title":"Plan","kind":"plan","state":"published","context_refs":["` + pubRef + `","` + handleCanary + `"]}}`
	docRes, err := DecodeRead(docReg, ReadInput{Body: []byte(docRaw), HTTPStatus: http.StatusOK})
	if err != nil {
		t.Fatalf("DecodeRead(library-document): %v", err)
	}
	docOut, err := ProjectRemote(docRes)
	if err != nil {
		t.Fatalf("ProjectRemote(library-document): %v", err)
	}
	if strings.Contains(string(docOut), "req-haeryong-secret") || strings.Contains(string(docOut), "lock-request") {
		t.Fatalf("Haeryong document projection leaked handle canary: %s", docOut)
	}
	if !strings.Contains(string(docOut), pubRef) {
		t.Fatalf("Haeryong document projection dropped public context_ref: %s", docOut)
	}

	verReg := ReadRegistration{Tool: domain.ToolHaeryong, ID: "library-version", Profile: ProfileHaeryong, Schemas: []string{HaeryongLibrarySchema}, Remote: true}
	verRaw := `{"request_id":"req-3","data":{"version_id":"ver-1","document_id":"doc-1","version_number":1,"context_refs":["` + pubRef + `","` + handleCanary + `"]}}`
	verRes, err := DecodeRead(verReg, ReadInput{Body: []byte(verRaw), HTTPStatus: http.StatusOK})
	if err != nil {
		t.Fatalf("DecodeRead(library-version): %v", err)
	}
	verOut, err := ProjectRemote(verRes)
	if err != nil {
		t.Fatalf("ProjectRemote(library-version): %v", err)
	}
	if strings.Contains(string(verOut), "req-haeryong-secret") || !strings.Contains(string(verOut), pubRef) {
		t.Fatalf("Haeryong version projection wrong: %s", verOut)
	}

	// 3. Draft read DTO must emit 0 context_refs even if upstream included one.
	draftReg := ReadRegistration{Tool: domain.ToolHaeryong, ID: "get-drafts-id", Profile: ProfileHaeryong, Schemas: []string{HaeryongLibrarySchema}, Remote: true}
	draftRaw := `{"request_id":"req-4","data":{"draft_id":"d-1","title":"Working Draft","state":"editing","job_id":"job-1","context_refs":["` + pubRef + `"]}}`
	draftRes, err := DecodeRead(draftReg, ReadInput{Body: []byte(draftRaw), HTTPStatus: http.StatusOK})
	if err != nil {
		t.Fatalf("DecodeRead(draft): %v", err)
	}
	draftOut, err := ProjectRemote(draftRes)
	if err != nil {
		t.Fatalf("ProjectRemote(draft): %v", err)
	}
	if strings.Contains(string(draftOut), "context_refs") {
		t.Fatalf("Draft read DTO must keep 0 context_refs, got: %s", draftOut)
	}
}

func TestGaoriAndSorageAdditiveContextRefsProjection(t *testing.T) {
	pubRef := "aq:git:repo:" + strings.Repeat("c", 64)
	handleCanary := "aq:haepari:lock-request:req-gaori-sorage-secret"
	zero := 0

	// Gaori: OBSRV without context_refs still projects cleanly; CTXRF projects filtered context_refs.
	gaoriReg := ReadRegistration{Tool: domain.ToolGaori, ID: "runs list", Profile: ProfileGaori, Schemas: []string{"gaori.runs-list/v1"}, Remote: true}
	obsrvRaw := `{"schema":"gaori.runs-list/v1","tool_version":"v0.2.0","source":{"revision":"rev1"},"page":{"next_cursor":null},"data":{"runs":[{"native_id":"r1","command_id":"unit","status":"passed"}],"skipped_runs":0}}`
	obsrvRes, err := DecodeRead(gaoriReg, ReadInput{Body: []byte(obsrvRaw), ExitCode: &zero})
	if err != nil {
		t.Fatalf("DecodeRead(gaori OBSRV): %v", err)
	}
	obsrvOut, err := ProjectCLIRead(obsrvRes, true)
	if err != nil || strings.Contains(string(obsrvOut), "context_refs") {
		t.Fatalf("OBSRV projection failed or invented context_refs: %s, %v", obsrvOut, err)
	}

	ctxrfRaw := `{"schema":"gaori.runs-list/v1","tool_version":"v0.2.0","source":{"revision":"rev2"},"page":{"next_cursor":null},"data":{"runs":[{"native_id":"r2","command_id":"unit","status":"passed","context_refs":["` + pubRef + `","` + handleCanary + `"]}],"skipped_runs":0}}`
	ctxrfRes, err := DecodeRead(gaoriReg, ReadInput{Body: []byte(ctxrfRaw), ExitCode: &zero})
	if err != nil {
		t.Fatalf("DecodeRead(gaori CTXRF): %v", err)
	}
	ctxrfOut, err := ProjectCLIRead(ctxrfRes, true)
	if err != nil {
		t.Fatalf("ProjectCLIRead(gaori CTXRF): %v", err)
	}
	if strings.Contains(string(ctxrfOut), "req-gaori-sorage-secret") || !strings.Contains(string(ctxrfOut), pubRef) {
		t.Fatalf("CTXRF Gaori projection wrong: %s", ctxrfOut)
	}

	// Sorage: memo.list & memo.get strip handle canaries while preserving public refs.
	sorageReg := ReadRegistration{Tool: domain.ToolSorage, ID: "memo.get", Profile: ProfileSorage, Schemas: []string{sorageSchema}, Remote: true}
	sorageRaw := `{"ok":true,"data":{"id":"m-1","projectId":"p-1","title":"Memo","body":"Body","state":"open","rowVersion":1,"context_refs":["` + pubRef + `","` + handleCanary + `"]},"meta":{"requestId":"r1"}}`
	sorageRes, err := DecodeRead(sorageReg, ReadInput{Body: []byte(sorageRaw), HTTPStatus: http.StatusOK})
	if err != nil {
		t.Fatalf("DecodeRead(sorage memo.get): %v", err)
	}
	sorageOut, err := ProjectRemote(sorageRes)
	if err != nil {
		t.Fatalf("ProjectRemote(sorage memo.get): %v", err)
	}
	if strings.Contains(string(sorageOut), "req-gaori-sorage-secret") || !strings.Contains(string(sorageOut), pubRef) {
		t.Fatalf("Sorage memo projection wrong: %s", sorageOut)
	}
}

func TestProjectPodwayWatchHandleCanary(t *testing.T) {
	pubRef := "aq:git:repo:" + strings.Repeat("d", 64)
	reqSentinel := "pw-watch-req-98765"
	grantSentinel := "pw-watch-grant-54321"
	mutSentinel := "pw-watch-mut-10987"
	handleRaw := "aq:haepari:lock-request:" + reqSentinel
	handleDoubleEnc := "aq%253Ahaepari%253Alock-request%253A" + reqSentinel
	grantRef := "aq:haepari:grant-id:" + grantSentinel
	mutRef := "aq:haepari:mutation-key:" + mutSentinel
	canaries := []string{reqSentinel, grantSentinel, mutSentinel, "lock-request", "lock_request", "grant-id", "mutation-key", `"request_id"`, `"context_refs"`}
	zero := 0
	wsUUID := "11111111-1111-4111-8111-111111111111"
	sessUUID := "22222222-2222-4222-8222-222222222222"

	cases := []struct {
		id     string
		op     string
		schema string
		result string
	}{
		{
			id:     "status --compact",
			op:     "session.status",
			schema: podwayStatusV1,
			result: `{"schema":"` + podwayStatusV1 + `","workspace":"` + wsUUID + `","workspace_sequence":7,"lifecycle":"active","retained_group_count":0,"trace_length":1,"request_id":"` + reqSentinel + `","context_refs":["` + pubRef + `","` + handleRaw + `","` + handleDoubleEnc + `","` + grantRef + `","` + mutRef + `"],"cursor":{"session":"` + sessUUID + `","session_revision":2,"attempt":{"session":"` + sessUUID + `","node":"` + handleRaw + `","attempt":1,"scope":{"kind":"base"}}},"items":[{"item":"` + grantRef + `","revision":1,"recorded":true}]}`,
		},
		{
			id:     PodwayObserveID,
			op:     "session.observe",
			schema: podwayObserveV8,
			result: `{"schema":"` + podwayObserveV8 + `","workspace":"` + wsUUID + `","workspace_sequence":8,"lifecycle":"active","retained_group_count":0,"trace_length":1,"title":"` + handleRaw + `","request_id":"` + reqSentinel + `","context_refs":["` + pubRef + `","` + handleRaw + `"],"open_blockers":["blk-1","` + handleRaw + `","` + handleDoubleEnc + `","` + grantRef + `","` + mutRef + `"],"counters":[{"scope":"base","node":"step-1","attempt_count":1,"decision_entry":1}],"goal":{"statement":"` + handleDoubleEnc + `","revision":1,"outcome":"open","criteria":[{"id":"c1","statement":"` + mutRef + `","status":"pending"}]},"guidance":{"ready":true,"items":[{"item":"safe","required":true,"satisfied":true}]}}`,
		},
		{
			id:     "history dag",
			op:     "history.dag",
			schema: podwayDAGV1,
			result: `{"schema":"` + podwayDAGV1 + `","workspace":"` + wsUUID + `","session":"` + sessUUID + `","session_location":"current","session_revision":2,"request_id":"` + reqSentinel + `","context_refs":["` + pubRef + `","` + handleRaw + `"],"detail":{"definition_digest":"sha256:abcd","projection_digest":"sha256:ef01","scope":{"kind":"base"}},"graph":{"schema":"podway.dag/v1","entry":"start","definition_digest":"sha256:abcd","nodes":[{"id":"start","use":"task","type":"step","entry":true,"terminal":false},{"id":"` + handleRaw + `","use":"` + grantRef + `","type":"step","entry":false,"terminal":true}],"edges":[{"from":"start","to":"` + mutRef + `","effect":"advance"}],"execution_group":{"anchor":"start","success_return":"done"}}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			reg := ReadRegistration{
				Tool: domain.ToolPodway, ID: tc.id, Profile: ProfilePodway,
				Operation: tc.op, Schemas: []string{tc.schema}, Remote: true,
			}
			env := `{"schema":"podway.output/v4","command":"` + tc.op + `","request_id":"env-` + reqSentinel + `","generated_at":"2026-12-21T00:00:00Z","workspace":{"uuid":"` + wsUUID + `","latest_workspace_sequence":8},"result":` + tc.result + `,"warnings":[]}`
			res, err := DecodeRead(reg, ReadInput{Body: []byte(env), ExitCode: &zero})
			if err != nil {
				t.Fatalf("DecodeRead(%s): %v", tc.id, err)
			}
			out, err := ProjectPodwayWatch(res)
			if err != nil {
				t.Fatalf("ProjectPodwayWatch(%s): %v", tc.id, err)
			}
			lower := strings.ToLower(string(out))
			for _, canary := range canaries {
				if strings.Contains(lower, canary) {
					t.Fatalf("ProjectPodwayWatch(%s) leaked canary %q in %s", tc.id, canary, out)
				}
			}
		})
	}

	// Verify ProjectPodwayWatch fails closed for non-Watch session.context reads.
	ctxReg := ReadRegistration{
		Tool: domain.ToolPodway, ID: PodwayContextShowID, Profile: ProfilePodway,
		Operation: "session.context", Schemas: []string{PodwaySessionContextV1}, Remote: true,
	}
	ctxEnv := `{"schema":"podway.output/v4","command":"session.context","request_id":"env-ctx","generated_at":"2026-12-21T00:00:00Z","workspace":{"uuid":"` + wsUUID + `","latest_workspace_sequence":8},"result":{"schema":"podway.session-context-result/v1","workspace":"` + wsUUID + `","session":"` + sessUUID + `","session_location":"current","context_refs":["` + pubRef + `","` + handleRaw + `"]},"warnings":[]}`
	ctxRes, err := DecodeRead(ctxReg, ReadInput{Body: []byte(ctxEnv), ExitCode: &zero})
	if err != nil {
		t.Fatalf("DecodeRead(session.context): %v", err)
	}
	if _, err := ProjectPodwayWatch(ctxRes); err != ErrRemoteProjection {
		t.Fatalf("ProjectPodwayWatch(session.context) = %v, want ErrRemoteProjection", err)
	}
}
