//go:build unix

package clirunner

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const panelPin = "sha256:59ac63a58840bf78726d8c4b5e33318344a06b2ed09bdea00e275e797a8a90af"

func panelProfile(t *testing.T) map[string]any {
	t.Helper()
	reads := podwayDeclarations(t)
	var rows []map[string]any
	for _, read := range reads {
		if read.Command == "archive list" {
			read.Command, read.Schema = "archive list --limit", contracts.PodwayArchiveListV3
		}
		variants := []map[string]any{{"schema": read.Schema, "selector_value": nil}}
		if read.Command == "observe" {
			variants = []map[string]any{
				{"schema": "podway.observation-result/v7", "selector_value": 1},
				{"schema": read.Schema, "selector_value": 2},
			}
		}
		rows = append(rows, map[string]any{"route": *read.Route, "command": read.Command,
			"target": *read.Target, "remote": *read.Remote, "local_effects": []string{"lock"},
			"selector": "contract_generation", "variants": variants})
	}
	return map[string]any{
		"schema": "podway.read-profile-result/v1", "product": "podway", "version": "v0.2.19",
		"contract_manifest_schema": "podway.contract-manifest/v2", "contract_manifest_digest": panelPin,
		"default_contract_generation": 3,
		"envelopes":                   map[string]string{"success": "podway.output/v4", "error": "podway.error/v2"},
		"read_schemas":                rows,
		"errors": []map[string]any{
			{"code": "REQUEST_INVALID", "exit_code": 2, "action_class": "fix_request", "retryable": false},
			{"code": "FUTURE_CODE", "exit_code": 6, "action_class": "future_class", "retryable": true},
			{"code": "WORKSPACE_BUSY", "exit_code": 4, "action_class": "retry", "retryable": true},
		},
	}
}

func wrapPanelProfile(t *testing.T, profile map[string]any) string {
	t.Helper()
	return fmt.Sprintf(`{"schema":"podway.output/v4","command":"version","generated_at":"2026-12-07T13:31:02Z","request_id":"554dc15a-a85e-4370-9e21-6adf2ef0bfdc","warnings":[],"result":%s}`, jsonValue(t, profile))
}

func TestPodwayPanelProbeAndArchiveArgv(t *testing.T) {
	t.Setenv("PODWAY_PROBE_SECRET", "not-declared")
	const page = `{"schema":"podway.output/v4","command":"session.archive_list","workspace":{"uuid":"w","latest_workspace_sequence":2},"generated_at":"now","result":{"schema":"podway.session-archive-list-result/v3","total":3,"truncated":true,"next_page_token":"native-token","sessions":[{}]}}`
	f := newFixture(t, domain.ToolPodway, fixtureSpec{
		Handshake: fixturePodwayIdentity("v0.2.19", panelPin),
		Profile:   fixtureReply{Body: wrapPanelProfile(t, panelProfile(t))}, Body: page,
	})
	f.reg.Pin.Value = panelPin
	f.reg.CLI.Environment = map[string]string{"HOME": f.dir}
	tool := registerFixture(t, testRunner(), f)
	events := f.events(t, "handshake")
	if len(events) != 2 || !slices.Equal(events[0].Argv, []string{"version", "--json", "--identity"}) ||
		!slices.Equal(events[1].Argv, []string{"version", "--json", "--read-schemas"}) ||
		events[0].Dir != "/" || events[1].Dir != "/" || !slices.Equal(events[0].Env, []string{"HOME=" + f.dir}) ||
		!slices.Equal(events[0].Env, events[1].Env) {
		t.Fatalf("wrong probes: %+v", events)
	}
	if len(tool.reads) != 12 || tool.reads["history item"].registration.Remote {
		t.Fatalf("wrong PANEL read set: %+v", tool.reads)
	}
	req := userRead("archive list", newGitTarget(t))
	for _, params := range []ReadParams{{}, {Limit: 1, Cursor: "native-token"}} {
		req.Params = params
		res, err := tool.Read(t.Context(), req, Snapshot{})
		if err != nil || res.Read.Metadata().Schema != contracts.PodwayArchiveListV3 {
			t.Fatalf("archive read: %+v, %v", res.Read.Metadata(), err)
		}
	}
	events = f.events(t, "read")
	for i, want := range [][]string{{"--limit", "32"}, {"--limit", "1", "--page-token", "native-token"}} {
		argv := append([]string{"--contract-generation", "2", "archive", "list"}, want...)
		argv = append(argv, "--json", "--worktree", req.Target.Root)
		if !slices.Equal(events[i].Argv, argv) {
			t.Fatalf("page %d argv: %q", i, events[i].Argv)
		}
	}
	req.Params = ReadParams{Limit: 65}
	if _, err := tool.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrRead) {
		t.Fatalf("accepted oversized archive page: %v", err)
	}
	legacy := newFixture(t, domain.ToolPodway, fixtureSpec{})
	if _, err := registerFixture(t, testRunner(), legacy).Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrRead) {
		t.Fatalf("legacy accepted paging: %v", err)
	}
}

func TestPodwayPanelProbeFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(map[string]any, []map[string]any)
		raw    func(string) string
		exit   int
	}{
		{name: "malformed JSON", raw: func(string) string { return "{" }},
		{name: "wrong envelope", raw: func(raw string) string { return strings.Replace(raw, `"command":"version"`, `"command":"status"`, 1) }},
		{name: "profile failure", exit: 2},
		{name: "different digest", change: func(p map[string]any, _ []map[string]any) { p["contract_manifest_digest"] = podwayPin }},
		{name: "different version", change: func(p map[string]any, _ []map[string]any) { p["version"] = "0.2.19" }},
		{name: "missing errors", change: func(p map[string]any, _ []map[string]any) { delete(p, "errors") }},
		{name: "empty errors", change: func(p map[string]any, _ []map[string]any) { p["errors"] = []any{} }},
		{name: "wrong retry policy", change: func(p map[string]any, _ []map[string]any) { p["errors"].([]map[string]any)[0]["retryable"] = true }},
		{name: "duplicate errors", change: func(p map[string]any, _ []map[string]any) {
			p["errors"] = append(p["errors"].([]map[string]any), p["errors"].([]map[string]any)[0])
		}},
		{name: "zero generation", change: func(p map[string]any, _ []map[string]any) { p["default_contract_generation"] = 0 }},
		{name: "empty reads", change: func(p map[string]any, _ []map[string]any) { p["read_schemas"] = []any{} }},
		{name: "missing required read", change: func(p map[string]any, r []map[string]any) { p["read_schemas"] = r[1:] }},
		{name: "duplicate pair", change: func(p map[string]any, r []map[string]any) { p["read_schemas"] = append(r, r[0]) }},
		{name: "bare schema", change: func(_ map[string]any, r []map[string]any) {
			r[0]["schema"] = "podway.scoped-compact-status-result/v1"
			delete(r[0], "variants")
		}},
		{name: "missing route", change: func(_ map[string]any, r []map[string]any) { delete(r[0], "route") }},
		{name: "missing target", change: func(_ map[string]any, r []map[string]any) { delete(r[0], "target") }},
		{name: "wrong target", change: func(_ map[string]any, r []map[string]any) { r[0]["target"] = "none" }},
		{name: "wrong selector with null variant", change: func(_ map[string]any, r []map[string]any) { r[0]["selector"] = "other" }},
		{name: "wrong generation for observe", change: func(_ map[string]any, r []map[string]any) { r[1]["variants"] = r[1]["variants"].([]map[string]any)[:1] }},
		{name: "flagless archive only", change: func(_ map[string]any, r []map[string]any) { r[10]["command"] = "archive list" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := panelProfile(t)
			if tc.change != nil {
				tc.change(profile, profile["read_schemas"].([]map[string]any))
			}
			raw := wrapPanelProfile(t, profile)
			if tc.raw != nil {
				raw = tc.raw(raw)
			}
			f := newFixture(t, domain.ToolPodway, fixtureSpec{
				Handshake: fixturePodwayIdentity("v0.2.19", panelPin), Profile: fixtureReply{Body: raw, Exit: tc.exit},
			})
			tool, err := testRunner().Register(t.Context(), f.reg)
			var candidate *contracts.PodwayPinMismatch
			if tool != nil || !errors.Is(err, contracts.ErrIncompatible) || errors.As(err, &candidate) ||
				len(f.events(t, "handshake")) != 2 || len(f.events(t, "read")) != 0 {
				t.Fatalf("malformed PANEL profile did not fail closed: %v, %v", tool, err)
			}
		})
	}
}

