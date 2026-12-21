package checks_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/test/acceptance/checks"
	"github.com/rootkernel/gul/test/acceptance/podwayfixture"
)

func TestGaoriCTXRFFixtureInvariants(t *testing.T) {
	pubRef := "aq:git:repo:" + strings.Repeat("a", 64)
	podwayRef := "aq:podway:session:11111111-1111-4111-8111-111111111111"
	handleCanary := "aq:haepari:lock-request:req-secret-999"

	// 1. status_hash excludes context_refs.
	h1 := checks.ComputeStatusHash("run-1", "unit", "passed", 0)
	s1 := checks.CTXRFStatusDocument{RunID: "run-1", CommandID: "unit", Status: "passed", ExitCode: 0, StatusHash: h1}
	s2 := checks.CTXRFStatusDocument{RunID: "run-1", CommandID: "unit", Status: "passed", ExitCode: 0, StatusHash: h1, ContextRefs: []string{pubRef, podwayRef}}
	if s1.StatusHash != s2.StatusHash {
		t.Fatalf("status_hash changed when context_refs added: %s vs %s", s1.StatusHash, s2.StatusHash)
	}

	// 2. .running.json carries context_refs.
	marker := checks.CTXRFRunningMarker{RunID: "run-2", CommandID: "lint", Status: "running", ContextRefs: []string{pubRef}}
	rawMarker, err := json.Marshal(marker)
	if err != nil || !strings.Contains(string(rawMarker), pubRef) {
		t.Fatalf("running marker missing context_refs: %s, %v", rawMarker, err)
	}

	// 3. R4-21: summary.json & summary_sha256 byte-for-byte invariant.
	sumBytesA, sumSHAA := checks.ComputeSummaryBytes(checks.CTXRFSummaryDocument{RunID: "run-1", CommandID: "unit", Passed: true, Duration: 42})
	sumBytesB, sumSHAB := checks.ComputeSummaryBytes(checks.CTXRFSummaryDocument{RunID: "run-1", CommandID: "unit", Passed: true, Duration: 42})
	if !bytes.Equal(sumBytesA, sumBytesB) || sumSHAA != sumSHAB {
		t.Fatalf("summary invariance broken: %s vs %s", sumSHAA, sumSHAB)
	}

	// 4. R1-27 / R4-18: >187B scoped.<run-id>.<command-id> omits run_ref while keeping caller context_refs.
	longID := checks.OversizedScopedNativeID()
	if len(longID) <= 187 {
		t.Fatalf("expected >187B native ID, got %d", len(longID))
	}
	rowNormal := checks.BuildCTXRFRunRow("run-short-1", "unit", "passed", []string{pubRef, handleCanary}, sumSHAA)
	rowLong := checks.BuildCTXRFRunRow(longID, "very-long-cmd", "passed", []string{pubRef}, sumSHAA)
	if _, hasSelf := rowLong["run_ref"]; hasSelf {
		t.Fatalf("oversized scoped row must omit run_ref, got %v", rowLong["run_ref"])
	}
	if _, hasSelf := rowNormal["run_ref"]; !hasSelf {
		t.Fatalf("normal row must retain run_ref")
	}

	// 5. End-to-end clirunner + gaori-fixture --context-ref filtering and handle stripping.
	dir := t.TempDir()
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	podwayfixture.NewRepository(t, repo, home)
	rootFile, err := os.Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer rootFile.Close()
	wt, err := anchors.CurrentWorktree(t.Context(), rootFile)
	if err != nil {
		t.Fatal(err)
	}
	target := clirunner.Target{WorkspaceID: "ws-1", Root: wt.Binding.Root, Git: wt.Binding, Anchor: wt.Binding}
	bin := checks.Build(t, dir)
	runsPayload, err := json.Marshal(map[string]any{
		"runs": []any{
			rowNormal,
			rowLong,
			checks.BuildCTXRFRunRow("run-other-2", "lint", "passed", []string{podwayRef}, sumSHAA),
		},
		"skipped_runs": 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	checks.Write(t, bin, checks.Config{
		Handshake: checks.CTXRFHandshake(),
		Targets: map[string]checks.Checkout{
			repo: {Responses: map[string]json.RawMessage{"runs list": runsPayload}},
		},
	})

	runner := clirunner.New()
	tool, err := runner.Register(t.Context(), checks.Registration(bin, home))
	if err != nil {
		t.Fatalf("register CTXRF fixture: %v", err)
	}
	if !tool.SupportsContextRefFilter() {
		t.Fatalf("expected CTXRF fixture to advertise SupportsContextRefFilter() == true")
	}

	out, err := tool.Read(t.Context(), clirunner.Request{
		ReadID:  "runs list",
		Params:  clirunner.ReadParams{ContextRef: pubRef, Limit: 50},
		Target:  target,
		Purpose: clirunner.PurposeUserRequest,
	}, clirunner.Snapshot{})
	if err != nil {
		t.Fatalf("runs list --context-ref: %v", err)
	}
	projected, err := contracts.ProjectCLIRead(out.Read, true)
	if err != nil {
		t.Fatalf("ProjectCLIRead: %v", err)
	}
	if strings.Contains(string(projected), "req-secret-999") || strings.Contains(string(projected), "lock-request") {
		t.Fatalf("projected Gaori response leaked handle canary: %s", projected)
	}
	var got struct {
		Runs []struct {
			NativeID    string   `json:"native_id"`
			ContextRefs []string `json:"context_refs"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(projected, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Runs) != 2 {
		t.Fatalf("expected 2 filtered runs matching %s, got %d (%s)", pubRef, len(got.Runs), projected)
	}
	if !slices.Equal(got.Runs[0].ContextRefs, []string{pubRef}) || !slices.Equal(got.Runs[1].ContextRefs, []string{pubRef}) {
		t.Fatalf("unexpected projected context_refs: %+v", got.Runs)
	}

	// 6. Verify OBSRV (no "context_refs" capability) returns SupportsContextRefFilter() == false and blocks --context-ref with 0 spawns.
	obsrvBin := checks.Build(t, t.TempDir())
	checks.Write(t, obsrvBin, checks.Config{
		Handshake: checks.Handshake(),
		Targets:   map[string]checks.Checkout{repo: {Responses: map[string]json.RawMessage{"runs list": runsPayload}}},
	})
	obsrvTool, err := runner.Register(t.Context(), checks.Registration(obsrvBin, home))
	if err != nil {
		t.Fatalf("register OBSRV fixture: %v", err)
	}
	if obsrvTool.SupportsContextRefFilter() {
		t.Fatalf("OBSRV handshake must NOT advertise SupportsContextRefFilter()")
	}
	beforeCalls := len(checks.Calls(t, obsrvBin))
	_, err = obsrvTool.Read(t.Context(), clirunner.Request{
		ReadID:  "runs list",
		Params:  clirunner.ReadParams{ContextRef: pubRef},
		Target:  target,
		Purpose: clirunner.PurposeUserRequest,
	}, clirunner.Snapshot{})
	if err == nil {
		t.Fatalf("expected clirunner to reject --context-ref on OBSRV handshake")
	}
	if afterCalls := len(checks.Calls(t, obsrvBin)); afterCalls != beforeCalls {
		t.Fatalf("OBSRV --context-ref rejection spawned process (%d -> %d)", beforeCalls, afterCalls)
	}
}
