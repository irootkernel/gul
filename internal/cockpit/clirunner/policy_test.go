//go:build unix

package clirunner

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const listReads = `[{"command":"runs list","schema":"gaori.runs-list/v1","remote":true,"local_effects":["cache","lock"],"network_flags":["--refresh"]}]`
const mulgaeOtherReads = `{"command":"runs list","schema":"mulgae.runs/v1","remote":false},
	{"command":"inspect","schema":"mulgae.review-run-inspection/v2","remote":false},
	{"command":"findings","schema":"mulgae.review-findings/v2","remote":false}`
const mulgaeStatus = `[{"command":"status","schema":"mulgae.run-status/v1","remote":true},` + mulgaeOtherReads + `]`
const usageReads = `[{"command":"","schema":"gaebokchi.usage-snapshot/v1","remote":true}]`

func TestHandshakeArgvUsesOnlyToolAllowlist(t *testing.T) {
	standard := []string{"version", "--json"}
	contract := []string{"version", "--contract", "--json"}
	identity := []string{"version", "--json", "--identity"}
	for _, id := range []domain.ToolID{domain.ToolPodway, domain.ToolSanho, domain.ToolGaori, domain.ToolMulgae, domain.ToolGaebokchi} {
		t.Run(string(id), func(t *testing.T) {
			approved := [][]string{standard, contract}
			foreign := [][]string{identity}
			if id == domain.ToolPodway {
				approved, foreign = [][]string{identity}, [][]string{standard, contract}
			}
			for _, argv := range approved {
				spec := fixtureSpec{HandshakeArgv: argv}
				switch id {
				case domain.ToolGaori:
					spec.Handshake = published(id, listReads, "[]")
				case domain.ToolMulgae:
					spec.Handshake = published(id, mulgaeStatus, "[]")
				}
				f := newFixture(t, id, spec)
				registerFixture(t, testRunner(), f)
				if events := f.events(t, "handshake"); len(events) != 1 || !slices.Equal(events[0].Argv, argv) || events[0].Dir != "/" {
					t.Fatalf("approved argv %q, events %+v", argv, events)
				}
			}
			rejected := append(foreign,
				[]string{"run", "--json"},
				[]string{"version", "--json", "--config", "/tmp/config"},
				[]string{"version", "--json", "--repo=/tmp/worktree"},
				[]string{"version", "--json", "-C/tmp/worktree"},
				[]string{"version", "--json", "--contract"},
			)
			for _, argv := range rejected {
				f := newFixture(t, id, fixtureSpec{HandshakeArgv: argv, Handshake: published(id, "[]", "[]")})
				if _, err := testRunner().Register(t.Context(), f.reg); !errors.Is(err, domain.ErrInvalidTool) {
					t.Fatalf("expected invalid registration for %q, got %v", argv, err)
				}
				if len(f.events(t, "handshake")) != 0 || len(f.events(t, "read")) != 0 {
					t.Fatalf("rejected argv reached a subprocess: %q", argv)
				}
			}
		})
	}
}

func TestDeclaredEnvironmentAndAbsoluteExecutable(t *testing.T) {
	t.Setenv("SECRET", "secret")
	t.Setenv("AQUARIUM_CONTEXT", "aq:gaori:run:private")
	t.Setenv("EMPTY", "")
	t.Setenv("HOST_VALUE", "host")
	t.Setenv("LITERAL", "from host")
	r := New()
	f := newFixture(t, domain.ToolGaori, fixtureSpec{
		Handshake: published(domain.ToolGaori, listReads, "[]"),
		Body:      aquariumSuccess("gaori.runs-list/v1"),
	})
	f.reg.CLI.Environment = map[string]string{
		"EMPTY": "", "HOST_VALUE": "", "LITERAL": "declared", "MISSING_GUL_FIXTURE": "",
	}
	tool := registerFixture(t, r, f)
	f.reg.CLI.Environment["LITERAL"] = "changed after registration"
	f.reg.Locator.Path = "should-not-be-used"
	if _, err := tool.Read(t.Context(), userRead("runs list", newTarget(t)), Snapshot{}); err != nil {
		t.Fatal(err)
	}
	for _, event := range append(f.events(t, "handshake"), f.events(t, "read")...) {
		if want := []string{"EMPTY=", "HOST_VALUE=host", "LITERAL=declared"}; !slices.Equal(event.Env, want) {
			t.Fatalf("%s environment %v, want %v", event.Kind, event.Env, want)
		}
	}
	if env := commandEnvironment(nil, os.LookupEnv); env == nil || len(env) != 0 {
		t.Fatalf("empty environment %#v", env)
	}
	before := len(f.events(t, "handshake"))
	if _, err := r.Register(t.Context(), f.reg); !errors.Is(err, domain.ErrInvalidTool) ||
		len(f.events(t, "handshake")) != before {
		t.Fatalf("relative executable reached exec: %v", err)
	}

	f.reg.Locator.Path = filepath.Join(f.dir, fixtureName)
	f.reg.CLI.Environment = nil
	registerFixture(t, r, f)
	events := f.events(t, "handshake")
	if len(events) != before+1 || len(events[before].Env) != 0 {
		t.Fatalf("empty subprocess environment: %+v", events)
	}
}

