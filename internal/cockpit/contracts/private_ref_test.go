package contracts

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/domain"
)

func TestPublicContextRefsSingleGuard(t *testing.T) {
	repoRef := "aq:git:repo:" + strings.Repeat("a", 64)
	commitRef := "aq:git:commit:" + strings.Repeat("b", 40)
	shortCommit := "aq:git:commit:abc123"
	podwayRef := "aq:podway:session:11111111-1111-7111-8111-111111111111"
	mulgaeRef := "aq:mulgae:run:r_01930000-0000-7000-8000-000000000001"
	haepariJobRef := "aq:haepari:job:job-1"

	blocked := []string{
		"aq:haepari:lock-request:req-canary-01",
		"AQ:HAEPARI:LOCK-REQUEST:REQ-UPPER",
		"aq%3Ahaepari%3Alock-request%3Areq-enc1",
		"aq%253Ahaepari%253Alock-request%253Areq-enc2",
		"aq:haepari:request-key:rk-canary",
		"aq:haepari:grant:g-canary",
		"aq:haepari:grant-id:gid-canary",
		"aq:haepari:mutation-key:mk-canary",
		"aq:haepari:plan-token:pt-canary",
		"aq:haepari:page-token:pg-canary",
		"aq:sorage:credential:cred-canary",
		"aq:sorage:token:tok-canary",
		"aq:sorage:local-path:p-canary",
		"aq:gaori:run:ghp_secretfixturetoken1234",
		"aq:gaori:run:sk-proj-secretfixturetoken1234",
		"aq:gaori:run:Bearer secret-token",
		"/Users/alice/private/repo",
		"%2FUsers%2Falice%2Fprivate",
		"%252FUsers%252Falice%252Fprivate",
		"not-a-ref",
		"",
	}
	for _, ref := range blocked {
		if ValidPublicContextRef(ref) {
			t.Errorf("ValidPublicContextRef accepted blocked ref %q", ref)
		}
		if ValidPublicWireContextRef(ref) {
			t.Errorf("ValidPublicWireContextRef accepted blocked ref %q", ref)
		}
	}

	if ValidPublicContextRef(shortCommit) {
		t.Errorf("ValidPublicContextRef accepted short git commit %q", shortCommit)
	}
	if !ValidPublicWireContextRef(shortCommit) {
		t.Errorf("ValidPublicWireContextRef rejected short git wire ref %q", shortCommit)
	}

	input := append([]string{repoRef, podwayRef, repoRef, shortCommit, commitRef, mulgaeRef, haepariJobRef}, blocked...)
	strict := PublicContextRefs(input)
	wantStrict := []string{repoRef, podwayRef, commitRef, mulgaeRef, haepariJobRef}
	if !slices.Equal(strict, wantStrict) {
		t.Fatalf("PublicContextRefs = %v, want %v", strict, wantStrict)
	}

	wire := PublicWireContextRefs(input)
	wantWire := []string{repoRef, podwayRef, shortCommit, commitRef, mulgaeRef, haepariJobRef}
	if !slices.Equal(wire, wantWire) {
		t.Fatalf("PublicWireContextRefs = %v, want %v", wire, wantWire)
	}

	// Cap at anchors.MaxRefs (16) while preserving order and removing duplicates.
	many := make([]string, 0, 22)
	for i := range 20 {
		many = append(many, fmt.Sprintf("aq:gaori:run:20261221T010203-%03d", i))
	}
	many = append([]string{"aq:haepari:lock-request:dropped", many[0]}, many...)
	capped := PublicContextRefs(many)
	if len(capped) != anchors.MaxRefs || capped[0] != "aq:gaori:run:20261221T010203-000" || capped[15] != "aq:gaori:run:20261221T010203-015" {
		t.Fatalf("capped refs = %v (len=%d)", capped, len(capped))
	}
	if got := PublicContextRefs(blocked); got != nil {
		t.Fatalf("all-blocked PublicContextRefs = %v, want nil", got)
	}
}

