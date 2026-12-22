// Package reviews holds the EPIC-021/EPIC-022 Mulgae observation fixture and
// the isolated Mulgae harness used by acceptance tests. See README.md.
package reviews

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

// Version is the delivered EPIC-022 handshake version.
const Version = "v0.1.29-0.20261216012435-f7032f490c7c"

// Scenario identifiers. Every UUIDv7 is lowercase with variant 8.
const (
	RunA     = "r_0190f000-0000-7000-8000-00000000000a" // (a) running ordinary review
	RunB     = "r_0190f000-0000-7000-8000-00000000000b" // (b) committed live composite
	RunC     = "r_0190f000-0000-7000-8000-00000000000c" // (c) lock-waiting diagnostic row
	SessionA = "s_0190f000-0000-7000-8000-0000000000a1"
	SessionB = "s_0190f000-0000-7000-8000-0000000000b1"
	SessionC = "s_0190f000-0000-7000-8000-0000000000c1"

	// RunConfig, RunSecurity and RunUnavailable select error documents.
	RunConfig      = "r_0190f000-0000-7000-8000-0000000000e4"
	RunSecurity    = "r_0190f000-0000-7000-8000-0000000000e8"
	RunUnavailable = "r_0190f000-0000-7000-8000-0000000000e7"
)

// Digests. ReceiptA and ReceiptB are the status revisions of the published
// runs; NativeReceipt is a native status field Gul must never show.
var (
	ReceiptA       = digest("a")
	ReceiptB       = digest("b")
	ProjectBinding = digest("c")
	WrongBinding   = digest("d")
	NativeReceipt  = digest("e")
	ContentF001    = digest("f")
	HeadOID        = strings.Repeat("1", 40)
)

func digest(char string) string { return "sha256:" + strings.Repeat(char, 64) }

// Canaries must never reach a browser on any ingress.
var Canaries = []string{
	".mulgae/", "mulgae://", "MULGAE://", "Mulgae://", "content_path", "/Users/canary", "aq:haepari:lock-request:canary",
	"aq%3Ahaepari%3Agrant%3Acanary", "aq:haepari:grant:canary", "aq:haepari:mutation-key:canary", "evidence", NativeReceipt,
	"login canary /Users", "requirements/items/001.json", "detail_uri", "final_artifact_uri", "role_report_uris",
	BearerCanary,
}

// BearerCanary is the secret half of a two-token bearer credential in
// ContentText.
const BearerCanary = "canary-bearer-secret"

// LocalOnlyCanary is the path-free reason message: local and desktop only.
const LocalOnlyCanary = "login canary"

//go:embed testdata/handshake.json
var HandshakeJSON string

// Config is the fixture state, rewritten atomically between reads.
type Config struct {
	Handshake contracts.Handshake `json:"handshake"`
	Projects  map[string]Project  `json:"projects"`
}

// Project answers by canonical argv: MulgaeKeyArgs of the request, which
// excludes --output and --project-root.
type Project struct {
	Responses map[string]Response `json:"responses"`
}

type Response struct {
	Exit   int    `json:"exit"`
	Stdout string `json:"stdout"`
}

// Call is one recorded invocation. Env holds sorted variable names only.
type Call struct {
	Argv []string `json:"argv"`
	Dir  string   `json:"dir"`
	Env  []string `json:"env"`
}

func Handshake() contracts.Handshake {
	var out contracts.Handshake
	if err := json.Unmarshal([]byte(HandshakeJSON), &out); err != nil {
		panic(err)
	}
	return out
}

// Registration is a saveable Mulgae row: schema range 1..2, --project-root,
// the default version --json probe and a declared PATH.
func Registration(binary string, env map[string]string) domain.ToolRegistration {
	declared := map[string]string{"PATH": "/usr/bin:/bin"}
	for key, value := range env {
		declared[key] = value
	}
	return domain.ToolRegistration{ID: domain.ToolMulgae, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1", Max: "2"},
		CLI:     &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--project-root", Environment: declared},
	}
}

var cachedMulgaeBinary = sync.OnceValues(func() ([]byte, error) {
	_, file, _, _ := runtime.Caller(0)
	tmp, err := os.MkdirTemp("/tmp", "gul-mulgae-fx-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	binary := filepath.Join(tmp, "mulgae")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-o", binary, "./cmd/mulgae-fixture")
	cmd.Dir = filepath.Dir(file)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build Mulgae fixture: %w: %s", err, out)
	}
	return os.ReadFile(binary)
})