func TestSanhoSelectorPassthrough(t *testing.T) {
	f := newFixture(t, domain.ToolSanho, fixtureSpec{HandshakeArgv: []string{"version", "--contract", "--json"}})
	r := testRunner()
	f.reg.CLI.Environment["SANHO_HOME"] = ""
	for _, tc := range []struct {
		value   string
		present bool
	}{
		{"relative", true}, {"", true}, {"", false}, {f.dir + "/../bad", true},
	} {
		r.lookupEnv = func(key string) (string, bool) { return tc.value, tc.present }
		if _, err := r.Register(t.Context(), f.reg); !errors.Is(err, domain.ErrInvalidTool) {
			t.Fatalf("accepted invalid SANHO_HOME %q: %v", tc.value, err)
		}
	}
	if got := len(f.events(t, "handshake")); got != 0 {
		t.Fatalf("invalid selectors launched %d handshakes", got)
	}
	r.lookupEnv = func(key string) (string, bool) {
		if key == "SANHO_HOME" {
			return f.dir, true
		}
		if key == "PATH" {
			return "/tool-path", true
		}
		return "", false
	}
	registerFixture(t, r, f)
	event := f.events(t, "handshake")[0]
	if want := []string{"GIT_OPTIONAL_LOCKS=0", "PATH=/tool-path", "SANHO_HOME=" + f.dir}; !slices.Equal(event.Env, want) ||
		!slices.Equal(event.Argv, f.reg.CLI.HandshakeArgv) || f.reg.CLI.Environment["SANHO_HOME"] != "" {
		t.Fatalf("selector/argv: %+v, registration: %+v", event, f.reg.CLI)
	}
	f.reg.CLI.HandshakeArgv = append(f.reg.CLI.HandshakeArgv, "--worktree=/tmp")
	if _, err := r.Register(t.Context(), f.reg); !errors.Is(err, domain.ErrInvalidTool) {
		t.Fatalf("target-bearing handshake: %v", err)
	}
}

