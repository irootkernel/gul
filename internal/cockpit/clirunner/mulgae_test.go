package clirunner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

var (
	fixtureMulgaeReceipt = "sha256:" + strings.Repeat("a1", 32)
	fixtureMulgaeDigest  = "sha256:" + strings.Repeat("b2", 32)
)

func mulgaeBody(id string) string {
	data := map[string]string{
		"runs list":    `{"runs":[],"omitted_count":0}`,
		"status":       fmt.Sprintf(`{"kind":"diagnostic_status_read","run_id":%q,"run_state":"running"}`, fixtureMulgaeRun),
		"inspect":      fmt.Sprintf(`{"kind":"review_inspected","run_id":%q,"run_state":"completed","findings":[]}`, fixtureMulgaeRun),
		"findings":     `{"kind":"findings_listed","findings":[],"returned_count":0}`,
		"read-finding": fmt.Sprintf(`{"content":"x","offset":0,"total_bytes":1,"returned_bytes":1,"next_offset":null,"media_type":"application/json","encoding":"utf8","content_sha256":%q,"reasons":[]}`, fixtureMulgaeDigest),
		"read-report":  fmt.Sprintf(`{"content":"x","offset":0,"total_bytes":1,"returned_bytes":1,"next_offset":null,"media_type":"text/markdown","encoding":"utf8","content_sha256":%q,"reasons":[]}`, fixtureMulgaeDigest),
	}[id]
	return fmt.Sprintf(`{"schema":%q,"tool_version":%q,"source":{"revision":%q},"data":%s}`,
		contracts.MulgaeReadBinding(id), fixtureVersion, fixtureMulgaeReceipt, data)
}

func mulgaeFixture(t *testing.T, reads, body string) (fixture, *Tool) {
	t.Helper()
	f := newFixture(t, domain.ToolMulgae, fixtureSpec{Handshake: mulgaeHandshake(reads), Body: body})
	return f, registerFixture(t, testRunner(), f)
}

