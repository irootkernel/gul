package host

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
)

func TestGaebokchiSnapshotObservesRegistrationWithoutProbing(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(root, "gaebokchi")
	reg := domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetNone, DeadlineMillis: 700,
			Environment: map[string]string{"HOME": root, "TMPDIR": root, "PATH": root}}}
	configRoot := filepath.Join(root, "settings")
	if err := os.Mkdir(configRoot, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := settingsconfig.Open(configRoot, settingsconfig.Record{
		Port: 1, Tools: map[domain.ToolID]domain.ToolRegistration{reg.ID: reg},
	})
	if err != nil {
		t.Fatal(err)
	}
	registry := newCockpitRegistry(store, nil, principalTools{}, nil, nil)
	t.Cleanup(registry.close)
	r := router.New(registry.resolve)
	r.ConfigureUsage(registry.resolveUsageSnapshot, nil)
	access := router.Access{Ingress: router.Desktop, ShellOrigin: "https://127.0.0.1:1234",
		Current: func(context.Context) (router.Identity, error) {
			return router.Identity{SubjectID: "owner", PrincipalRef: "gul:00000000-0000-4000-8000-000000000001"}, nil
		}}
	invoke := func(operation string, status int, code string) router.Result {
		t.Helper()
		out, failure := r.Invoke(t.Context(), access, router.Input{Request: router.Request{Tool: reg.ID, Operation: operation}})
		if status == http.StatusOK && failure != nil || status != http.StatusOK &&
			(failure == nil || failure.Status != status || failure.Error.Code != code) {
			t.Fatalf("%q state=%q failure=%+v want %d/%s", operation, out.State, failure, status, code)
		}
		return out
	}
	write := func(path, body string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	mode := func(value string) { write(binary+".mode", value+"\n", 0600) }
	calls := func(want string) {
		t.Helper()
		raw, err := os.ReadFile(binary + ".calls")
		if string(raw) != want || (err != nil && (want != "" || !errors.Is(err, os.ErrNotExist))) {
			t.Fatalf("processes = %q, want %q (%v)", raw, want, err)
		}
	}
	const script = `#!/bin/sh
read -r mode < "$0.mode"
printf '%s %s\n' "$PWD" "$*" >> "$0.calls"
if [ "$*" = "version --json" ]; then
    [ "$mode" != probe-fails ] || kill -TERM "$$"
    printf '%s\n' '{"name":"gaebokchi","version":"v0.1.2","read_schemas":[{"command":"","schema":"gaebokchi.usage-snapshot/v1","remote":true,"class":"read_with_effect","effects":["provider-network"],"target":"none"}],"errors":[{"exit_code":1,"action_class":"operator_repair","retryable":false},{"exit_code":2,"action_class":"operator_repair","retryable":false},{"exit_code":130,"action_class":"empty","retryable":false},{"exit_code":143,"action_class":"empty","retryable":false}]}'
    exit
fi
[ "$*" = "--json" ] || exit 2
printf '%s\n' "private stderr" >&2
case "$mode" in
    fail) exit 1 ;;
    cancel) exit 130 ;;
    timeout) trap 'exit 143' TERM; while :; do /bin/sleep 0.1; done ;;
    *) printf '%s\n' '{"results":[{"target_id":"codex:0","provider":"codex","account":"<b>A&B</b>","status":"ok","used_percent":7,"private":"sensitive"}]}' ;;
esac
`
	invoke("snapshot", 503, "unavailable")
	write(binary, script, 0600)
	invoke("snapshot", 503, "unavailable")
	if err := os.Chmod(binary, 0700); err != nil {
		t.Fatal(err)
	}
	mode("probe-fails")
	if out := invoke("snapshot", 200, ""); out.State != "empty" || out.Data != nil || out.ObservedAt != nil {
		t.Fatalf("cold snapshot: %+v", out)
	}
	calls("")
	invoke("", 503, "unavailable")
	invoke("snapshot", 503, "unavailable")
	calls("/ version --json\n")
	mode("ready")
	first := invoke("", 200, "")
	if first.State != "ready" || first.ObservedAt == nil || first.ObservedAt.Location() != time.UTC ||
		!strings.Contains(string(first.Data), `"account":"\u003cb\u003eA\u0026B\u003c/b\u003e"`) ||
		strings.Contains(string(first.Data), "sensitive") || strings.Contains(string(first.Data), "private stderr") {
		t.Fatalf("refreshed snapshot: %+v", first)
	}
	for _, origin := range []router.Ingress{router.Desktop, router.Remote} {
		access.Ingress = origin
		if out := invoke("snapshot", 200, ""); out.State != "ready" || string(out.Data) != string(first.Data) ||
			out.ObservedAt == nil || !out.ObservedAt.Equal(*first.ObservedAt) {
			t.Fatalf("%s cached result: %+v", origin, out)
		}
	}
	calls("/ version --json\n/ version --json\n/ --json\n")
	access.Ingress = router.Desktop
	mode("fail")
	invoke("", 502, "USAGE_QUERY_FAILED")
	for _, state := range []string{"cancelled", "timeout", "ready"} {
		operation := ""
		switch state {
		case "cancelled":
			mode("cancel")
		case "timeout":
			mode(state)
		case "ready":
			operation = "snapshot"
		}
		out := invoke(operation, 200, "")
		if out.State != state || string(out.Data) != string(first.Data) || out.ObservedAt == nil || !out.ObservedAt.Equal(*first.ObservedAt) {
			t.Fatalf("%s failed to retain the snapshot: %+v", state, out)
		}
	}
	save := func() {
		t.Helper()
		record, err := store.Get()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Update(record.Revision, func(record *settingsconfig.Record) error {
			record.Tools[reg.ID] = reg
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		registry.invalidate(reg.ID)
	}
	reg.CLI.DeadlineMillis = 800
	save()
	if out := invoke("snapshot", 200, ""); out.State != "empty" || out.Data != nil || out.ObservedAt != nil {
		t.Fatalf("replacement inherited old usage: %+v", out)
	}
	reg.Pin = domain.ToolPin{Kind: domain.PinSchemaRange, Min: "2"}
	save()
	invoke("", 409, "incompatible")
	invoke("snapshot", 409, "incompatible")
	calls("/ version --json\n/ version --json\n/ --json\n/ --json\n/ --json\n/ --json\n/ version --json\n")
}

func TestCockpitRegistryRetainsIncompatibleRegistrationAcrossExposureChanges(t *testing.T) {
	rawRoot, err := os.MkdirTemp("/tmp", "gul-reg-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(rawRoot) })
	root, err := filepath.EvalSymlinks(rawRoot)
	if err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolSorage, Enabled: true, Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root},
		Pin: domain.ToolPin{Kind: domain.PinDigest, Value: contracts.RawDigest(nil)}}
	binding := CockpitService{PrincipalService: PrincipalService{Registration: serviceclient.Registration{
		Tool:             reg,
		Endpoint:         serviceclient.Endpoint{Transport: serviceclient.UDS, SocketPath: filepath.Join(root, "absent.sock")},
		APIPin:           contracts.APIPin{Tool: reg.ID, Base: "/api", ContractKind: "openapi-3.1"},
		ManifestContract: contracts.ManifestContract{Tool: reg.ID, Base: "/mismatch", Kind: "openapi-3.1"},
	}}}
	registry := newCockpitRegistry(nil, nil, principalTools{}, nil, nil)
	t.Cleanup(registry.close)
	entry := registry.registered[reg.ID]
	if service, cli, err := registry.verify(t.Context(), entry, reg, binding, true); service != nil || cli != nil || !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("first registration service=%v cli=%v err=%v", service, cli, err)
	}
	// Without the cached rejection, discovery would attempt the absent
	// socket and report an unavailable transport.
	binding.Registration.ManifestContract.Base = "/api"
	reg.Remote, reg.WorkspaceIDs = true, []string{"workspace"}
	if service, cli, err := registry.verify(t.Context(), entry, reg, binding, true); service != nil || cli != nil || !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("changed exposure service=%v cli=%v err=%v", service, cli, err)
	}
	h := &Host{cockpitTools: registry}
	h.InvalidateCockpitRegistration(reg.ID)
	if service, cli, err := registry.verify(t.Context(), entry, reg, binding, true); service != nil || cli != nil || !errors.Is(err, serviceclient.ErrUnavailable) {
		t.Fatalf("explicit reverify service=%v cli=%v err=%v", service, cli, err)
	}
}

