package api

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/proto"
)

type registryHTTPClient func(*http.Request) (*http.Response, error)

func (f registryHTTPClient) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestSettingsHaeryongRemoteAIAndToolRegistry(t *testing.T) {
	ctx := t.Context()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(ctx, filepath.Join(root, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Auth().CreateAccount(ctx, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.Presentation().CreateAttachment(ctx, workspace.Attachment{
		SubjectID: "owner", ID: "workspace", CanonicalRoot: root, ProviderID: "provider", FileDevice: "1", FileInode: "1", DisplayName: "Fixture",
	}); err != nil {
		t.Fatal(err)
	}
	store, err := config.Open(root, config.Record{Port: 17423})
	if err != nil {
		t.Fatal(err)
	}
	localOrigin, remoteOrigin := "https://127.0.0.1:17423", "https://gul.example.ts.net"
	accounts := auth.NewService(db.Auth())
	grant, err := accounts.GrantLocalSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.FirstRunSetup(ctx, grant, []byte("isolated registry fixture password")); err != nil {
		t.Fatal(err)
	}
	b, err := NewBrowserBoundary(accounts, auth.NewSessions(db.Auth()), localOrigin, remoteOrigin)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := b.Sessions.Issue(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	core := app.NewCore(app.Dependencies{Authorization: b, Persistence: db})
	if err := core.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer core.Stop(context.Background())
	observed := "sha256:" + strings.Repeat("b", 64)
	settingsHandler := &SettingsHandler{
		Core: core, Service: &settings.Service{Store: store},
		ToolHealth: func(_ context.Context, reg domain.ToolRegistration, _ workspace.Attachment, metadata domain.ToolHealth) settings.ToolHealthObservation {
			if reg.ID != domain.ToolPodway || metadata != domain.ToolRegistered {
				return settings.ToolHealthObservation{Health: metadata}
			}
			if reg.Pin.Value != observed {
				return settings.ToolHealthObservation{Health: domain.ToolIncompatible, ObservedContractManifestDigest: observed}
			}
			return settings.ToolHealthObservation{Health: domain.ToolCompatible}
		},
	}
	routes, err := NewAuthenticatedRoutes(b, FeatureHandlers{
		Settings:  settingsHandler,
		Workspace: &WorkspaceHandler{Core: core, Workspaces: workspace.NewService(nil, db.Presentation(), nil, nil)},
	})
	if err != nil {
		t.Fatal(err)
	}
	budgetNow := time.Now()
	b.now = func() time.Time { return budgetNow }
	client := func(origin string, verified bool) gulv2connect.SettingsServiceClient {
		return gulv2connect.NewSettingsServiceClient(registryHTTPClient(func(r *http.Request) (*http.Response, error) {
			budgetNow = budgetNow.Add(time.Second)
			r.TLS = &tls.ConnectionState{}
			r.RemoteAddr = "127.0.0.1:12345"
			r.Host = r.URL.Host
			if verified {
				r = WithVerifiedServe(r)
			}
			w := httptest.NewRecorder()
			routes.ServeHTTP(w, r)
			return w.Result(), nil
		}), origin)
	}
	req := func(r connect.AnyRequest, origin string, desktop bool) {
		r.Header().Set("Origin", origin)
		r.Header().Set(BrowserHeader, "1")
		browserFetchMetadata(r.Header())
		r.Header().Set("Cookie", SessionCookie+"="+credentials.Token)
		r.Header().Set(CSRFHeader, credentials.CSRF)
		if desktop {
			r.Header().Set(DesktopHeader, b.GrantNativeDesktop())
		}
	}
	local := client(localOrigin, false)
	remote := client(remoteOrigin, true)
	t.Run("TestSettingsHaeryongRemoteAI", func(t *testing.T) {
		get := func(client gulv2connect.SettingsServiceClient, origin string, desktop bool) *pb.SettingsSnapshot {
			t.Helper()
			read := connect.NewRequest(&pb.SettingsServiceGetRequest{})
			req(read, origin, desktop)
			res, err := client.Get(ctx, read)
			if err != nil {
				t.Fatal(err)
			}
			return res.Msg
		}
		for _, tc := range []struct {
			client gulv2connect.SettingsServiceClient
			origin string
		}{{local, localOrigin}, {remote, remoteOrigin}} {
			if got := get(tc.client, tc.origin, false); got.SavedHost != nil || got.EffectiveHost != nil {
				t.Fatal("non-desktop snapshot exposed host settings")
			}
			for _, flag := range []bool{false, true} {
				write := connect.NewRequest(&pb.SettingsServiceUpdateRequest{ExpectedRevision: 1, HaeryongRemoteAiEnabled: new(flag)})
				req(write, tc.origin, false)
				if _, err := tc.client.Update(ctx, write); connect.CodeOf(err) != connect.CodePermissionDenied {
					t.Fatalf("non-desktop write %t: %v", flag, err)
				}
			}
		}
		if runtime.GOOS == "darwin" {
			desktop := get(local, localOrigin, true)
			if desktop.SavedHost == nil || desktop.SavedHost.HaeryongRemoteAiEnabled == nil || desktop.SavedHost.GetHaeryongRemoteAiEnabled() {
				t.Fatal("Mac toggle did not default off")
			}
		}
	})
	profile, err := os.MkdirTemp("/tmp", "gul-e21-api-registry-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(profile) })
	profile, err = filepath.EvalSymlinks(profile)
	if err != nil {
		t.Fatal(err)
	}
	// A short physical /tmp root keeps <root>/control.sock within 103 bytes.
	haepariRoot, err := os.MkdirTemp("/tmp", "gul-e26-api-registry-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(haepariRoot) })
	haepariRoot, err = filepath.EvalSymlinks(haepariRoot)
	if err != nil {
		t.Fatal(err)
	}
	sorageRoot, err := os.MkdirTemp("/tmp", "gul-e29-api-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sorageRoot) })
	sorageRoot, err = filepath.EvalSymlinks(sorageRoot)
	if err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("a", 64)
	loc := func(kind, filename string) *pb.ToolLocator {
		return &pb.ToolLocator{Kind: kind, Path: filepath.Join(root, filename)}
	}
	regs := []*pb.ToolRegistration{
		{ToolId: "sorage", Enabled: true, Locator: &pb.ToolLocator{Kind: "root", Path: sorageRoot}, Pin: &pb.ToolIdentityPin{Kind: "digest", Value: "sha256:" + digest}},
		{ToolId: "podway", Enabled: true, Locator: loc("binary", "podway"), Pin: &pb.ToolIdentityPin{Kind: "digest", Value: digest}, WorkspaceIds: []string{"workspace"}, Cli: &pb.ToolCliDeclaration{TargetMode: "flag", TargetFlag: "--worktree", HandshakeArgv: []string{"version", "--json", "--identity"}}},
		{ToolId: "sanho", Enabled: true, Locator: loc("binary", "sanho"), Pin: &pb.ToolIdentityPin{Kind: "version-range", Min: "v0.2.10"}, Cli: &pb.ToolCliDeclaration{TargetMode: "cwd", Environment: map[string]string{"SANHO_HOME": filepath.Join(root, "sanho-home"), "PATH": "", "GIT_OPTIONAL_LOCKS": "0"}}},
		{ToolId: "haepari", Enabled: true, Locator: &pb.ToolLocator{Kind: "root", Path: haepariRoot}, Pin: &pb.ToolIdentityPin{Kind: "protocol-range", Min: "2", Max: "3", InstallationId: "installation"}},
		{ToolId: "gaebokchi", Enabled: true, Locator: loc("binary", "gaebokchi"), Pin: &pb.ToolIdentityPin{Kind: "exact-version", Value: "v0.1.0"}, Cli: &pb.ToolCliDeclaration{TargetMode: "none", Environment: map[string]string{"HOME": "", "PATH": "", "TMPDIR": "", "HTTPS_PROXY": "", "HTTP_PROXY": "", "NO_PROXY": ""}}},
		{ToolId: "gaori", Enabled: true, Locator: loc("binary", "gaori"), Pin: &pb.ToolIdentityPin{Kind: "schema-range", Min: "1", Max: "3"}, Cli: &pb.ToolCliDeclaration{TargetMode: "flag", TargetFlag: "--repo"}},
		{ToolId: "mulgae", Enabled: true, Locator: loc("binary", "mulgae"), Pin: &pb.ToolIdentityPin{Kind: "schema-range", Min: "1"}, Cli: &pb.ToolCliDeclaration{TargetMode: "flag", TargetFlag: "--project-root", Environment: map[string]string{"PATH": "", "HAEPARI_HOME": "/tmp/isolated-haepari"}}},
		{ToolId: "haeryong", Enabled: true, Remote: true, Locator: &pb.ToolLocator{Kind: "root", Path: profile, Profile: "private-profile"}, Pin: &pb.ToolIdentityPin{Kind: "digest", Value: "sha256:" + digest}},
	}
	revision := uint64(1)
	for _, reg := range regs {
		write := connect.NewRequest(&pb.SaveToolRequest{ExpectedRevision: revision, Registration: reg})
		req(write, localOrigin, true)
		result, err := local.SaveTool(ctx, write)
		if err != nil {
			t.Fatalf("%s: %v", reg.ToolId, err)
		}
		revision++
		if result.Msg.Revision != revision || !result.Msg.Desktop {
			t.Fatal(result.Msg)
		}
	}
	list := connect.NewRequest(&pb.ListToolsRequest{})
	req(list, localOrigin, true)
	all, err := local.ListTools(ctx, list)
	if err != nil || len(all.Msg.Tools) != len(regs)+1 {
		t.Fatal(all, err)
	}
	got := map[string]*pb.ToolRow{}
	for _, row := range all.Msg.Tools {
		got[row.ToolId] = row
	}
	for _, reg := range regs {
		if reg.ToolId == "gaebokchi" {
			reg.Cli.DeadlineMillis = 60_000
		}
		if !proto.Equal(reg, got[reg.ToolId].Registration) {
			t.Fatalf("%s registration round trip: got %v, want %v", reg.ToolId, got[reg.ToolId], reg)
		}
	}
	row := got["dolgorae"]
	if !row.BuiltIn || row.ApiVersion != "v2" || row.Registration.Pin.Value != "sha256:363c88c838db8cecaa8a4e03cf20d4af2a582ae31c86670ebccde241be36e4a6" ||
		row.ConsumerOpenapiCommit != "2e5235a3b9d2d51cb463bee6bbe2ca145b219622" {
		t.Fatal("invalid built-in row", row)
	}
	if got["haeryong"].Health != "registered" || got["sorage"].Health != "registered" || got["podway"].Health != "absent" {
		t.Fatal("tools did not report independent metadata status", all.Msg)
	}
	save := func(client gulv2connect.SettingsServiceClient, origin string, desktop bool, rev uint64, reg *pb.ToolRegistration, modify func(http.Header)) error {
		write := connect.NewRequest(&pb.SaveToolRequest{ExpectedRevision: rev, Registration: reg})
		req(write, origin, desktop)
		if modify != nil {
			modify(write.Header())
		}
		_, err := client.SaveTool(ctx, write)
		return err
	}
	for _, tc := range []struct {
		name    string
		client  gulv2connect.SettingsServiceClient
		origin  string
		desktop bool
		modify  func(http.Header)
		want    connect.Code
	}{
		{"browser", local, localOrigin, false, nil, connect.CodePermissionDenied},
		{"verified remote with desktop secret", remote, remoteOrigin, true, nil, connect.CodePermissionDenied},
		{"unverified remote", client(remoteOrigin, false), remoteOrigin, true, nil, connect.CodePermissionDenied},
		{"empty proxy marker", local, localOrigin, true, func(h http.Header) { h.Set("X-Forwarded-For", "") }, connect.CodePermissionDenied},
		{"duplicate desktop credential", local, localOrigin, true, func(h http.Header) { h.Add(DesktopHeader, b.GrantNativeDesktop()) }, connect.CodePermissionDenied},
		{"no CSRF", local, localOrigin, true, func(h http.Header) { h.Del(CSRFHeader) }, connect.CodePermissionDenied},
		{"no session", local, localOrigin, true, func(h http.Header) { h.Del("Cookie") }, connect.CodeUnauthenticated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := save(tc.client, tc.origin, tc.desktop, revision, regs[0], tc.modify); connect.CodeOf(err) != tc.want {
				t.Fatalf("save: %v, want %v", err, tc.want)
			}
		})
	}
	long := proto.CloneOf(regs[3])
	long.Locator.Path = filepath.Join(haepariRoot, strings.Repeat("r", 104-len(haepariRoot)-len("/")-len("/control.sock")))
	if err := os.Mkdir(long.Locator.Path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := save(local, localOrigin, true, revision, long, nil); connect.CodeOf(err) != connect.CodeInvalidArgument ||
		!strings.Contains(err.Error(), "Haepari control socket path exceeds 103 bytes") {
		t.Fatal("104-byte Haepari socket save", err)
	}
	reserved := proto.CloneOf(regs[0])
	reserved.ToolId = "dolgorae"
	if err := save(local, localOrigin, true, revision, reserved, nil); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("reserved ID save", err)
	}
	// Mulgae save-time rules (REQ-MULGAE-001): a declared PATH and the
	// `version --json` probe only. Both are refused before the store changes.
	pathless := proto.CloneOf(regs[6])
	delete(pathless.Cli.Environment, "PATH")
	contractProbe := proto.CloneOf(regs[6])
	contractProbe.Cli.HandshakeArgv = []string{"version", "--contract", "--json"}
	for name, reg := range map[string]*pb.ToolRegistration{"PATH-less": pathless, "--contract probe": contractProbe} {
		if err := save(local, localOrigin, true, revision, reg, nil); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("Mulgae %s save: %v", name, err)
		}
	}
	foreignScope := proto.CloneOf(regs[1])
	foreignScope.WorkspaceIds = []string{"unattached"}
	if err := save(local, localOrigin, true, revision, foreignScope, nil); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("unattached workspace save", err)
	}
	updated := proto.CloneOf(regs[0])
	updated.Enabled = false
	if err := save(local, localOrigin, true, revision-1, updated, nil); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatal("stale tool save", err)
	}
	rejected, err := store.Get()
	if err != nil || rejected.Revision != revision || !rejected.Tools["sorage"].Enabled {
		t.Fatal("rejected save changed data", err)
	}
	if err := save(local, localOrigin, true, revision, updated, nil); err != nil {
		t.Fatal("same-ID replacement", err)
	}
	revision++
	for _, tc := range []struct {
		client gulv2connect.SettingsServiceClient
		origin string
		count  int
	}{{local, localOrigin, len(regs) + 1}, {remote, remoteOrigin, 2}} {
		read := connect.NewRequest(&pb.ListToolsRequest{})
		req(read, tc.origin, tc.origin == remoteOrigin)
		public, err := tc.client.ListTools(ctx, read)
		if err != nil || len(public.Msg.Tools) != tc.count || public.Msg.Desktop || public.Msg.Revision != 0 {
			t.Fatal("public list:", public, err)
		}
		for _, row := range public.Msg.Tools {
			if row.BuiltIn || row.Registration != nil || row.ApiVersion != "" ||
				tc.origin == remoteOrigin && row.ToolId != "dolgorae" && row.ToolId != "haeryong" {
				t.Fatal("registry leaked configuration or unexposed row", row)
			}
		}
		theme, profile, model, effort := "dark", "codex", "example-model", "high"
		enter := true
		edit := connect.NewRequest(&pb.SettingsServiceUpdateRequest{ExpectedRevision: revision, Theme: &theme, EnterToSend: &enter, Profile: &profile, Model: &model, Effort: &effort})
		req(edit, tc.origin, false)
		result, err := tc.client.Update(ctx, edit)
		if err != nil || result.Msg.Defaults.Theme != theme || !result.Msg.Defaults.EnterToSend || result.Msg.Defaults.Profile != profile || result.Msg.Defaults.Model != model || result.Msg.Defaults.Effort != effort {
			t.Fatal("browser defaults regression", result, err)
		}
		revision++
	}
	if runtime.GOOS == "darwin" {
		current, err := store.Get()
		if err != nil {
			t.Fatal(err)
		}
		for _, flag := range []bool{true, false} {
			write := connect.NewRequest(&pb.SettingsServiceUpdateRequest{ExpectedRevision: current.Revision, HaeryongRemoteAiEnabled: new(flag)})
			req(write, localOrigin, true)
			response, err := local.Update(ctx, write)
			if err != nil || response.Msg.EffectiveHost.GetHaeryongRemoteAiEnabled() != flag ||
				response.Msg.SavedHost.GetHaeryongRemoteAiEnabled() != flag || response.Msg.Revision != current.Revision+1 {
				t.Fatalf("Mac live toggle %t: %v, %v", flag, response, err)
			}
			current.Revision = response.Msg.Revision
		}
		podway := proto.CloneOf(regs[1])
		if err := os.WriteFile(podway.Locator.Path, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
		podway.Remote = true
		if err := save(local, localOrigin, true, current.Revision, podway, nil); err != nil {
			t.Fatal(err)
		}
		current.Revision++
		lookup := func(client gulv2connect.SettingsServiceClient, origin string, desktop bool) *pb.ToolRow {
			t.Helper()
			read := connect.NewRequest(&pb.ListToolsRequest{ToolId: new("podway")})
			req(read, origin, desktop)
			result, err := client.ListTools(ctx, read)
			if err != nil || len(result.Msg.Tools) != 1 {
				t.Fatalf("Podway Settings row: %v, %v", result, err)
			}
			return result.Msg.Tools[0]
		}
		if row := lookup(local, localOrigin, true); row.ObservedContractManifestDigest != observed || row.Health != "incompatible" {
			t.Fatalf("verified digest missing from desktop row: %v", row)
		}
		if row := lookup(local, localOrigin, false); row.ObservedContractManifestDigest != "" {
			t.Fatalf("local browser received observed digest: %v", row)
		}
		if row := lookup(remote, remoteOrigin, true); row.ObservedContractManifestDigest != "" {
			t.Fatalf("remote browser received observed digest: %v", row)
		}
		podway.Pin.Value = observed
		if err := save(local, localOrigin, true, current.Revision-1, podway, nil); connect.CodeOf(err) != connect.CodeAborted {
			t.Fatalf("stale adoption: %v", err)
		}
		if err := save(local, localOrigin, true, current.Revision, podway, nil); err != nil {
			t.Fatal(err)
		}
		if row := lookup(local, localOrigin, true); row.Health != "compatible" ||
			!proto.Equal(row.Registration, podway) || row.ObservedContractManifestDigest != "" {
			t.Fatalf("unexpected adoption result: %v", row)
		}
	}

}
