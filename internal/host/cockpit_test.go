package host

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/storage"
)

func TestCockpitRegistryRetainsIncompatibleRegistrationAcrossExposureChanges(t *testing.T) {
	root := t.TempDir()
	reg := domain.ToolRegistration{ID: domain.ToolSorage, Enabled: true, Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root},
		Pin: domain.ToolPin{Kind: domain.PinDigest, Value: contracts.RawDigest(nil)}}
	binding := CockpitService{PrincipalService: PrincipalService{Registration: serviceclient.Registration{
		Tool:             reg,
		Endpoint:         serviceclient.Endpoint{Transport: serviceclient.UDS, SocketPath: filepath.Join(root, "absent.sock")},
		APIPin:           contracts.APIPin{Tool: reg.ID, Base: "/api", ContractKind: "openapi-3.1"},
		ManifestContract: contracts.ManifestContract{Tool: reg.ID, Base: "/api", Kind: "openapi-3.1"},
		BootstrapHeaders: http.Header{"Cookie": {"blocked"}},
	}}}
	registry := newCockpitRegistry(nil, nil, principalTools{}, nil, nil)
	t.Cleanup(registry.close)
	entry := registry.registered[reg.ID]
	if service, cli, err := registry.verify(t.Context(), entry, reg, binding, true); service != nil || cli != nil || !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("first registration service=%v cli=%v err=%v", service, cli, err)
	}
	// Without the cached rejection, discovery would attempt the absent
	// socket and report an unavailable transport.
	binding.Registration.BootstrapHeaders = nil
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
	write(binary, `{"name":"mulgae","version":"1.0.0","read_schemas":[],"errors":[]}`)
	reg := domain.ToolRegistration{ID: domain.ToolMulgae, Enabled: true, Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin: domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"}, CLI: &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--project-root"}}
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
	owner := registry.principalOwner(binding, "instance-1")
	replacement := registry.principalOwner(binding, "instance-2")
	target := binding.target("instance-1")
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