func TestCockpitRegistryReverifiesReplacedCLIBinary(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "mulgae")
	write := func(path, declaration string) {
		t.Helper()
		script := `#!/bin/sh
if [ "$1" = version ]; then
    printf h >> "$0.calls"
    printf '%s\n' '` + declaration + `'
else
    printf o >> "$0.calls"
fi
`
		if err := os.WriteFile(path, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(binary, `{"name":"mulgae","version":"1.0.0","read_schemas":[
{"command":"runs list","schema":"mulgae.runs-list/v1","remote":true,"class":"read","target":"project"},
{"command":"status","schema":"mulgae.run-status/v1","remote":true,"class":"read","target":"project"},
{"command":"inspect","schema":"mulgae.review-inspection/v1","remote":true,"class":"read","target":"project"},
{"command":"findings","schema":"mulgae.review-findings/v1","remote":true,"class":"read","target":"project"}],
"errors":[{"code":"run_not_found","exit_code":4,"action_class":"target_missing","retryable":false}]}`)
	reg := domain.ToolRegistration{ID: domain.ToolMulgae, Enabled: true, Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin: domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"}, CLI: &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--project-root",
			Environment: map[string]string{"PATH": "/usr/bin:/bin"}}}
	registry := newCockpitRegistry(nil, nil, principalTools{}, nil, nil)
	t.Cleanup(registry.close)
	entry := registry.registered[reg.ID]
	_, first, err := registry.verify(t.Context(), entry, reg, CockpitService{}, false)
	if err != nil || first == nil {
		t.Fatalf("initial registration: %v", err)
	}
	if _, cached, err := registry.verify(t.Context(), entry, reg, CockpitService{}, false); err != nil || cached != first {
		t.Fatalf("unchanged binary did not reuse registration: %v", err)
	}
	write(binary+".new", `{"name":"mulgae","version":"1.0.1","read_schemas":[{"command":"status","schema":"mulgae.run-status/v1","remote":true,"unknown_policy":true}],"errors":[]}`)
	if err := os.Rename(binary+".new", binary); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, cli, err := registry.verify(t.Context(), entry, reg, CockpitService{}, false); cli != nil || !errors.Is(err, contracts.ErrIncompatible) {
			t.Fatalf("replacement returned a routable client: cli=%v err=%v", cli, err)
		}
	}
	log, err := os.ReadFile(binary + ".calls")
	if err != nil || string(log) != "hh" {
		t.Fatalf("expected two handshakes and zero reads, got %q err=%v", log, err)
	}
}