func TestMulgaeAdmission(t *testing.T) {
	status := `{"command":"status","schema":"mulgae.run-status/v1","remote":true,"class":"read","target":"project"}`
	with := func(entry string) string { return "[" + entry + "," + mulgaeOtherReads + "]" }
	for name, handshake := range map[string]string{
		"missing read":       mulgaeHandshake("[" + mulgaeOtherReads + "]"),
		"repo target":        mulgaeHandshake(with(strings.Replace(status, `"project"`, `"repo"`, 1))),
		"missing target":     mulgaeHandshake(with(strings.Replace(status, `,"target":"project"`, "", 1))),
		"status remote":      mulgaeHandshake(with(strings.Replace(status, `"remote":true`, `"remote":false`, 1))),
		"status remote null": mulgaeHandshake(with(strings.Replace(status, `"remote":true,`, "", 1))),
		"foreign schema":     mulgaeHandshake(with(strings.Replace(status, "run-status/v1", "run-status/v2", 1))),
		"effectful read":     mulgaeHandshake(with(strings.Replace(status, `"class":"read"`, `"class":"read","effects":["provider-network"]`, 1))),
		"network flag":       mulgaeHandshake(with(strings.Replace(status, `"class":"read"`, `"class":"read","network_flags":["--refresh"]`, 1))),
		"unknown effect":     mulgaeHandshake(with(strings.Replace(status, `"class":"read"`, `"class":"read","local_effects":["review-store-read"]`, 1))),
		"content effects":    mulgaeHandshake(strings.Replace(mulgaeStatus, `"read-report","schema":"mulgae.report-content/v1","remote":false,"class":"read"`, `"read-report","schema":"mulgae.report-content/v1","remote":false,"class":"read_with_effect"`, 1)),
		"empty errors":       published(domain.ToolMulgae, mulgaeStatus, "[]"),
		"no read schemas":    `{"name":"mulgae","version":"v0.1.29"}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, domain.ToolMulgae, fixtureSpec{Handshake: handshake})
			if _, err := testRunner().Register(t.Context(), f.reg); !errors.Is(err, contracts.ErrIncompatible) {
				t.Fatalf("registered: %v", err)
			}
			if len(f.events(t, "read")) != 0 {
				t.Fatal("admission started a read")
			}
		})
	}
	// local_effects from the closed list (including delivered ["lock"]) and
	// the extra 7th "context" read are accepted; content reads stay local and
	// "context" stays outside Gul's read allowlist.
	cached := strings.Replace(mulgaeStatus, `"local_effects":["lock"]`, `"local_effects":["cache","lock"]`, 1)
	cached = strings.Replace(cached, `"read-finding","schema":"mulgae.finding-content/v1","remote":false`, `"read-finding","schema":"mulgae.finding-content/v1","remote":true`, 1)
	_, tool := mulgaeFixture(t, cached, mulgaeBody("status"))
	if len(tool.reads) != 6 {
		t.Fatalf("registered %d Mulgae reads, want 6", len(tool.reads))
	}
	for id, remote := range map[string]bool{"runs list": true, "status": true, "inspect": true, "findings": true, "read-finding": false, "read-report": false} {
		if read, ok := tool.reads[id]; !ok || read.registration.Remote != remote || read.registration.Schemas[0] != contracts.MulgaeReadBinding(id) {
			t.Fatalf("%s registration %+v", id, read.registration)
		}
	}
	if _, err := tool.Read(t.Context(), userRead("context", newTarget(t)), Snapshot{}); !errors.Is(err, ErrRead) {
		t.Fatalf("context read was not refused: %v", err)
	}
}

func TestMulgaeRuntimeRules(t *testing.T) {
	for name, change := range map[string]func(*domain.ToolRegistration){
		"PATH-less":        func(r *domain.ToolRegistration) { r.CLI.Environment = nil },
		"relative PATH":    func(r *domain.ToolRegistration) { r.CLI.Environment = map[string]string{"PATH": "bin:."} },
		"--contract probe": func(r *domain.ToolRegistration) { r.CLI.HandshakeArgv = []string{"version", "--contract", "--json"} },
		"read probe": func(r *domain.ToolRegistration) {
			r.CLI.HandshakeArgv = []string{"version", "--json", "--read-schemas"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, domain.ToolMulgae, fixtureSpec{Handshake: mulgaeHandshake(mulgaeStatus)})
			change(&f.reg)
			// The stored row still validates, so the settings record loads.
			if err := f.reg.Validate(); err != nil {
				t.Fatal(err)
			}
			_, err := testRunner().Register(t.Context(), f.reg)
			if !errors.Is(err, contracts.ErrIncompatible) || !errors.Is(err, domain.ErrInvalidTool) {
				t.Fatalf("runtime rule: %v", err)
			}
			if len(f.events(t, "handshake")) != 0 {
				t.Fatal("refused registration was probed")
			}
		})
	}
	// Sanho keeps its plain ErrInvalidTool.
	sanho := newFixture(t, domain.ToolSanho, fixtureSpec{})
	delete(sanho.reg.CLI.Environment, "PATH")
	if _, err := testRunner().Register(t.Context(), sanho.reg); !errors.Is(err, domain.ErrInvalidTool) || errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("Sanho PATH rule: %v", err)
	}
	// An empty PATH takes the host value; HAEPARI_HOME passes through and carriers never do.
	f := newFixture(t, domain.ToolMulgae, fixtureSpec{Handshake: mulgaeHandshake(mulgaeStatus), Body: mulgaeBody("status")})
	f.reg.CLI.Environment = map[string]string{"PATH": "", "HAEPARI_HOME": "/tmp/isolated-haepari"}
	r := testRunner()
	r.lookupEnv = func(key string) (string, bool) {
		value, ok := map[string]string{"PATH": "relative:/usr/bin:/bin", "HAEPARI_LOCK_GRANT": "inherited"}[key]
		return value, ok
	}
	tool := registerFixture(t, r, f)
	req := userRead("status", newTarget(t))
	req.Params.RunID = fixtureMulgaeRun
	if _, err := tool.Read(t.Context(), req, Snapshot{}); err != nil {
		t.Fatal(err)
	}
	for _, event := range append(f.events(t, "handshake"), f.events(t, "read")...) {
		if !slices.Contains(event.Env, "PATH=/usr/bin:/bin") || !slices.Contains(event.Env, "HAEPARI_HOME=/tmp/isolated-haepari") ||
			slices.ContainsFunc(event.Env, func(entry string) bool { return strings.HasPrefix(entry, "HAEPARI_LOCK_GRANT") }) {
			t.Fatalf("%s environment %v", event.Kind, event.Env)
		}
	}
}

func TestMulgaeArgvTable(t *testing.T) {
	target := newTarget(t)
	for _, tc := range []struct {
		id     string
		params ReadParams
		want   []string
	}{
		{"runs list", ReadParams{}, []string{"runs", "list", "--limit", "20"}},
		{"runs list", ReadParams{Limit: 100, Cursor: "v1.cGFnZS0y", ContextRef: "aq:sorage:handoff:h1"},
			[]string{"runs", "list", "--limit", "100", "--cursor", "v1.cGFnZS0y", "--context-ref", "aq:sorage:handoff:h1"}},
		{"status", ReadParams{RunID: fixtureMulgaeRun}, []string{"status", "--run", fixtureMulgaeRun}},
		{"inspect", ReadParams{RunID: fixtureMulgaeRun, PublicationReceipt: fixtureMulgaeReceipt},
			[]string{"inspect", "--run", fixtureMulgaeRun, "--expected-publication-receipt", fixtureMulgaeReceipt, "--severity", "low", "--limit", "100"}},
		{"inspect", ReadParams{RunID: fixtureMulgaeRun, ProjectBinding: fixtureMulgaeDigest, PublicationReceipt: fixtureMulgaeReceipt, Severity: "high",
			Limit: 5, Cursor: "c1", RequirementsLimit: 7, RequirementsCursor: "c2"},
			[]string{"inspect", "--run", fixtureMulgaeRun, "--expected-project-binding", fixtureMulgaeDigest, "--expected-publication-receipt", fixtureMulgaeReceipt,
				"--severity", "high", "--limit", "5", "--cursor", "c1", "--requirements-limit", "7", "--requirements-cursor", "c2"}},
		{"findings", ReadParams{RunID: fixtureMulgaeRun, PublicationReceipt: fixtureMulgaeReceipt, Severity: "low"},
			[]string{"findings", "--run", fixtureMulgaeRun, "--expected-publication-receipt", fixtureMulgaeReceipt, "--severity", "low", "--limit", "100"}},
		{"read-finding", ReadParams{RunID: fixtureMulgaeRun, FindingID: "F001", PublicationReceipt: fixtureMulgaeReceipt},
			[]string{"read-finding", "--run", fixtureMulgaeRun, "--finding", "F001", "--expected-publication-receipt", fixtureMulgaeReceipt}},
		{"read-finding", ReadParams{RunID: fixtureMulgaeRun, FindingID: "F001", ProjectBinding: fixtureMulgaeDigest, PublicationReceipt: fixtureMulgaeReceipt, Offset: 64, ContentSHA256: fixtureMulgaeDigest},
			[]string{"read-finding", "--run", fixtureMulgaeRun, "--finding", "F001", "--expected-project-binding", fixtureMulgaeDigest,
				"--expected-publication-receipt", fixtureMulgaeReceipt, "--offset", "64", "--expected-content-sha256", fixtureMulgaeDigest}},
		{"read-report", ReadParams{RunID: fixtureMulgaeRun, PublicationReceipt: fixtureMulgaeReceipt},
			[]string{"read-report", "--run", fixtureMulgaeRun, "--expected-publication-receipt", fixtureMulgaeReceipt}},
		{"read-report", ReadParams{RunID: fixtureMulgaeRun, Role: "security", PublicationReceipt: fixtureMulgaeReceipt},
			[]string{"read-report", "--run", fixtureMulgaeRun, "--role", "security", "--expected-publication-receipt", fixtureMulgaeReceipt}},
		{"read-report", ReadParams{RunID: fixtureMulgaeRun, Requirement: "REQ-1", PublicationReceipt: fixtureMulgaeReceipt},
			[]string{"read-report", "--run", fixtureMulgaeRun, "--requirement", "REQ-1", "--expected-publication-receipt", fixtureMulgaeReceipt}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			f, tool := mulgaeFixture(t, mulgaeStatus, mulgaeBody(tc.id))
			key, err := MulgaeKeyArgs(tc.id, tc.params)
			if err != nil {
				t.Fatal(err)
			}
			req := userRead(tc.id, target)
			req.Params = tc.params
			if _, err := tool.Read(t.Context(), req, Snapshot{}); err != nil {
				t.Fatal(err)
			}
			got := f.events(t, "read")[0].Argv
			want := append(slices.Clone(tc.want), "--output", "aquarium-json", "--project-root", target.Root)
			if !slices.Equal(got, want) {
				t.Fatalf("argv %q, want %q", got, want)
			}
			// The cache key is exactly the native argv without --output and the root.
			if key != strings.Join(tc.want, "\x00") {
				t.Fatalf("key %q, want %q", key, strings.Join(tc.want, "\x00"))
			}
		})
	}
}

func TestMulgaeFlagRefusals(t *testing.T) {
	f, tool := mulgaeFixture(t, mulgaeStatus, mulgaeBody("status"))
	target := newTarget(t)
	run, receipt, digest := fixtureMulgaeRun, fixtureMulgaeReceipt, fixtureMulgaeDigest
	zero := "sha256:" + strings.Repeat("0", 64)
	for name, tc := range map[string]struct {
		id     string
		params ReadParams
	}{
		"bad severity":            {"inspect", ReadParams{RunID: run, PublicationReceipt: receipt, Severity: "info"}},
		"findings severity":       {"findings", ReadParams{RunID: run, PublicationReceipt: receipt}},
		"negative limit":          {"runs list", ReadParams{Limit: -1}},
		"limit above 100":         {"runs list", ReadParams{Limit: 101}},
		"findings limit":          {"findings", ReadParams{RunID: run, PublicationReceipt: receipt, Severity: "low", Limit: 101}},
		"requirements limit":      {"inspect", ReadParams{RunID: run, PublicationReceipt: receipt, RequirementsLimit: 101}},
		"negative offset":         {"read-finding", ReadParams{RunID: run, FindingID: "F001", PublicationReceipt: receipt, Offset: -1}},
		"path cursor":             {"runs list", ReadParams{Cursor: "a/b"}},
		"private cursor":          {"runs list", ReadParams{Cursor: "aq:haepari:lock-request:canary"}},
		"long cursor":             {"runs list", ReadParams{Cursor: strings.Repeat("a", 4097)}},
		"unsafe requirements":     {"inspect", ReadParams{RunID: run, PublicationReceipt: receipt, RequirementsCursor: "/Users/canary"}},
		"bad digest":              {"inspect", ReadParams{RunID: run, PublicationReceipt: "sha256:abc"}},
		"zero digest":             {"inspect", ReadParams{RunID: run, PublicationReceipt: zero}},
		"zero binding":            {"findings", ReadParams{RunID: run, PublicationReceipt: receipt, Severity: "low", ProjectBinding: zero}},
		"bad content digest":      {"read-finding", ReadParams{RunID: run, FindingID: "F001", PublicationReceipt: receipt, ContentSHA256: "x"}},
		"incomplete continuation": {"read-finding", ReadParams{RunID: run, FindingID: "F001", PublicationReceipt: receipt, Offset: 10}},
		"role and requirement":    {"read-report", ReadParams{RunID: run, PublicationReceipt: receipt, Role: "logic", Requirement: "R1"}},
		"bad role":                {"read-report", ReadParams{RunID: run, PublicationReceipt: receipt, Role: "wizard"}},
		"bad finding":             {"read-finding", ReadParams{RunID: run, FindingID: "F1", PublicationReceipt: receipt}},
		"private context ref":     {"runs list", ReadParams{ContextRef: "aq:haepari:lock-request:canary"}},
		"invalid context ref":     {"runs list", ReadParams{ContextRef: "not-a-ref"}},
		"run on runs list":        {"runs list", ReadParams{RunID: run}},
		"bad run":                 {"status", ReadParams{RunID: "r1"}},
		"no run":                  {"status", ReadParams{}},
		"inspect receipt":         {"inspect", ReadParams{RunID: run}},
		"findings receipt":        {"findings", ReadParams{RunID: run, Severity: "low"}},
		"read-finding receipt":    {"read-finding", ReadParams{RunID: run, FindingID: "F001"}},
		"read-report receipt":     {"read-report", ReadParams{RunID: run}},
		"stray field":             {"status", ReadParams{RunID: run, Severity: "low"}},
		"stray podway field":      {"runs list", ReadParams{Archived: true}},
		"stray digest":            {"runs list", ReadParams{ContentSHA256: digest}},
	} {
		req := userRead(tc.id, target)
		req.Params = tc.params
		if _, err := tool.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrRead) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := MulgaeKeyArgs(tc.id, tc.params); !errors.Is(err, ErrRead) {
			t.Errorf("%s key: %v", name, err)
		}
	}
	if n := len(f.events(t, "read")); n != 0 {
		t.Fatalf("refused reads started %d processes", n)
	}
}

func TestMulgaeKeyArgs(t *testing.T) {
	base := ReadParams{RunID: fixtureMulgaeRun, PublicationReceipt: fixtureMulgaeReceipt}
	key := func(id string, p ReadParams) string {
		t.Helper()
		got, err := MulgaeKeyArgs(id, p)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if key("runs list", ReadParams{}) != key("runs list", ReadParams{Limit: 20}) {
		t.Fatal("runs list Limit 0 and 20 must share a key")
	}
	low := base
	low.Severity = "low"
	if key("inspect", base) != key("inspect", low) {
		t.Fatal("inspect empty and low severity must share a key")
	}
	seen := map[string]string{}
	for name, p := range map[string]ReadParams{
		"base": low, "severity": {RunID: base.RunID, PublicationReceipt: base.PublicationReceipt, Severity: "high"},
		"limit":       {RunID: base.RunID, PublicationReceipt: base.PublicationReceipt, Severity: "low", Limit: 50},
		"cursor":      {RunID: base.RunID, PublicationReceipt: base.PublicationReceipt, Severity: "low", Cursor: "c"},
		"binding":     {RunID: base.RunID, PublicationReceipt: base.PublicationReceipt, Severity: "low", ProjectBinding: fixtureMulgaeDigest},
		"receipt":     {RunID: base.RunID, PublicationReceipt: fixtureMulgaeDigest, Severity: "low"},
		"run":         {RunID: "r_0190f000-0000-7000-8000-00000000000b", PublicationReceipt: base.PublicationReceipt, Severity: "low"},
		"reqs":        {RunID: base.RunID, PublicationReceipt: base.PublicationReceipt, Severity: "low", RequirementsLimit: 5},
		"reqs cursor": {RunID: base.RunID, PublicationReceipt: base.PublicationReceipt, Severity: "low", RequirementsCursor: "c"},
	} {
		got := key("findings", p)
		if other, dup := seen[got]; dup {
			t.Fatalf("%s and %s share a key", name, other)
		}
		seen[got] = name
	}
	if key("findings", low) == key("inspect", low) {
		t.Fatal("reads share a key")
	}
	finding := func(id string, offset int, digest string) string {
		return key("read-finding", ReadParams{RunID: base.RunID, PublicationReceipt: base.PublicationReceipt, FindingID: id, Offset: offset, ContentSHA256: digest})
	}
	if finding("F001", 0, "") == finding("F002", 0, "") || finding("F001", 0, "") == finding("F001", 0, fixtureMulgaeDigest) ||
		finding("F001", 10, fixtureMulgaeDigest) == finding("F001", 20, fixtureMulgaeDigest) {
		t.Fatal("content selectors must give distinct keys")
	}
	if key("runs list", ReadParams{ContextRef: "aq:sorage:handoff:a"}) == key("runs list", ReadParams{ContextRef: "aq:sorage:handoff:b"}) {
		t.Fatal("context refs must give distinct keys")
	}
}

func TestMulgaePurposes(t *testing.T) {
	f, tool := mulgaeFixture(t, mulgaeStatus, mulgaeBody("inspect"))
	target := newTarget(t)
	allow := func(context.Context) bool { return true }
	receipt := ReadParams{RunID: fixtureMulgaeRun, PublicationReceipt: fixtureMulgaeReceipt}
	for name, tc := range map[string]struct {
		req  Request
		want error
	}{
		"terminal read-finding": {Request{ReadID: "read-finding", Purpose: PurposeTerminal, Authorize: allow,
			Params: ReadParams{RunID: fixtureMulgaeRun, FindingID: "F001", PublicationReceipt: fixtureMulgaeReceipt}}, ErrPurpose},
		"terminal read-report": {Request{ReadID: "read-report", Purpose: PurposeTerminal, Authorize: allow, Params: receipt}, ErrPurpose},
		"terminal status":      {Request{ReadID: "status", Purpose: PurposeTerminal, Authorize: allow, Params: ReadParams{RunID: fixtureMulgaeRun}}, ErrPurpose},
		"terminal remote":      {Request{ReadID: "inspect", Purpose: PurposeTerminal, Authorize: allow, Remote: true, Params: receipt}, ErrPurpose},
		"terminal undemanded":  {Request{ReadID: "inspect", Purpose: PurposeTerminal, Params: receipt}, ErrDemand},
		"poll undemanded":      {Request{ReadID: "status", Purpose: PurposePoll, Params: ReadParams{RunID: fixtureMulgaeRun}}, ErrDemand},
		"poll denied":          {Request{ReadID: "runs list", Purpose: PurposePoll, Authorize: func(context.Context) bool { return false }}, ErrDemand},
		"poll inspect":         {Request{ReadID: "inspect", Purpose: PurposePoll, Authorize: allow, Params: receipt}, ErrPurpose},
		"marker":               {Request{ReadID: "status", Purpose: PurposeMarker, Authorize: allow, Params: ReadParams{RunID: fixtureMulgaeRun}}, ErrPurpose},
	} {
		tc.req.Target = target
		if _, err := tool.Read(t.Context(), tc.req, Snapshot{}); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if n := len(f.events(t, "read")); n != 0 {
		t.Fatalf("refused purposes started %d processes", n)
	}
	terminal := Request{ReadID: "inspect", Purpose: PurposeTerminal, Authorize: allow, Params: receipt, Target: target}
	if _, err := tool.Read(t.Context(), terminal, Snapshot{}); err != nil {
		t.Fatalf("terminal inspect: %v", err)
	}
	if MulgaeFloor("status") != 10*time.Second || MulgaeFloor("runs list") != 30*time.Second || MulgaeFloor("inspect") != 0 {
		t.Fatal("cadence floors")
	}
	if !errors.Is(&CadenceError{RetryAfter: time.Second}, ErrCadence) || !errors.Is(ErrScopeChanged, serviceclient.ErrUnavailable) {
		t.Fatal("sentinels")
	}
}