func TestTargetFlagsScopeAndCanonicalRoots(t *testing.T) {
	r := testRunner()
	target := newTarget(t)
	alias := filepath.Join(scratchDir(t), "alias")
	if err := os.Symlink(target.Root, alias); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(target.Root, "file")
	writeTestFile(t, file, nil)
	for _, tc := range []struct {
		id     domain.ToolID
		spec   fixtureSpec
		req    Request
		prefix []string
	}{
		{domain.ToolPodway, fixtureSpec{Body: `{"schema":"podway.output/v4","workspace":{"uuid":"u","latest_workspace_sequence":1},"generated_at":"now","result":{"schema":"podway.scoped-compact-status-result/v1"}}`},
			userRead("status --compact", newPodwayTarget(t)), []string{"--contract-generation", "2", "status", "--compact", "--json", "--worktree"}},
		{domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, "[]"), Body: aquariumSuccess("gaori.runs-list/v1")},
			userRead("runs list", target), []string{"runs", "list", "--json", "--repo"}},
		{domain.ToolMulgae, fixtureSpec{Handshake: published(domain.ToolMulgae, mulgaeStatus, "[]"), Body: aquariumSuccess("mulgae.run-status/v1")},
			Request{ReadID: "status", Target: target, Purpose: PurposeUserRequest, Params: ReadParams{RunID: "run-1"}},
			[]string{"status", "--run", "run-1", "--output", "aquarium-json", "--project-root"}},
	} {
		t.Run(string(tc.id), func(t *testing.T) {
			f := newFixture(t, tc.id, tc.spec)
			f.reg.WorkspaceIDs = []string{target.WorkspaceID}
			tool := registerFixture(t, r, f)
			for _, bad := range []Target{
				{WorkspaceID: "other", Root: target.Root}, {Root: target.Root}, {WorkspaceID: target.WorkspaceID},
				{WorkspaceID: target.WorkspaceID, Root: "relative"}, {WorkspaceID: target.WorkspaceID, Root: target.Root + "/."},
				{WorkspaceID: target.WorkspaceID, Root: alias}, {WorkspaceID: target.WorkspaceID, Root: file},
				{WorkspaceID: target.WorkspaceID, Root: filepath.Join(target.Root, "missing")},
			} {
				req := tc.req
				req.Target = bad
				if _, err := tool.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrTarget) {
					t.Fatalf("target %+v: %v", bad, err)
				}
			}
			if len(f.events(t, "read")) != 0 {
				t.Fatal("invalid target started a process")
			}
			if _, err := tool.Read(t.Context(), tc.req, Snapshot{}); err != nil {
				t.Fatal(err)
			}
			event := f.events(t, "read")[0]
			if want := append(tc.prefix, tc.req.Target.Root); !slices.Equal(event.Argv, want) {
				t.Fatalf("argv %q, want %q", event.Argv, want)
			}
		})
	}
}

func TestSanhoWorktreeCWDAndTargetlessReads(t *testing.T) {
	r := testRunner()
	target := newTarget(t)
	subdir := filepath.Join(target.Root, "sub")
	if err := os.Mkdir(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	git := filepath.Join(target.Root, ".git")
	if err := os.Mkdir(git, 0700); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, domain.ToolSanho, fixtureSpec{HandshakeArgv: []string{"version", "--contract", "--json"}, Body: `{"project":"gul"}`})
	tool := registerFixture(t, r, f)
	req := userRead("status", target)
	for range 2 {
		if _, err := tool.Read(t.Context(), req, Snapshot{}); err != nil {
			t.Fatal(err)
		}
		if len(f.events(t, "read")) == 1 {
			if err := os.Remove(git); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, git, []byte("gitdir: /linked/worktrees/gul\n"))
		}
	}
	for _, event := range f.events(t, "read") {
		if event.Dir != target.Root || !slices.Equal(event.Argv, []string{"status", "--json"}) {
			t.Fatalf("Sanho cwd/argv: %+v", event)
		}
	}
	bad := userRead("status", Target{WorkspaceID: target.WorkspaceID, Root: subdir})
	if _, err := tool.Read(t.Context(), bad, Snapshot{}); !errors.Is(err, ErrTarget) {
		t.Fatalf("worktree subdirectory accepted: %v", err)
	}
	if err := os.Remove(git); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(subdir, git); err != nil {
		t.Fatal(err)
	}
	if _, err := tool.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrTarget) {
		t.Fatalf(".git symlink accepted: %v", err)
	}
	for _, id := range []string{"version", "state --all"} {
		if _, err := tool.Read(t.Context(), userRead(id, target), Snapshot{}); !errors.Is(err, ErrTarget) {
			t.Fatalf("target supplied to %s: %v", id, err)
		}
		if _, err := tool.Read(t.Context(), userRead(id, Target{}), Snapshot{}); err != nil {
			t.Fatal(err)
		}
	}
	all := f.events(t, "read")
	if len(all) != 4 || all[2].Dir != "/" || all[3].Dir != "/" ||
		!slices.Equal(all[3].Argv, []string{"state", "--all", "--json"}) {
		t.Fatalf("targetless reads: %+v", all)
	}

	g := newFixture(t, domain.ToolGaebokchi, fixtureSpec{Body: `{"results":[]}`})
	usage := registerFixture(t, r, g)
	for _, target := range []Target{target, {WorkspaceID: target.WorkspaceID}, {Root: target.Root}} {
		if _, err := usage.Read(t.Context(), userRead("", target), Snapshot{}); !errors.Is(err, ErrTarget) {
			t.Fatalf("Gaebokchi accepted target %+v: %v", target, err)
		}
	}
	if len(g.events(t, "read")) != 0 {
		t.Fatal("targetful Gaebokchi process started")
	}
	if _, err := usage.Read(t.Context(), userRead("", Target{}), Snapshot{}); err != nil {
		t.Fatal(err)
	}
	if got := g.events(t, "read")[0]; got.Dir != "/" || !slices.Equal(got.Argv, []string{"--json"}) {
		t.Fatalf("Gaebokchi invocation: %+v", got)
	}
}