// Build writes the cached standalone fixture executable into dir so per-test
// <binary>.json and <binary>.calls sidecars remain completely isolated.
func Build(t testing.TB, dir string) string {
	t.Helper()
	raw, err := cachedMulgaeBinary()
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "mulgae")
	if err := os.WriteFile(binary, raw, 0o700); err != nil {
		t.Fatalf("write Mulgae fixture: %v", err)
	}
	return binary
}

// WriteConfig atomically replaces the fixture state. It needs no testing.TB,
// so an isolated Candidate can script transitions outside go test.
func WriteConfig(binary string, config Config) error {
	raw, err := json.Marshal(config)
	if err != nil {
		return err
	}
	if err := os.WriteFile(binary+".new", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(binary+".new", binary+".json")
}

func Write(t testing.TB, binary string, config Config) {
	t.Helper()
	if err := WriteConfig(binary, config); err != nil {
		t.Fatal(err)
	}
}

// Calls returns every recorded invocation, the handshake included.
func Calls(t testing.TB, binary string) []Call {
	t.Helper()
	raw, err := os.ReadFile(binary + ".calls")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls []Call
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	for dec.More() {
		var call Call
		if err := dec.Decode(&call); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, call)
	}
	return calls
}

// Reads returns the recorded invocations other than the handshake.
func Reads(t testing.TB, binary string) []Call {
	t.Helper()
	var reads []Call
	for _, call := range Calls(t, binary) {
		if strings.Join(call.Argv, " ") != "version --json" {
			reads = append(reads, call)
		}
	}
	return reads
}

// Key is the canonical argv of one request.
func Key(id string, params clirunner.ReadParams) string {
	key, err := clirunner.MulgaeKeyArgs(id, params)
	if err != nil {
		panic(fmt.Sprintf("fixture key %s %+v: %v", id, params, err))
	}
	return key
}