func TestVerifiedPodwayPinMismatch(t *testing.T) {
	for _, digest := range []string{podwayPin, panelPin} {
		t.Run(digest[:14], func(t *testing.T) {
			f := newFixture(t, domain.ToolPodway, fixtureSpec{
				Handshake: fixturePodwayIdentity("v0.2.19", digest),
				Profile:   fixtureReply{Body: wrapPanelProfile(t, panelProfile(t))},
			})
			f.reg.Pin.Value = strings.Repeat("a", 64)
			tool, err := testRunner().Register(t.Context(), f.reg)
			var mismatch *contracts.PodwayPinMismatch
			count := 1
			if digest == panelPin {
				count = 2
			}
			if tool != nil || !errors.As(err, &mismatch) || mismatch.ObservedDigest != digest || len(f.events(t, "handshake")) != count {
				t.Fatalf("pin mismatch: tool=%v error=%v events=%+v", tool, err, f.events(t, "handshake"))
			}
		})
	}
}

func TestPodwayBareIdentityStopsBeforeSecondProbe(t *testing.T) {
	f := newFixture(t, domain.ToolPodway, fixtureSpec{Handshake: fmt.Sprintf(`{"name":"podway","version":"v0.2.19","contract_manifest_digest":%q}`, podwayPin)})
	_, err := testRunner().Register(t.Context(), f.reg)
	if !errors.Is(err, contracts.ErrIncompatible) || len(f.events(t, "handshake")) != 1 {
		t.Fatalf("bare identity: %v, %+v", err, f.events(t, "handshake"))
	}
}

func TestPodwayPublishedErrorsUseThreeWayExitMatch(t *testing.T) {
	f := newFixture(t, domain.ToolPodway, fixtureSpec{
		Handshake: fixturePodwayIdentity("v0.2.19", panelPin),
		Profile:   fixtureReply{Body: wrapPanelProfile(t, panelProfile(t))},
	})
	f.reg.Pin.Value = panelPin
	reg := registerFixture(t, testRunner(), f).reads["archive list"].registration
	for _, tc := range []struct {
		code, body, want string
		exit             int
	}{
		{"REQUEST_INVALID", `,"exit_code":2`, "REQUEST_INVALID", 2},
		{"REQUEST_INVALID", `,"exit_code":2`, "UNKNOWN_TOOL_ERROR", 5},
		{"REQUEST_INVALID", `,"exit_code":5`, "UNKNOWN_TOOL_ERROR", 5},
		{"REQUEST_INVALID", "", "UNKNOWN_TOOL_ERROR", 2},
		{"FUTURE_CODE", `,"exit_code":6`, "UNKNOWN_TOOL_ERROR", 6},
	} {
		body := fmt.Sprintf(`{"schema":"podway.error/v2","code":%q,"retryable":true%s}`, tc.code, tc.body)
		out, err := contracts.DecodeRead(reg, contracts.ReadInput{Body: []byte(body), ExitCode: &tc.exit})
		failure, failed := out.Failure()
		if err != nil || !failed || failure.Code != tc.want || failure.Retryable {
			t.Fatalf("%s (exit=%d): %+v, %v", body, tc.exit, failure, err)
		}
	}
	if !slices.Equal(reg.Schemas, []string{contracts.PodwayArchiveListV3}) {
		t.Fatal("archive schema was not pinned")
	}
}

func TestPodwayPanelBusyRetriesDespiteNativeRetryableFalse(t *testing.T) {
	f := newFixture(t, domain.ToolPodway, fixtureSpec{
		Handshake: fixturePodwayIdentity("v0.2.19", panelPin),
		Profile:   fixtureReply{Body: wrapPanelProfile(t, panelProfile(t))},
		Scripted: []fixtureReply{
			{Body: `{"schema":"podway.error/v2","code":"WORKSPACE_BUSY","exit_code":4,"retryable":false}`, Exit: 4},
			{Body: compactPodwayStatus},
		},
	})
	f.reg.Pin.Value = panelPin
	tool := registerFixture(t, testRunner(), f)
	result, err := tool.Read(t.Context(), userRead("status --compact", newGitTarget(t)), Snapshot{})
	reads := f.events(t, "read")
	if err != nil || !result.Read.HasData() || len(reads) != 2 || !slices.Equal(reads[0].Argv, reads[1].Argv) {
		t.Fatalf("PANEL busy did not retry the same read: err=%v data=%s calls=%+v", err, result.Snapshot.Data, reads)
	}
}