func TestHandshakeBindsPinSchemaVersionAndErrors(t *testing.T) {
	r := testRunner()
	for _, tc := range []struct {
		id  domain.ToolID
		raw string
	}{
		{domain.ToolGaori, strings.ReplaceAll(published(domain.ToolGaori, listReads, "[]"), "/v1\"", "/v3\"")},
		{domain.ToolPodway, strings.ReplaceAll(published(domain.ToolPodway, "[]", "[]"), podwayPin, "different-digest")},
		{domain.ToolSanho, `{"name":"sanho","version":"v0.2.9"}`},
		{domain.ToolGaebokchi, `{"name":"gaebokchi","version":"0.2.11"}`},
	} {
		f := newFixture(t, tc.id, fixtureSpec{Handshake: tc.raw})
		if _, err := r.Register(t.Context(), f.reg); !errors.Is(err, contracts.ErrIncompatible) {
			t.Fatalf("%s accepted different pin: %v", tc.id, err)
		}
	}
	for _, body := range []string{
		aquariumSuccess("gaori.other/v1"),
		strings.ReplaceAll(aquariumSuccess("gaori.runs-list/v1"), fixtureVersion, "v0.2.11"),
	} {
		f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, "[]"), Body: body})
		tool := registerFixture(t, r, f)
		if _, err := tool.Read(t.Context(), userRead("runs list", newTarget(t)), Snapshot{}); !errors.Is(err, contracts.ErrIncompatible) ||
			len(f.events(t, "read")) != 1 {
			t.Fatalf("expected one incompatible response: %v", err)
		}
	}
	for _, handshake := range []string{"", published(domain.ToolPodway, string(jsonValue(t, podwayDeclarations(t))),
		`[{"code":"WORKSPACE_BUSY","exit_code":4,"action_class":"empty","retryable":false}]`)} {
		f := newFixture(t, domain.ToolPodway, fixtureSpec{Handshake: handshake,
			Body: `{"schema":"podway.error/v2","code":"WORKSPACE_BUSY","retryable":false}`, Exit: 4})
		tool := registerFixture(t, r, f)
		result, err := tool.Read(t.Context(), userRead("status --compact", newPodwayTarget(t)), Snapshot{})
		failure, ok := result.Read.Failure()
		if err != nil || !ok || failure.Code != "WORKSPACE_BUSY" || !failure.Retryable || len(f.events(t, "read")) != 2 {
			t.Fatalf("failure=%+v err=%v calls=%v", failure, err, f.events(t, "read"))
		}
	}
}