func TestCockpitRegistryChecksLoopbackHealthAndPins(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	platformMkdir(t, filepath.Join(root, "settings"))
	s := newPlatformSorage(t, "", filepath.Join(root, "sorage"), root)
	binding := s.binding
	reg := binding.Registration.Tool
	pin := binding.Registration.APIPin
	var describeCalls atomic.Int32
	var describeChanged atomic.Bool
	credentialPath := filepath.Join(root, "client-token")
	const token = "test-dedicated-client-token"
	if err := os.WriteFile(credentialPath, []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	listen := func(address string) (string, func()) {
		t.Helper()
		listener, err := net.Listen("tcp4", address)
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+token {
				http.Error(w, "credential required", http.StatusUnauthorized)
				return
			}
			if r.URL.Path == toolDescribe {
				describeCalls.Add(1)
				version, digest := "v1.0.0", pin.ContractDigest
				if describeChanged.Load() {
					version = "v1.0.1"
				}
				if s.incompatible.Load() {
					digest = contracts.RawDigest([]byte("incompatible contract"))
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(contracts.Describe{Schema: "aquarium.describe/v1", Tool: reg.ID,
					ToolVersion: version, Manifest: toolManifest,
					API: []contracts.API{{Base: pin.Base, Contract: pin.ContractKind, Digest: digest, Envelope: pin.Envelope}}})
				return
			}
			s.handler.ServeHTTP(w, r)
		})}
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = server.Serve(listener)
		}()
		stop := func() {
			_ = listener.Close()
			_ = server.Close()
			<-done
		}
		t.Cleanup(stop)
		return listener.Addr().String(), stop
	}
	address, stop := listen("127.0.0.1:0")
	origin := "http://" + address
	binding.Registration.Endpoint = serviceclient.Endpoint{Transport: serviceclient.LoopbackCredential, Origin: origin,
		Credential: &serviceclient.CredentialBinding{Tool: reg.ID, Origin: origin, Kind: serviceclient.DedicatedClient,
			Path: credentialPath, DescribePath: toolDescribe, AllowedManifestPaths: []string{toolManifest},
			VerifyToken: func(candidate []byte) bool { return string(candidate) == token }}}
	store, err := settingsconfig.Open(filepath.Join(root, "settings"), settingsconfig.Record{Port: 1,
		Tools: map[domain.ToolID]domain.ToolRegistration{reg.ID: reg}})
	if err != nil {
		t.Fatal(err)
	}
	r := newCockpitRegistry(store, nil, principalTools{}, map[domain.ToolID]CockpitService{reg.ID: binding}, nil)
	t.Cleanup(r.close)
	tools := settings.Service{Store: store}
	check := func(want domain.ToolHealth) {
		t.Helper()
		_, rows, err := tools.ListToolSelection(settings.ToolRow{}, false, reg.ID, "", func(reg domain.ToolRegistration, metadata domain.ToolHealth) settings.ToolHealthObservation {
			return r.health(t.Context(), reg, workspace.Attachment{}, metadata)
		})
		if err != nil || len(rows) != 1 || rows[0].Health != want {
			t.Fatalf("ListTools rows = %+v, want loopback health %s: %v", rows, want, err)
		}
	}
	check(domain.ToolCompatible)
	entry := r.registered[reg.ID]
	generation, client := entry.generation, entry.service
	if client == nil || client.InstanceID() != "" {
		t.Fatal("expected a verified loopback client without an instance_id")
	}
	check(domain.ToolCompatible)
	if entry.generation != generation || entry.service != client {
		t.Fatal("unchanged Describe without instance_id replaced the active registration")
	}
	describeChanged.Store(true)
	check(domain.ToolCompatible)
	if entry.generation != generation+1 || entry.service == client {
		t.Fatal("changed Describe did not advance the registration")
	}
	stop()
	check(domain.ToolUnavailable)
	s.incompatible.Store(true)
	listen(address)
	check(domain.ToolIncompatible)
	s.incompatible.Store(false)
	check(domain.ToolCompatible)
	if describeCalls.Load() != 5 || len(s.received(toolManifest)) != 4 {
		t.Fatal("live health did not re-verify the loopback service pins")
	}
}

