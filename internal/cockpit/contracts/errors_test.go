package contracts

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

func TestActionClassVocabularyAndFailClosedFallback(t *testing.T) {
	classes := []ActionClass{"empty", "retry", "refresh", "reconcile", "fix_request", "denied",
		"unavailable", "target_missing", "target_incompatible", "incompatible", "operator_repair"}
	for _, class := range classes {
		entry := exitEntry("KNOWN", 1, class)
		got := classifyError(ProfileSanho, []ErrorEntry{entry}, errorEvidence{code: "KNOWN"}, false)
		if got.Code != "KNOWN" || got.Class != class || got.Retryable != (class == ActionRetry) {
			t.Fatalf("%s: %+v", class, got)
		}
	}
	for _, tc := range []struct{ code, action string }{
		{"", "retry"}, {"known", "retry"}, {"NATIVE_SECRET", "retry"}, {"KNOWN", "retry_v2"}, {"KNOWN", "Retry"},
	} {
		entry := exitEntry("KNOWN", 1, ActionClass(tc.action))
		if got := classifyError(ProfileSanho, []ErrorEntry{entry}, errorEvidence{code: tc.code}, false); got != unknownToolError() {
			t.Fatalf("%+v: %+v", tc, got)
		}
	}
}

func TestRetryRequiresRetryClassAndFinalAgreement(t *testing.T) {
	for _, tc := range []struct {
		name    string
		profile EnvelopeProfile
		class   ActionClass
		static  bool
		native  *bool
		mode    string
		want    bool
	}{
		{"refresh true true", ProfileAquarium, ActionRefresh, true, new(true), "", false},
		{"retry false false", ProfileAquarium, ActionRetry, false, new(false), "", false},
		{"Aquarium agree", ProfileAquarium, ActionRetry, true, new(true), "", true},
		{"Aquarium disagree", ProfileAquarium, ActionRetry, true, new(false), "", false},
		{"Aquarium missing bit", ProfileAquarium, ActionRetry, true, nil, "", false},
		{"Haeryong agrees", ProfileHaeryong, ActionRetry, true, new(true), "", true},
		{"Haeryong bit disagrees", ProfileHaeryong, ActionRetry, true, new(false), "", false},
		{"Haepari same key agrees", ProfileHaepari, ActionRetry, true, nil, "retry_same_key", true},
		{"Haepari none disagrees", ProfileHaepari, ActionRetry, true, nil, "none", false},
		{"Haepari same key table refuses", ProfileHaepari, ActionRetry, false, nil, "retry_same_key", false},
		{"Haepari unknown mode", ProfileHaepari, ActionRetry, true, nil, "retry_anyway", false},
		{"Podway ignores false", ProfilePodway, ActionRetry, true, new(false), "", true},
		{"Podway ignores true", ProfilePodway, ActionRefresh, false, new(true), "", false},
		{"Podway table still gates retry", ProfilePodway, ActionRetry, false, new(true), "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := ErrorEntry{Code: "CODE", ActionClass: tc.class, Retryable: &tc.static}
			got := classifyError(tc.profile, []ErrorEntry{entry}, errorEvidence{"CODE", tc.native, tc.mode}, false)
			if got.Retryable != tc.want || got.Class != tc.class {
				t.Fatalf("got %+v, want class=%s retry=%v", got, tc.class, tc.want)
			}
		})
	}

	reconcile := []ErrorEntry{exitEntry("UNCERTAIN", 1, ActionReconcile)}
	for _, mode := range []string{"reconcile", "none", "retry_same_key", "unknown"} {
		got := classifyError(ProfileHaepari, reconcile, errorEvidence{code: "UNCERTAIN", retryMode: mode}, false)
		if got.Retryable || (got.Class == ActionReconcile) != (mode == "reconcile") {
			t.Fatalf("Haepari mode %s: %+v", mode, got)
		}
	}
}