func TestFixedArgvAndTypedSelectors(t *testing.T) {
	r := testRunner()
	reads := `[
		{"command":"runs list","schema":"gaori.runs-list/v1","remote":true},
		{"command":"runs show","schema":"gaori.run/v1","remote":true},
		{"command":"parsers detect","schema":"gaori.parser-detect/v1","remote":false},
		{"command":"runs list --output-dir","schema":"gaori.other/v1","remote":true},
		{"command":"clean","schema":"gaori.clean/v1","remote":true}
	]`
	f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, reads, "[]"), Body: aquariumSuccess("gaori.runs-list/v1")})
	tool := registerFixture(t, r, f)
	target := newTarget(t)
	for _, req := range []Request{
		userRead("clean", target), userRead("parsers detect", target), userRead("parsers list", target),
		userRead("runs list --output-dir", target), userRead("runs list --summary /a", target),
		{ReadID: "runs show", Target: target, Purpose: PurposeUserRequest, Params: ReadParams{RunID: "/raw/test.log"}},
		{ReadID: "runs show", Target: target, Purpose: PurposeUserRequest, Params: ReadParams{RunID: "../artifact.json"}},
		{ReadID: "runs show", Target: target, Purpose: PurposeUserRequest, Params: ReadParams{RunID: "--summary=/artifact.json"}},
		{ReadID: "runs list", Target: target, Purpose: PurposeUserRequest, Params: ReadParams{Cursor: "a;command"}},
		{ReadID: "runs list", Target: target, Purpose: PurposeUserRequest, Params: ReadParams{Refresh: true}},
		{ReadID: "runs list", Target: target, Purpose: PurposeUserRequest, Params: ReadParams{Limit: 51}},
	} {
		if _, err := tool.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrRead) {
			t.Fatalf("unregistered read/params %+v: %v", req, err)
		}
	}
	if len(f.events(t, "read")) != 0 {
		t.Fatal("unsafe request executed")
	}

	req := userRead("runs list", target)
	req.Params = ReadParams{Limit: 10, Cursor: "page-1", IncludeRunning: true}
	if _, err := tool.Read(t.Context(), req, Snapshot{}); err != nil {
		t.Fatal(err)
	}
	if got, want := f.events(t, "read")[0].Argv, []string{"runs", "list", "--limit", "10", "--cursor", "page-1", "--include-running", "--json", "--repo", target.Root}; !slices.Equal(got, want) {
		t.Fatalf("typed argv %q, want %q", got, want)
	}
}

func TestRemoteEligibilityWithRegisteredDTO(t *testing.T) {
	for _, tc := range []struct {
		name, reads                          string
		regRemote, remoteAllowed, dtoAllowed bool
	}{
		{"handshake false", strings.ReplaceAll(mulgaeStatus, "true", "false"), true, false, false},
		{"registration false", mulgaeStatus, false, false, false},
		{"local flag", strings.Replace(mulgaeStatus, `"remote":true`, `"remote":true,"local_flags":["--run"]`, 1), true, false, false},
		{"both true", mulgaeStatus, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, domain.ToolMulgae, fixtureSpec{Handshake: published(domain.ToolMulgae, tc.reads, "[]"), Body: aquariumSuccess("mulgae.run-status/v1")})
			f.reg.Remote = tc.regRemote
			tool := registerFixture(t, testRunner(), f)
			req := userRead("status", newTarget(t))
			req.Params.RunID, req.Remote = "run-1", true
			got, err := tool.Read(t.Context(), req, Snapshot{})
			if !tc.remoteAllowed {
				if !errors.Is(err, ErrRemote) || len(f.events(t, "read")) != 0 {
					t.Fatalf("remote execution: %v", err)
				}
				req.Remote = false
				got, err = tool.Read(t.Context(), req, Snapshot{})
			}
			if err != nil || !strings.Contains(string(got.Snapshot.Data), "/secret") {
				t.Fatalf("local result: %s %v", got.Snapshot.Data, err)
			}
			raw, err := got.ProjectRemote()
			if tc.dtoAllowed {
				if err != nil || string(raw) != `{"omitted_count":2}` {
					t.Fatalf("remote DTO %s %v", raw, err)
				}
			} else if !errors.Is(err, contracts.ErrRemoteProjection) {
				t.Fatalf("private result projected: %s %v", raw, err)
			}
		})
	}
	for _, argv := range [][]string{{"--local", "arg"}, {"--local=arg"}} {
		if !carriesFlag(argv, []string{"--local"}) {
			t.Fatalf("missed flag %q", argv)
		}
	}
	if carriesFlag([]string{"--local-other"}, []string{"--local"}) {
		t.Fatal("partial flag match")
	}
}

