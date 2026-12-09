package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const routerMulgaeRun = "r_0190f000-0000-7000-8000-00000000000a"

const routerMulgaeHandshake = `{"name":"mulgae","version":"1.0.0","read_schemas":[` +
	`{"command":"runs list","schema":"mulgae.runs-list/v1","remote":true,"class":"read","target":"project"},` +
	`{"command":"status","schema":"mulgae.run-status/v1","remote":true,"class":"read","target":"project"},` +
	`{"command":"inspect","schema":"mulgae.review-inspection/v1","remote":true,"class":"read","target":"project"},` +
	`{"command":"findings","schema":"mulgae.review-findings/v1","remote":true,"class":"read","target":"project"}],` +
	`"errors":[{"code":"run_not_found","exit_code":4,"action_class":"target_missing","retryable":false}]}`

// routerMulgaeTool registers a handshake-only Mulgae script. Reads go
// through the stubbed store, so the script never serves one.
func routerMulgaeTool(t *testing.T) (*clirunner.Tool, domain.ToolRegistration, string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "mulgae")
	script := "#!/bin/sh\nprintf x >> \"$0.calls\"\nprintf '%s\\n' '" + routerMulgaeHandshake + "'\n"
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolMulgae, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"},
		CLI:     &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--project-root", Environment: map[string]string{"PATH": "/usr/bin:/bin"}}}
	tool, err := clirunner.New().Register(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	return tool, reg, dir
}

func routerMulgaeResult(t *testing.T, id string, data string, page string, fetched time.Time) clirunner.Result {
	t.Helper()
	body := fmt.Sprintf(`{"schema":%q,"tool_version":"v1.0.0","source":{"revision":"rev"},"data":%s%s}`, contracts.MulgaeReadBinding(id), data, page)
	read, err := contracts.DecodeRead(contracts.ReadRegistration{Tool: domain.ToolMulgae, ID: id, Profile: contracts.ProfileAquarium,
		Schemas: []string{contracts.MulgaeReadBinding(id)}, ToolVersion: "1.0.0", Remote: true}, contracts.ReadInput{Body: []byte(body), ExitCode: new(0)})
	if err != nil {
		t.Fatal(err)
	}
	return clirunner.Result{Snapshot: clirunner.Snapshot{Data: read.LocalData(), FetchedAt: fetched}, Read: read}
}

func TestMulgaeInvokeRouting(t *testing.T) {
	tool, reg, root := routerMulgaeTool(t)
	fetched := time.Date(2026, 12, 10, 1, 2, 3, 0, time.FixedZone("x", 3600))
	var got []clirunner.Request
	var serve func(clirunner.Request) (clirunner.Result, error)
	observed := 0
	resolves := 0
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		resolves++
		return Target{CLI: tool, Registration: reg, Workspace: clirunner.Target{WorkspaceID: "ws", Root: root},
			ObserveIncompatible: func() { observed++ },
			MulgaeRead: func(ctx context.Context, req clirunner.Request) (clirunner.Result, error) {
				got = append(got, req)
				return serve(req)
			}}, nil
	})
	invoke := func(ingress Ingress, input Request) (Result, *Failure) {
		return r.Invoke(t.Context(), access(ingress, time.Time{}), Input{Request: input})
	}
	// Selector failures are 400 before resolution.
	for _, input := range []Request{
		{Tool: domain.ToolMulgae, Operation: "runs list"},
		{Tool: domain.ToolMulgae, Operation: "runs list", Workspace: "ws", WorktreeRef: "aq:git:worktree:" + strings.Repeat("a", 64)},
	} {
		if _, failure := invoke(Local, input); failure == nil || failure.Status != http.StatusBadRequest {
			t.Fatalf("%+v: %+v", input, failure)
		}
	}
	if resolves != 0 || len(got) != 0 {
		t.Fatal("selector failure reached resolution")
	}
	serve = func(req clirunner.Request) (clirunner.Result, error) {
		return routerMulgaeResult(t, "runs list", `{"runs":[],"omitted_count":1}`, `,"page":{"next_cursor":"opaque"}`, fetched), nil
	}
	for ingress, local := range map[Ingress]bool{Local: true, Desktop: true, Remote: false} {
		result, failure := invoke(ingress, Request{Tool: domain.ToolMulgae, Operation: "runs list", Workspace: "ws"})
		if failure != nil {
			t.Fatalf("%s: %+v", ingress, failure)
		}
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf(`{"data":{"omitted_count":1,"runs":[]},"page":{"next_cursor":"opaque"},"observed_at":"2026-12-10T00:02:03Z","local_ingress":%t}`, local)
		if string(raw) != want {
			t.Fatalf("%s result %s, want %s", ingress, raw, want)
		}
		last := got[len(got)-1]
		if last.Authorize == nil || last.Remote != (ingress == Remote) || last.Purpose != clirunner.PurposeUserRequest || last.Target.Root != root {
			t.Fatalf("%s request %+v", ingress, last)
		}
		if !last.Authorize(t.Context()) {
			t.Fatal("Authorize must accept the current principal")
		}
	}
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
		header string
	}{
		"cadence":      {&clirunner.CadenceError{RetryAfter: 2500 * time.Millisecond}, http.StatusTooManyRequests, "mulgae_cadence", "3"},
		"cadence ms":   {&clirunner.CadenceError{RetryAfter: time.Millisecond}, http.StatusTooManyRequests, "mulgae_cadence", "1"},
		"demand":       {clirunner.ErrDemand, http.StatusForbidden, "denied", ""},
		"read":         {clirunner.ErrRead, http.StatusBadRequest, "invalid_request", ""},
		"scope change": {clirunner.ErrScopeChanged, http.StatusBadGateway, "unavailable", ""},
		"command":      {contracts.ErrMulgaeCommandResult, http.StatusConflict, "incompatible", ""},
	} {
		serve = func(clirunner.Request) (clirunner.Result, error) { return clirunner.Result{}, tc.err }
		before := observed
		_, failure := invoke(Remote, Request{Tool: domain.ToolMulgae, Operation: "status", Workspace: "ws", CLI: &clirunner.ReadParams{RunID: routerMulgaeRun}})
		if failure == nil || failure.Status != tc.status || failure.Error.Code != tc.code || failure.Header.Get("Retry-After") != tc.header {
			t.Fatalf("%s: %+v", name, failure)
		}
		if tc.code == "mulgae_cadence" && failure.Error.Class != contracts.ActionUnavailable {
			t.Fatalf("%s class %s", name, failure.Error.Class)
		}
		if (observed > before) != errors.Is(tc.err, contracts.ErrIncompatible) {
			t.Fatalf("%s: ObserveIncompatible calls %d", name, observed-before)
		}
	}
	// Without a store binding, Mulgae is unavailable and never reaches the runner.
	r = New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{CLI: tool, Registration: reg, Workspace: clirunner.Target{WorkspaceID: "ws", Root: root}}, nil
	})
	if _, failure := r.Invoke(t.Context(), access(Local, time.Time{}), Input{Request: Request{Tool: domain.ToolMulgae, Operation: "runs list", Workspace: "ws"}}); failure == nil || failure.Status != http.StatusServiceUnavailable {
		t.Fatalf("unbound store: %+v", failure)
	}
	if calls, err := os.ReadFile(reg.Locator.Path + ".calls"); err != nil || string(calls) != "x" {
		t.Fatalf("runner reads: %q %v", calls, err)
	}
}