func TestInterimErrorTablesEveryRowAndPublishedOverride(t *testing.T) {
	type expected struct {
		code  string
		exit  int
		class ActionClass
	}
	tables := []struct {
		profile EnvelopeProfile
		rows    []ErrorEntry
		want    []expected
	}{
		{ProfilePodway, podwayErrors(), []expected{
			{"WORKSPACE_NOT_INITIALIZED", 5, ActionEmpty}, {"SESSION_NOT_FOUND", 1, ActionEmpty},
			{"WORKSPACE_BUSY", 4, ActionRetry}, {"WORKSPACE_MAINTENANCE", 4, ActionRetry},
			{"HISTORY_PAGE_TOKEN_STALE", 4, ActionRefresh}, {"WORKSPACE_CONTRACT_MISMATCH", 5, ActionTargetIncompatible},
			{"LEGACY_RUNTIME_STATE_UNSUPPORTED", 5, ActionTargetIncompatible}, {"WORKSPACE_SCHEMA_UNSUPPORTED", 5, ActionTargetIncompatible},
			{"NOT_A_GIT_WORKTREE", 5, ActionTargetMissing}, {"WORKTREE_GONE", 5, ActionTargetMissing},
			{"WORKSPACE_STATE_UNREADABLE", 5, ActionOperatorRepair},
		}},
		{ProfileSanho, sanhoErrors(), []expected{
			{"not_in_workspace", 1, ActionEmpty}, {"v1_workspace", 1, ActionTargetIncompatible},
			{"registry_lock_timeout", 1, ActionRetry}, {"canonical_unreachable", 1, ActionUnavailable},
			{"inspection_unavailable", 1, ActionUnavailable}, {"invalid_arguments", 1, ActionFixRequest},
			{"unknown_target", 1, ActionFixRequest}, {"clone_missing", 1, ActionOperatorRepair},
			{"config_corrupt", 1, ActionOperatorRepair}, {"base_corrupt", 1, ActionOperatorRepair},
			{"too_large", 1, ActionOperatorRepair}, {"internal", 2, ActionOperatorRepair},
		}},
	}
	for _, table := range tables {
		if len(table.rows) != len(table.want) {
			t.Fatalf("table length %s: %d", table.profile, len(table.rows))
		}
		for i, row := range table.want {
			got := classifyError(table.profile, table.rows, errorEvidence{code: row.code, retryable: new(true)}, false)
			if got.Code != row.code || table.rows[i].ExitCode == nil || *table.rows[i].ExitCode != row.exit ||
				got.Class != row.class || got.Retryable != (row.class == ActionRetry) {
				t.Fatalf("%s row %+v: %+v", table.profile, row, got)
			}
		}
	}
	for _, tool := range []domain.ToolID{domain.ToolPodway, domain.ToolSanho} {
		read := ReadRegistration{Tool: tool, Errors: []ErrorEntry{}}
		if len(read.errorTable()) != 0 {
			t.Fatalf("empty published %s table fell back to interim", tool)
		}
	}
	for _, exit := range []int{1, 2, 130, 143} {
		got, keep := gaebokchiExit(exit, nil)
		want := ActionOperatorRepair
		if exit == 130 || exit == 143 {
			want = ActionEmpty
		}
		if got.Class != want || got.Retryable || keep != (want == ActionEmpty) {
			t.Fatalf("Gaebokchi exit %d: %+v %v", exit, got, keep)
		}
	}
}

func TestRemoteErrorHasOnlyThreeFieldsAndLocalDiagnosticsStayLocal(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolHaeryong, ID: "docs", Profile: ProfileHaeryong,
		Schemas: []string{"haeryong.v1"}, Errors: []ErrorEntry{{Code: "BUSY", HTTPStatus: new(503), ActionClass: ActionRetry, Retryable: new(true)}}}
	got, err := DecodeRead(reg, ReadInput{HTTPStatus: 503, Stderr: []byte("PRIVATE stderr"), Body: []byte(
		`{"request_id":"id","error":{"code":"BUSY","retryable":false,"message":"PRIVATE message","details":{"path":"PRIVATE path","recovery":["PRIVATE argv"]}}}`)})
	if err != nil {
		t.Fatal(err)
	}
	failure, ok := got.Failure()
	var fields map[string]any
	if err := json.Unmarshal(rawJSON(failure), &fields); err != nil {
		t.Fatal(err)
	}
	if !ok || !reflect.DeepEqual(fields, map[string]any{"code": "BUSY", "class": "retry", "retryable": false}) {
		t.Fatalf("remote fields: %#v", fields)
	}
	local, stderr := got.LocalDiagnostics()
	if strings.Count(string(local), "PRIVATE") != 3 || string(stderr) != "PRIVATE stderr" || got.LocalData() != nil {
		t.Fatalf("local diagnostic fields: %s %s", local, stderr)
	}
}

func TestStaticToolIncompatibilityDiscardsData(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolHaepari, ID: "events", Profile: ProfileHaepari, Schemas: []string{observerSchema},
		Errors: []ErrorEntry{{Code: "WRONG_CONTRACT", ActionClass: ActionIncompatible, Retryable: new(false)}}}
	got := readFixture(t, reg, `{"schema":"haepari.observer/v1","type":"error","error":{"code":"WRONG_CONTRACT","retry":"none"},"events":{"secret":"partial"}}`, nil)
	failure, ok := got.Failure()
	if !ok || failure.Class != ActionIncompatible || got.LocalData() != nil {
		t.Fatalf("tool-wide result: %+v %s", failure, got.LocalData())
	}
}
