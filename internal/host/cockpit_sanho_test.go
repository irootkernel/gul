package host

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
)

func TestCockpitSanhoExplicitWorktreeReads(t *testing.T) {
	f := newPlatform(t)
	repo := filepath.Join(f.root, "Workspace")
	platformMkdir(t, filepath.Join(repo, "sub"))
	root, sub := f.register(t, "."), f.register(t, "sub")
	binary := filepath.Join(f.root, "sanho")
	script := `#!/bin/sh
printf '%s %s\n' "$PWD" "$*" >> "$0.calls"
case "$1" in
  version) printf '%s\n' '{"name":"sanho","version":"v0.2.10"}' ;;
  status)
    if [ -f .sanho.json ]; then
      printf '%s\n' '{"canonical":{"head":"doc"},"workspace_id":"private"}'
    else
      printf '%s\n' '{"error":{"code":"not_in_workspace","message":"private"}}'
      exit 1
    fi ;;
  *) exit 99 ;;
esac
`
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolSanho, Enabled: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinVersionRange, Min: "v0.2.10"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetCWD, Environment: map[string]string{
			"PATH": "/usr/bin:/bin", "SANHO_HOME": f.root, "GIT_OPTIONAL_LOCKS": "0",
		}},
	}
	noCalls := func() {
		t.Helper()
		if raw, err := os.ReadFile(binary + ".calls"); !os.IsNotExist(err) {
			t.Fatalf("unexpected Sanho process: %q, %v", raw, err)
		}
	}
	request := router.Request{Tool: domain.ToolSanho, Operation: "status", Workspace: sub}
	savePlatformCLIRegistration(t, f, reg, sub)
	f.remote.invoke(t, request, http.StatusForbidden)
	reg.Remote = true
	savePlatformCLIRegistration(t, f, reg, root)
	f.remote.invoke(t, request, http.StatusForbidden)
	noCalls()

	savePlatformCLIRegistration(t, f, reg, sub)
	for _, browser := range []platformBrowser{f.desktop, f.remote} {
		body := browser.invoke(t, request, http.StatusOK)
		if !bytes.Equal(bytes.TrimSpace(body), []byte(`{"state":"empty"}`)) {
			t.Fatalf("subdirectory response: %s", body)
		}
	}
	dto := podwayJSON[router.Worktrees](t, f.remote.request(t, "/gul.v2.Cockpit/ListWorktrees",
		map[string]string{"tool": "sanho", "workspace": sub}, http.StatusOK, nil))
	if dto.CurrentWorktreeRef == "" || len(dto.Worktrees) != 1 {
		t.Fatalf("Sanho inventory: %+v", dto)
	}
	f.remote.request(t, "/gul.v2.Cockpit/Watch", map[string]string{"tool": "sanho", "workspace": sub}, http.StatusBadRequest, nil)
	stream := f.remote.openCockpitWatch(t, map[string]string{"workspace": sub}, 5*time.Second)
	stream.close()
	noCalls()

	request.WorktreeRef = string(dto.CurrentWorktreeRef)
	if body := f.remote.invoke(t, request, http.StatusOK); !bytes.Equal(bytes.TrimSpace(body), []byte(`{"state":"empty"}`)) {
		t.Fatalf("unmanaged worktree response: %s", body)
	}
	want := "/ version --json\n" + repo + " status --json\n"
	if raw, err := os.ReadFile(binary + ".calls"); err != nil || string(raw) != want {
		t.Fatalf("expected one probe and one root read, got %q, %v", raw, err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".sanho.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	savePlatformCLIRegistration(t, f, reg, root)
	result := podwayJSON[router.Result](t, f.remote.invoke(t,
		router.Request{Tool: domain.ToolSanho, Operation: "status", Workspace: root}, http.StatusOK))
	if string(result.Data) != `{"canonical":{"head":"doc"}}` || result.ObservedAt == nil || result.ObservedAt.Location() != time.UTC {
		t.Fatalf("managed worktree response: %+v", result)
	}
}