func TestInterimTypedReads(t *testing.T) {
	r := testRunner()
	pod := newFixture(t, domain.ToolPodway, fixtureSpec{Body: `{"schema":"podway.output/v4","workspace":{"uuid":"u","latest_workspace_sequence":1},"generated_at":"now","result":{"schema":"podway.successor-history-item-result/v1"}}`})
	tool := registerFixture(t, r, pod)
	req := userRead("history item", newPodwayTarget(t))
	req.Params = ReadParams{SessionID: "session", ItemID: "finding", Attempt: &PodwayAttempt{BaseDigest: "sha256:abc", Node: "step", AttemptID: "attempt"}}
	req.Remote = true
	if _, err := tool.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrRemote) {
		t.Fatalf("remote history item: %v", err)
	}
	req.Remote = false
	if _, err := tool.Read(t.Context(), req, Snapshot{}); err != nil {
		t.Fatal(err)
	}
	args := pod.events(t, "read")[0].Argv
	if !slices.Equal(args, []string{"--contract-generation", "2", "history", "item", "--session", "session", "--attempt", `{"session":"session","base_digest":"sha256:abc","scope":{"kind":"base"},"node":"step","attempt":"attempt"}`, "--item", "finding", "--json", "--worktree", req.Target.Root}) {
		t.Fatalf("history argv: %q", args)
	}
	sanho := newFixture(t, domain.ToolSanho, fixtureSpec{Body: `{"entries":[]}`})
	registered := registerFixture(t, r, sanho)
	target := newTarget(t)
	if err := os.Mkdir(filepath.Join(target.Root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	req = userRead("log", target)
	req.Params.Limit = 51
	if _, err := registered.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrRead) {
		t.Fatalf("Sanho accepted large log: %v", err)
	}
	req.Params.Limit = 0
	if _, err := registered.Read(t.Context(), req, Snapshot{}); err != nil {
		t.Fatal(err)
	}
	if got := sanho.events(t, "read")[0].Argv; !reflect.DeepEqual(got, []string{"log", "--max-count", "50", "--json"}) {
		t.Fatalf("Sanho log args: %q", got)
	}
}

func podwayDeclarations(t *testing.T) []contracts.CLIRead {
	t.Helper()
	doc, err := contracts.ReadHandshake([]byte(fmt.Sprintf(`{"name":"podway","version":"v0.2.19","contract_manifest_digest":%q}`, podwayPin)),
		domain.ToolRegistration{ID: domain.ToolPodway, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinDigest, Value: podwayPin}})
	if err != nil {
		t.Fatal(err)
	}
	return doc.ReadSchemas
}

func TestPodwayIdentityCannotOverridePinnedPolicy(t *testing.T) {
	for _, tc := range []struct {
		id, schema string
		params     ReadParams
		row        int
		alter      func(*contracts.CLIRead)
	}{
		{"status --compact", "podway.scoped-compact-status-result/v1", ReadParams{}, 0,
			func(read *contracts.CLIRead) { read.Target = new("none") }},
		{"history dag", "podway.successor-history-dag-result/v1", ReadParams{SessionID: "session", DefinitionDigest: "sha256:digest"}, 2,
			func(read *contracts.CLIRead) { read.Class, read.Effects = "read_with_effect", []string{"network"} }},
	} {
		t.Run(tc.id, func(t *testing.T) {
			reads := podwayDeclarations(t)
			tc.alter(&reads[tc.row])
			f := newFixture(t, domain.ToolPodway, fixtureSpec{
				Handshake: fmt.Sprintf(`{"schema":"podway.output/v4","command":"version","result":{"schema":"podway.version-result/v2","product":"podway","version":"v0.2.19","contract_manifest_digest":%q,"read_schemas":%s,"errors":[]}}`, podwayPin, jsonValue(t, reads)),
				Body:      fmt.Sprintf(`{"schema":"podway.output/v4","workspace":{"uuid":"w","latest_workspace_sequence":1},"generated_at":"now","result":{"schema":%q}}`, tc.schema),
			})
			tool := registerFixture(t, testRunner(), f)
			req := userRead(tc.id, newPodwayTarget(t))
			req.Params = tc.params
			got, err := tool.Read(t.Context(), req, Snapshot{})
			events := f.events(t, "read")
			if len(events) != 1 || !slices.Contains(events[0].Argv, "--worktree") || events[0].Argv[len(events[0].Argv)-1] != req.Target.Root {
				t.Fatalf("pinned worktree missing: %+v, %v", events, err)
			}
			if tc.id == "history dag" {
				// A native page without DAG framing must reach the assembler
				// and fail, rather than being accepted as a shared effect read.
				if !errors.Is(err, contracts.ErrIncompatible) || got.Snapshot.Data != nil {
					t.Fatalf("unassembled DAG accepted: %s, %v", got.Snapshot.Data, err)
				}
			} else if err != nil || got.Snapshot.Data == nil {
				t.Fatalf("status read: %s, %v", got.Snapshot.Data, err)
			}
		})
	}
}