func TestProjectionsStripHandleRefsOnLocalAndRemote(t *testing.T) {
	pubRef := "aq:git:repo:" + strings.Repeat("a", 64)
	handleRaw := "aq:haepari:lock-request:req-sentinel-99"
	handleEnc := "aq%253Ahaepari%253Alock-request%253Areq-sentinel-enc"

	assertNoHandles := func(t *testing.T, label string, raw []byte) {
		t.Helper()
		text := string(raw)
		for _, canary := range []string{handleRaw, handleEnc, "req-sentinel-99", "req-sentinel-enc", "lock-request"} {
			if strings.Contains(strings.ToLower(text), strings.ToLower(canary)) {
				t.Fatalf("%s leaked handle canary %q in %s", label, canary, text)
			}
		}
		if !strings.Contains(text, pubRef) {
			t.Fatalf("%s dropped valid public ref %q in %s", label, pubRef, text)
		}
	}

	// Haepari jobs.list & locks.list (both local and remote).
	for _, tc := range []struct {
		id, body string
	}{
		{"jobs.list", fmt.Sprintf(`{"jobs":[{"receipt":{"job_id":"j1","job_state":"running"},"context_refs":[%q,%q,%q]}],"more":false}`, pubRef, handleRaw, handleEnc)},
		{"locks.list", fmt.Sprintf(`{"requests":[{"lock_id":"l1","holder":"mulgae:s1:r1","state":"granted","context_refs":[%q,%q,%q]}],"more":false}`, pubRef, handleRaw, handleEnc)},
	} {
		res := haepariRead(t, tc.id, tc.body)
		localRaw, err := ProjectLocal(res)
		if err != nil {
			t.Fatalf("local project haepari %s: %v", tc.id, err)
		}
		assertNoHandles(t, "haepari local "+tc.id, localRaw)
		remoteRaw, err := ProjectRemote(res)
		if err != nil {
			t.Fatalf("remote project haepari %s: %v", tc.id, err)
		}
		assertNoHandles(t, "haepari remote "+tc.id, remoteRaw)
	}

	// Mulgae runs list (both local and remote).
	mulgaeBody := fmt.Sprintf(`{"schema":"mulgae.runs-list/v1","tool_version":"v0.1.29","source":{"revision":"sha256:%s"},"data":{"omitted_count":0,"runs":[{"run_id":"r_01930000-0000-7000-8000-000000000001","kind":"status_read","run_state":"completed","context_refs":[%q,%q,%q]}]}}`,
		strings.Repeat("1", 64), pubRef, handleRaw, handleEnc)
	mulgaeRes, err := DecodeRead(ReadRegistration{
		Tool: domain.ToolMulgae, ID: "runs list", Profile: ProfileAquarium, ToolVersion: "v0.1.29", Schemas: []string{"mulgae.runs-list/v1"}, Remote: true,
	}, ReadInput{Body: []byte(mulgaeBody), ExitCode: new(0)})
	if err != nil {
		t.Fatalf("decode mulgae runs list: %v", err)
	}
	for _, remote := range []bool{false, true} {
		raw, err := ProjectCLIRead(mulgaeRes, remote)
		if err != nil {
			t.Fatalf("project mulgae remote=%t: %v", remote, err)
		}
		assertNoHandles(t, fmt.Sprintf("mulgae remote=%t", remote), raw)
	}

	// Haeryong get-jobs (both library and console).
	jobID := "11111111-1111-4111-8111-111111111111"
	jobDoc := object{
		"items": []any{
			object{
				"job_id":       jobID,
				"kind":         "import",
				"state":        "completed",
				"revision":     1,
				"created_at":   "2026-12-21T00:00:00Z",
				"updated_at":   "2026-12-21T00:00:00Z",
				"context_refs": []any{pubRef, handleRaw, handleEnc},
			},
		},
		"next_cursor": nil,
	}
	libRes := ReadResult{
		tool:    domain.ToolHaeryong,
		id:      "get-jobs",
		remote:  true,
		hasData: true,
		data:    jobDoc,
		meta:    ReadMetadata{Schema: HaeryongLibrarySchema},
	}
	libRaw, err := ProjectHaeryongLibrary(libRes)
	if err != nil {
		t.Fatalf("ProjectHaeryongLibrary get-jobs: %v", err)
	}
	assertNoHandles(t, "haeryong library get-jobs", libRaw)

	consoleRaw, err := ConsoleProject("get-jobs", "", "", jobDoc)
	if err != nil {
		t.Fatalf("ConsoleProject get-jobs: %v", err)
	}
	assertNoHandles(t, "haeryong console get-jobs", consoleRaw)
}