// Envelope is a success document. With a page argument it carries
// page.next_cursor set to that value, null included.
func Envelope(schema, revision string, data any, page ...any) string {
	doc := map[string]any{"schema": schema, "tool_version": Version, "source": map[string]any{"revision": revision}, "data": data}
	if len(page) != 0 {
		doc["page"] = map[string]any{"next_cursor": page[0]}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// ErrorDoc is a message-free mulgae.error/v1 document.
func ErrorDoc(code string) string {
	retryable := false
	for _, entry := range Handshake().Errors {
		if entry.Code == code {
			retryable = *entry.Retryable
		}
	}
	return fmt.Sprintf(`{"schema":"mulgae.error/v1","tool_version":%q,"error":{"code":%q,"retryable":%t}}`, Version, code, retryable)
}

// ErrorResponse returns a table error with its exit code. An unknown code
// exits 9.
func ErrorResponse(code string) Response {
	exit := 9
	for _, entry := range Handshake().Errors {
		if entry.Code == code {
			exit = *entry.ExitCode
		}
	}
	return Response{Exit: exit, Stdout: ErrorDoc(code)}
}

// CommandResultV27 is the native command-result shape that the released
// Mulgae build prints. Gul must reject it.
func CommandResultV27(kind string) string {
	return fmt.Sprintf(`{"schema_version":"mulgae-command-result.v27","exit":{"kind":%q},"reasons":[{"category":"artifact","code":"artifact_unavailable","message":"canary","retryable":false,"artifact_uri":null}],"result":{"kind":"status_failed"}}`, kind)
}

// LockWaitingHolder is the Haepari lock holder of row (c).
func LockWaitingHolder() string { return "mulgae:" + SessionC + ":" + RunC }

// EncodedCursor builds a <base64url>.<hex> cursor over a JSON payload.
func EncodedCursor(payload any) string {
	raw, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	sum := contracts.RawDigest(raw)
	_, hexDigest, _ := strings.Cut(sum, ":")
	if _, err := hex.DecodeString(hexDigest); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw) + "." + hexDigest
}

// Cursors of the second pages.
var (
	RunsCursor    = EncodedCursor(map[string]any{"schema_version": 1, "scope": map[string]any{"query_kind": "runs", "limit": 20}, "offset": 3})
	InspectCursor = EncodedCursor(map[string]any{"schema_version": 1, "scope": map[string]any{"project_binding": ProjectBinding,
		"publication_receipt": ReceiptB, "run_id": RunB, "query_kind": "inspect", "limit": 100}, "offset": 3})
	FindingsCursor = EncodedCursor(map[string]any{"schema_version": 1, "scope": map[string]any{"project_binding": ProjectBinding,
		"publication_receipt": ReceiptB, "run_id": RunB, "query_kind": "findings", "minimum_severity": "low", "limit": 100}, "offset": 3})
)

func runRef(run string) string { return "aq:mulgae:run:" + run }

// projectRef is the D12 repository ref of a Git project root, or "".
func projectRef(root string) string {
	dir, err := os.Open(root)
	if err != nil {
		return ""
	}
	defer dir.Close()
	found, err := anchors.Discover(context.Background(), dir)
	if err != nil {
		return ""
	}
	return string(found.Repo)
}

// ContextRefs are the 18 refs of row (b): 16 public, then 2 private.
func ContextRefs(project string) []any {
	if project == "" {
		project = "aq:git:repo:" + strings.Repeat("9", 64)
	}
	refs := []any{project, runRef(RunA)}
	for i := 1; i <= 14; i++ {
		refs = append(refs, fmt.Sprintf("aq:sorage:handoff:h%02d", i))
	}
	return append(refs, "aq:haepari:lock-request:canary", "aq%3Ahaepari%3Agrant%3Acanary")
}

func statusData(state string) map[string]any {
	data := map[string]any{
		"run_id": RunA, "session_id": SessionA, "kind": "diagnostic_status_read", "run_state": state, "run_type": "review",
		"scope": "workspace", "head_oid": nil, "head_state": "not_applicable", "base_oid": nil,
		"selected_roles": []any{"logic", "security"}, "role_path_total": 2, "role_path_completed": 1, "last_seq": 7,
		"diagnostic_only": true, "publication_status": nil, "run_ref": runRef(RunA),
		"reasons": []any{
			map[string]any{"code": "provider_login", "category": "readiness", "message": LocalOnlyCanary, "retryable": false, "artifact_uri": ".mulgae/runs/a/status.json"},
			map[string]any{"code": "provider_path", "category": "readiness", "message": "login canary /Users/canary/x", "retryable": false, "artifact_uri": nil},
		},
		"final_artifact_uri": ".mulgae/runs/a/final.json", "role_report_uris": []any{".mulgae/runs/a/roles/logic.md"},
		"publication_receipt": NativeReceipt, "provider": "aq:haepari:mutation-key:canary",
	}
	if state == "completed" {
		// Delivered committed status_read omits diagnostic_only.
		delete(data, "diagnostic_only")
		data["kind"] = "status_read"
		data["publication_status"], data["role_path_completed"], data["completed_at"] = "committed", 2, "2026-12-10T00:10:00Z"
	}
	return data
}

// StatusA is the status of run (a): running, or completed with ReceiptA.
func StatusA(state string) Response {
	revision := "status-" + state
	if state == "completed" {
		revision = ReceiptA
	}
	return Response{Stdout: Envelope("mulgae.run-status/v1", revision, statusData(state))}
}

func findingRows(page int) []any {
	if page == 2 {
		return []any{map[string]any{"id": "F004", "severity": "low", "role": "testing", "title": "Second page", "lifecycle": "open"}}
	}
	return []any{
		map[string]any{"id": "F001", "severity": "high", "role": "security", "title": "<img src=x onerror=alert(1)>",
			"lifecycle": "open", "confidence": "high", "detail_uri": ".mulgae/runs/b/findings/F001.json",
			"evidence": []any{map[string]any{"uri": ".mulgae/runs/b/evidence/1.json"}}, "evidence_resource_uri": "mulgae://runs/b/evidence"},
		map[string]any{"id": "F002", "severity": "medium", "role": "logic", "title": "see mulgae://runs/r_x/report", "lifecycle": "open"},
		map[string]any{"id": "F003", "severity": "low", "role": "logic", "title": "(MULGAE://runs/x)", "lifecycle": "open"},
	}
}

func findingsData(page int) map[string]any {
	rows := findingRows(page)
	return map[string]any{
		"kind": "findings_listed", "findings": rows, "returned_count": len(rows), "finding_count": 4, "minimum_severity": "low",
		"reasons": []any{
			map[string]any{"code": "provider_login", "category": "readiness", "message": LocalOnlyCanary, "retryable": false, "artifact_uri": ".mulgae/runs/b/findings.json"},
		},
	}
}

func inspectionData(project, run, session string) map[string]any {
	data := findingsData(1)
	for key, value := range map[string]any{
		"kind": "review_inspected", "run_id": run, "session_id": session, "review_id": "review-" + run[len(run)-1:], "run_state": "completed", "run_type": "composite",
		"scope": "stage", "publication_state": "committed", "ci_decision": "pass", "content_verdict": "pass",
		"coverage_status": "complete", "diagnostic_only": false, "head_oid": HeadOID, "head_state": "resolved", "parent_run_ref": runRef(RunA),
		"parent_run_id": RunA, "context_refs": ContextRefs(project), "publication_receipt": ReceiptB,
		"review_artifact_uri":      ".mulgae/runs/b/review.json",
		"requirement_content_uris": map[string]any{"REQ-1": ".mulgae/runs/b/requirements/1.json"},
		"composite_attempts": []any{map[string]any{"review_id": "review-b1", "attempt_id": "1", "availability": "available",
			"role": "security", "session_id": SessionB, "run_id": RunB, "publication_receipt": ReceiptB, "reused": false}},
		"role_reports": []any{map[string]any{"role": "security", "byte_length": 128, "sha256": ContentF001,
			"uri": ".mulgae/runs/b/roles/security.md"}},
		"requirements": map[string]any{"availability": "available", "evaluated_count": 1, "selected_count": 1, "next_cursor": nil,
			"items": []any{map[string]any{"requirement_id": "REQ-1", "owner_role": "security", "verdict": "met", "origin": "objective",
				"reason": "covered", "content_path": "requirements/items/001.json", "content_sha256": ContentF001, "content_byte_length": 64}}},
		"source_image": "mulgae://runs/x/source-image?path=/Users/canary",
	} {
		data[key] = value
	}
	return data
}

func runRows(project string) []any {
	return []any{
		map[string]any{"run_id": RunA, "session_id": SessionA, "kind": "diagnostic_status_read", "run_state": "running", "run_type": "review",
			"scope": "workspace", "head_oid": nil, "head_state": "not_applicable", "base_oid": nil,
			"last_seq": 7, "diagnostic_only": true, "publication_status": nil, "run_ref": runRef(RunA),
			"final_artifact_uri": ".mulgae/runs/a/final.json"},
		map[string]any{"run_id": RunB, "session_id": SessionB, "kind": "status_read", "run_state": "completed", "run_type": "composite",
			"publication_status": "committed", "diagnostic_only": false, "head_oid": HeadOID, "head_state": "resolved", "scope": "stage",
			"parent_run_ref": runRef(RunA), "parent_run_id": RunA, "context_refs": ContextRefs(project), "run_ref": runRef(RunB),
			"composite_attempts": []any{map[string]any{"attempt_id": "1"}}},
		map[string]any{"run_id": RunC, "session_id": SessionC, "kind": "diagnostic_status_read", "run_state": "pending", "diagnostic_only": true,
			"publication_status": nil, "run_ref": runRef(RunC), "scope": "workspace", "head_oid": nil, "head_state": "not_applicable"},
	}
}

func content(text string, offset, total int, next *int, mediaType string) map[string]any {
	var nextValue any
	if next != nil {
		nextValue = *next
	}
	return map[string]any{
		"run_id": RunB, "publication_receipt": ReceiptB, "media_type": mediaType, "encoding": "utf8",
		"offset": offset, "total_bytes": total, "returned_bytes": len(text), "next_offset": nextValue,
		"content_sha256": ContentF001, "content": text, "reasons": []any{},
	}
}

// ContentText holds every content canary in surrounding prose.
const ContentText = "Check /Users/canary/src/x.go and .mulgae/runs/a then mulgae://x or (mulgae://runs/x) and <Mulgae://y> " +
	"with aq:haepari:grant:canary before release. Header token: Bearer " + BearerCanary + " was logged."

// Scenario is the full scenario set for one project root (§3 scenarios 1-5).
// Negative documents come from Negative and are installed by the test.
func Scenario(projectRoot string) Project {
	project := projectRef(projectRoot)
	var ref any
	if project != "" {
		ref = project
	}
	page1Rev := digest("1")
	page2Rev := digest("2")
	page1 := map[string]any{
		"project_ref": ref, "project_binding": ProjectBinding, "revision": page1Rev, "next_cursor": RunsCursor, "omitted_count": 2, "runs": runRows(project),
		"reasons": []any{
			map[string]any{"code": "unreadable_run_omitted", "category": "artifact", "message": LocalOnlyCanary, "retryable": false, "artifact_uri": ".mulgae/runs/corrupt/status.json"},
		},
	}
	page2 := map[string]any{"project_ref": ref, "project_binding": ProjectBinding, "revision": page2Rev, "next_cursor": nil, "omitted_count": 0,
		"runs": []any{map[string]any{"kind": "status_read", "run_id": "r_0190f000-0000-7000-8000-0000000000d1", "run_state": "cancelled", "diagnostic_only": false}}, "reasons": []any{}}
	statusB := statusData("completed")
	statusB["run_id"], statusB["session_id"], statusB["run_ref"] = RunB, SessionB, runRef(RunB)
	statusB["run_type"], statusB["scope"], statusB["head_oid"], statusB["head_state"] = "composite", "stage", HeadOID, "resolved"
	receiptB := clirunner.ReadParams{RunID: RunB, PublicationReceipt: ReceiptB}
	findings := receiptB
	findings.Severity = "low"
	high := findings
	high.Severity = "high"
	second := findings
	second.Cursor = FindingsCursor
	receiptA := clirunner.ReadParams{RunID: RunA, PublicationReceipt: ReceiptA}
	findingsA := receiptA
	findingsA.Severity = "low"
	mismatch := clirunner.ReadParams{RunID: RunB, PublicationReceipt: ReceiptA}
	wrongBinding := clirunner.ReadParams{RunID: RunB, ProjectBinding: WrongBinding, PublicationReceipt: ReceiptB}
	finding := func(id string) clirunner.ReadParams {
		return clirunner.ReadParams{RunID: RunB, FindingID: id, PublicationReceipt: ReceiptB}
	}
	continuation := finding("F001")
	continuation.Offset, continuation.ContentSHA256 = 64, ContentF001
	next64 := 64
	responses := map[string]Response{
		Key("runs list", clirunner.ReadParams{}):                   {Stdout: Envelope("mulgae.runs-list/v1", page1Rev, page1, RunsCursor)},
		Key("runs list", clirunner.ReadParams{Cursor: RunsCursor}): {Stdout: Envelope("mulgae.runs-list/v1", page2Rev, page2, nil)},
		Key("status", clirunner.ReadParams{RunID: RunA}):           StatusA("running"),
		Key("status", clirunner.ReadParams{RunID: RunB}):           {Stdout: Envelope("mulgae.run-status/v1", ReceiptB, statusB)},
		Key("status", clirunner.ReadParams{RunID: RunC}): {Stdout: Envelope("mulgae.run-status/v1", digest("9"),
			map[string]any{"kind": "diagnostic_status_read", "run_id": RunC, "run_state": "failed", "diagnostic_only": true, "publication_status": nil, "reasons": []any{}})},
		Key("status", clirunner.ReadParams{RunID: RunConfig}):      ErrorResponse("configuration_rejected"),
		Key("status", clirunner.ReadParams{RunID: RunSecurity}):    ErrorResponse("security_rejected"),
		Key("status", clirunner.ReadParams{RunID: RunUnavailable}): ErrorResponse("artifact_unavailable"),
		Key("inspect", receiptB):                                   {Stdout: Envelope("mulgae.review-inspection/v1", ReceiptB, inspectionData(project, RunB, SessionB), InspectCursor)},
		Key("inspect", clirunner.ReadParams{RunID: RunB, PublicationReceipt: ReceiptB, Cursor: InspectCursor}): func() Response {
			page2 := inspectionData(project, RunB, SessionB)
			rows := findingRows(2)
			page2["findings"] = rows
			page2["returned_count"] = len(rows)
			return Response{Stdout: Envelope("mulgae.review-inspection/v1", ReceiptB, page2, nil)}
		}(),
		Key("inspect", clirunner.ReadParams{RunID: RunB, PublicationReceipt: ReceiptB, Cursor: FindingsCursor}): ErrorResponse("cursor_mismatch"),
		// Run (a) terminal reads, addressed by ReceiptA once it completes.
		Key("inspect", receiptA):   {Stdout: Envelope("mulgae.review-inspection/v1", ReceiptA, inspectionData(project, RunA, SessionA), nil)},
		Key("findings", findingsA): {Stdout: Envelope("mulgae.review-findings/v1", ReceiptA, findingsData(2), nil)},
		Key("findings", findings):  {Stdout: Envelope("mulgae.review-findings/v1", ReceiptB, findingsData(1), FindingsCursor)},
		Key("findings", second):    {Stdout: Envelope("mulgae.review-findings/v1", ReceiptB, findingsData(2), nil)},
		Key("findings", clirunner.ReadParams{RunID: RunB, PublicationReceipt: ReceiptB, Severity: "low", Cursor: InspectCursor}): ErrorResponse("cursor_mismatch"),
		Key("findings", high): {Stdout: Envelope("mulgae.review-findings/v1", ReceiptB,
			map[string]any{"kind": "findings_listed", "findings": findingRows(1)[:1], "returned_count": 1, "minimum_severity": "high", "reasons": []any{}}, nil)},
		Key("inspect", mismatch):     ErrorResponse("publication_receipt_mismatch"),
		Key("inspect", wrongBinding): ErrorResponse("project_binding_mismatch"),
		Key("read-finding", finding("F001")): {Stdout: Envelope("mulgae.finding-content/v1", ReceiptB,
			mergeContent(content(ContentText[:64], 0, len(ContentText), &next64, "application/json"), "finding_id", "F001"))},
		Key("read-finding", continuation): {Stdout: Envelope("mulgae.finding-content/v1", ReceiptB,
			mergeContent(content(ContentText[64:], 64, len(ContentText), nil, "application/json"), "finding_id", "F001"))},
		Key("read-finding", finding("F002")): {Stdout: Envelope("mulgae.finding-content/v1", ReceiptB,
			mergeContent(content(ContentText, 0, len(ContentText), nil, "application/json"), "finding_id", "F002"))},
		Key("read-report", clirunner.ReadParams{RunID: RunB, Role: "security", PublicationReceipt: ReceiptB}): {
			Stdout: Envelope("mulgae.report-content/v1", ReceiptB, mergeContent(content(ContentText, 0, len(ContentText), nil, "text/markdown"), "role", "security"))},
	}
	return Project{Responses: responses}
}

func mergeContent(data map[string]any, key, value string) map[string]any {
	data[key] = value
	return data
}

// Negative returns a scenario 6 runs list document that Gul must reject.
func Negative(kind string) Response {
	page := map[string]any{"omitted_count": 0, "runs": []any{}}
	switch kind {
	case "path-cursor":
		return Response{Stdout: Envelope("mulgae.runs-list/v1", "neg", page, "/Users/canary/cursor")}
	case "private-cursor":
		return Response{Stdout: Envelope("mulgae.runs-list/v1", "neg", page,
			EncodedCursor(map[string]any{"scope": map[string]any{"ref": "aq:haepari:grant:canary"}}))}
	case "number-cursor":
		return Response{Stdout: Envelope("mulgae.runs-list/v1", "neg", page, 7)}
	case "encoded-text-cursor":
		// The encoded form with a payload that is not JSON.
		return Response{Stdout: Envelope("mulgae.runs-list/v1", "neg", page,
			base64.RawURLEncoding.EncodeToString([]byte("aq:haepari:grant:canary /Users/canary/x"))+"."+strings.Repeat("ab", 32))}
	case "missing-omitted":
		return Response{Stdout: Envelope("mulgae.runs-list/v1", "neg", map[string]any{"runs": []any{}}, nil)}
	case "command-result":
		return Response{Exit: 7, Stdout: CommandResultV27("artifact")}
	case "empty-usage":
		return Response{Exit: 2}
	}
	panic("unknown negative " + kind)
}