func TestRegisteredPodwayVariantBindings(t *testing.T) {
	for _, tc := range []struct {
		name     string
		selector string
		variants string
		valid    bool
	}{
		{"normalized", "contract_generation", `[{"schema":"podway.observation-result/v6","selector_value":1},{"schema":"podway.observation-result/v8","selector_value":2e0}]`, true},
		{"wildcard", "contract_generation", `[{"schema":"podway.observation-result/v8","selector_value":null}]`, true},
		{"wrong generation", "contract_generation", `[{"schema":"podway.observation-result/v8","selector_value":1}]`, false},
		{"wrong schema", "contract_generation", `[{"schema":"podway.observation-result/v6","selector_value":2}]`, false},
		{"wrong selector", "2", `[{"schema":"podway.observation-result/v8","selector_value":2}]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads := podwayDeclarations(t)
			read := &reads[1]
			read.Schema, read.Selector = "", tc.selector
			if err := json.Unmarshal([]byte(tc.variants), &read.Variants); err != nil {
				t.Fatal(err)
			}
			reg := domain.ToolRegistration{ID: domain.ToolPodway}
			policies, err := registeredReads(reg, contracts.Handshake{ReadSchemas: reads})
			if !tc.valid {
				if !errors.Is(err, contracts.ErrIncompatible) {
					t.Fatalf("unexpected registration: %v", err)
				}
				return
			}
			if err != nil || !slices.Equal(policies[contracts.PodwayObserveID].registration.Schemas, []string{"podway.observation-result/v8"}) {
				t.Fatalf("observe binding %+v, %v", policies[contracts.PodwayObserveID], err)
			}
		})
	}
}

func TestRequiredReadCompletenessAndRouteCollisions(t *testing.T) {
	// Podway identity always supplies Gul's fixed policy. The binding
	// layer still rejects an incomplete policy if one reaches it.
	podwayReg := domain.ToolRegistration{ID: domain.ToolPodway}
	if _, err := registeredReads(podwayReg, contracts.Handshake{}); !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("accepted empty Podway binding policy: %v", err)
	}
	for _, id := range []domain.ToolID{domain.ToolSanho, domain.ToolGaori, domain.ToolMulgae, domain.ToolGaebokchi} {
		f := newFixture(t, id, fixtureSpec{Handshake: published(id, "[]", "[]")})
		if _, err := testRunner().Register(t.Context(), f.reg); !errors.Is(err, contracts.ErrIncompatible) {
			t.Fatalf("%s registered an empty read set: %v", id, err)
		}
	}
	for _, route := range []string{"", `"route":"runs.other",`} {
		colliding := `[{"command":"runs list","route":"gaori.runs.list","schema":"gaori.runs-list/v1","remote":true},
		               {"command":"runs list",` + route + `"schema":"gaori.runs-list/v2","remote":true}]`
		collision := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, colliding, "[]")})
		if _, err := testRunner().Register(t.Context(), collision.reg); !errors.Is(err, contracts.ErrIncompatible) ||
			!strings.Contains(err.Error(), "CLI bindings collide on read") {
			t.Fatalf("read ID collision was accepted for %q: %v", route, err)
		}
	}
	reads := `[{"command":"runs list","route":"gaori.runs.list","schemas":["gaori.runs-list/v1","gaori.runs-list/v2","gaori.runs-list/v3","mulgae.runs/v2"],"remote":true,"target":"none"},
	          {"command":"runs list","route":"runs.other","schema":"gaori.runs-list/v99","remote":false},
	          {"command":"runs list","schema":"gaori.runs-list/v99","remote":false},
	          {"command":"runs show","route":"runs.show","schema":"gaori.other/v9","remote":true}]`
	f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, reads, "[]"), Body: aquariumSuccess("gaori.runs-list/v2")})
	tool := registerFixture(t, testRunner(), f)
	read := tool.reads["runs list"].registration
	if !slices.Equal(read.Schemas, []string{"gaori.runs-list/v1", "gaori.runs-list/v2"}) || len(tool.reads) != 1 {
		t.Fatalf("range intersection %+v", tool.reads)
	}
	if _, err := tool.Read(t.Context(), userRead("runs list", Target{}), Snapshot{}); err != nil {
		t.Fatal(err)
	}
	if got := f.events(t, "read")[0]; got.Dir != "/" || !slices.Equal(got.Argv, []string{"runs", "list", "--json"}) {
		t.Fatalf("explicit target:none invocation: %+v", got)
	}

	podway := podwayDeclarations(t)
	alias := podway[1]
	alias.Route = new("unrelated.observe")
	reg := domain.ToolRegistration{ID: domain.ToolPodway}
	if reads, err := registeredReads(reg, contracts.Handshake{ReadSchemas: append(podway, alias)}); err != nil || len(reads) != 12 {
		t.Fatalf("unrecognized Podway binding interfered with the required read: %v", err)
	}
	alias.Route, alias.Command = nil, contracts.PodwayObserveID
	if _, err := registeredReads(reg, contracts.Handshake{ReadSchemas: append(podway, alias)}); !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("Podway alias duplicated the observe read ID: %v", err)
	}
}

func TestGaebokchiRootReadAcceptsExplicitRoute(t *testing.T) {
	reads := `[{"command":"","route":"usage.snapshot","schema":"gaebokchi.usage-snapshot/v1","remote":true}]`
	f := newFixture(t, domain.ToolGaebokchi, fixtureSpec{
		Handshake: published(domain.ToolGaebokchi, reads, "[]"), Body: `{"results":[]}`,
	})
	tool := registerFixture(t, testRunner(), f)
	got, err := tool.Read(t.Context(), userRead("", Target{}), Snapshot{})
	if err != nil || got.Snapshot.Data == nil {
		t.Fatalf("explicit root route: %s, %v", got.Snapshot.Data, err)
	}
}

func TestGaoriTransitionalFlatReadSchemas(t *testing.T) {
	const reads = `[
		{"command":"runs list","schema":"gaori.runs-list/v1","remote":true},
		{"command":"runs stats","schema":"gaori.runs-stats/v1","remote":true},
		{"command":"runs estimate","schema":"gaori.runs-estimate/v1","remote":true}
	]`
	for _, tc := range []struct {
		read, envelope, flat, otherFlat string
		elapsed                         int
	}{
		{"runs stats", "gaori.runs-stats/v1", "gaori-command-stats.v1", "gaori-command-estimate.v1", 0},
		{"runs estimate", "gaori.runs-estimate/v1", "gaori-command-estimate.v1", "gaori-command-stats.v1", 20},
	} {
		t.Run(tc.read, func(t *testing.T) {
			for _, response := range []struct {
				schema, body string
				accepted     bool
			}{
				{tc.flat, fmt.Sprintf(`{"schema":%q,"sample_count":2}`, tc.flat), true},
				{tc.envelope, aquariumSuccess(tc.envelope), true},
				{tc.otherFlat, fmt.Sprintf(`{"schema":%q,"sample_count":2}`, tc.otherFlat), false},
				{"", `{"sample_count":2}`, false},
			} {
				f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, reads, "[]"), Body: response.body})
				tool := registerFixture(t, testRunner(), f)
				req := userRead(tc.read, newTarget(t))
				req.Params = ReadParams{CommandID: "test", ElapsedMillis: tc.elapsed}
				got, err := tool.Read(t.Context(), req, Snapshot{})
				if response.accepted {
					if err != nil || got.Read.Metadata().Schema != response.schema || got.Snapshot.Data == nil {
						t.Fatalf("schema %q: result %+v, %v", response.schema, got, err)
					}
				} else if !errors.Is(err, contracts.ErrIncompatible) {
					t.Fatalf("unregistered flat schema %q: %v", response.schema, err)
				}
			}
		})
	}
}