func TestCockpitPrincipalOwnerUsesConfirmedOpenAndVerifiedInstance(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(ctx, filepath.Join(dir, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	repo := store.Auth()
	accounts := auth.NewService(repo)
	grant, err := accounts.GrantLocalSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	subject, err := accounts.FirstRunSetup(ctx, grant, []byte("cockpit principal test password"))
	if err != nil {
		t.Fatal(err)
	}
	sessions := auth.NewSessions(repo)
	first, err := sessions.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	second, err := sessions.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	binding := PrincipalService{Registration: serviceclient.Registration{
		Tool: domain.ToolRegistration{ID: domain.ToolHaeryong},
	}}
	registry := newCockpitRegistry(nil, nil, principalTools{sessions: sessions, repo: repo}, nil, nil)
	defer registry.close()
	owner := registry.principalOwner(binding.target("instance-1", ""))
	replacement := registry.principalOwner(binding.target("instance-2", ""))
	target := binding.target("instance-1", "")
	job, err := repo.BeginPrincipalOpen(ctx, first.Session.PrincipalRef, target, auth.CleanupPrincipalEnd, time.Now(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	current, release, err := sessions.Bind(ctx, first.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	viewer := fanin.Viewer{Origin: fanin.Local, PrincipalRef: first.Session.PrincipalRef}
	if owner(current, viewer, "render-id") {
		t.Fatal("unconfirmed open granted access")
	}
	if err := repo.FinishPrincipalOpen(ctx, job, "render-id"); err != nil {
		t.Fatal(err)
	}
	if !owner(current, viewer, "render-id") || replacement(current, viewer, "render-id") {
		t.Fatal("confirmed handle was not scoped to the verified instance")
	}
	other, releaseOther, err := sessions.Bind(ctx, second.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseOther()
	if owner(other, fanin.Viewer{Origin: fanin.Desktop, PrincipalRef: second.Session.PrincipalRef}, "render-id") {
		t.Fatal("separate principal acquired handle ownership")
	}
	if err := sessions.Revoke(ctx, first.Token); err != nil {
		t.Fatal(err)
	}
	if owner(current, viewer, "render-id") {
		t.Fatal("revoked session still owns a browser-visible handle")
	}
}

func TestCockpitGaoriPollKeepsWorktreeScope(t *testing.T) {
	worktree := platformSockets(t)
	platformFixtureGit(t, worktree, worktree, "init", "-q")
	dir, err := os.Open(worktree)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	row, err := anchors.CurrentWorktree(t.Context(), dir)
	if err != nil || row.Ref == "" {
		t.Fatalf("fixture worktree: %+v, %v", row, err)
	}
	g := newPlatformGaori(t, filepath.Join(worktree, "gaori"))
	reg := domain.ToolRegistration{ID: domain.ToolGaori, Enabled: true, WorkspaceIDs: []string{"attached"},
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: g.binary}, Pin: domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--repo", HandshakeArgv: []string{"version", "--json"}}}
	cli, err := clirunner.New().Register(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	target := cliWorktree("attached", row, row)
	base := fanin.Source{Key: fanin.Key{Tool: reg.ID}, Allowed: func(_ context.Context, viewer fanin.Viewer) bool {
		return viewer.Workspace == target.WorkspaceID
	}}
	source := gaoriSource(cli, row.Ref, target, base, false)
	if source.Resource != string(row.Ref) || source.Gaori.Target != target || source.Allowed(t.Context(), fanin.Viewer{Workspace: "other"}) {
		t.Fatalf("Gaori poll lost its worktree scope: %+v", source)
	}
	read, err := source.Gaori.Read(t.Context(), clirunner.ReadParams{Scope: "all", Limit: 50, IncludeRunning: true},
		func(context.Context) bool { return true })
	if err != nil || read.Metadata().Revision != "gaori-initial" {
		t.Fatalf("Gaori Watch page: %+v, %v", read, err)
	}
}
