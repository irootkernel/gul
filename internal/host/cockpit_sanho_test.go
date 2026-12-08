package host

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/fanin"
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
  version)
    if [ "$2" = --contract ]; then
      printf '%s\n' '{"error":{"code":"invalid_arguments","message":"unknown flag: --contract"}}'
      exit 1
    fi
    printf '%s\n' '{"name":"sanho","version":"v0.2.10"}' ;;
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
	// Verify v0.2.10 fallback probe ran at / without any worktree status read.
	wantProbe := "/ version --contract --json\n/ version --json\n"
	if raw, err := os.ReadFile(binary + ".calls"); err != nil || string(raw) != wantProbe {
		t.Fatalf("expected only v0.2.10 fallback probe before explicit read, got %q, %v", raw, err)
	}

	request.WorktreeRef = string(dto.CurrentWorktreeRef)
	if body := f.remote.invoke(t, request, http.StatusOK); !bytes.Equal(bytes.TrimSpace(body), []byte(`{"state":"empty"}`)) {
		t.Fatalf("unmanaged worktree response: %s", body)
	}
	want := wantProbe + repo + " status --json\n"
	if raw, err := os.ReadFile(binary + ".calls"); err != nil || string(raw) != want {
		t.Fatalf("expected one probe pair and one root read, got %q, %v", raw, err)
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

func TestCockpitSanhoWatchNotifiesOnSwapDisableAndExplicitGenerationAdvance(t *testing.T) {
	f := newPlatform(t)
	root := f.register(t, ".")
	binary := filepath.Join(f.root, "sanho-watch")
	hardenedScript := `#!/bin/sh
case "$1" in
  version)
    printf '%s\n' '{"name":"sanho","version":"v0.2.11","observation_reads_hardened":true,"read_schemas":[{"command":"status","schema":"sanho.status/v1","target":"worktree","remote":true,"network_flags":["--refresh"],"local_flags":[],"local_effects":[]},{"command":"log","schema":"sanho.log/v1","target":"worktree","remote":true,"network_flags":["--refresh"],"local_flags":[],"local_effects":[]},{"command":"preview","schema":"sanho.preview/v1","target":"worktree","remote":true,"network_flags":["--refresh"],"local_flags":[],"local_effects":[]},{"command":"sync --inspect","schema":"sanho.sync-inspect/v1","target":"worktree","remote":true,"network_flags":[],"local_flags":[],"local_effects":[]},{"command":"version","schema":"sanho.version/v1","target":"none","remote":true,"network_flags":[],"local_flags":[],"local_effects":[]},{"command":"state --all","schema":"sanho.state/v1","target":"none","remote":false,"network_flags":[],"local_flags":[],"local_effects":[]}],"errors":[{"code":"not_in_workspace","exit_code":1,"action_class":"empty","retryable":false},{"code":"registry_lock_timeout","exit_code":1,"action_class":"retry","retryable":true}]}' ;;
  -C)
    printf '%s\n' '{"canonical":{"head":"h1","empty":false,"fetched_ever":true,"data_age_seconds":0},"siblings":[],"siblings_status":{"known":true,"reason":null}}' ;;
  *) exit 99 ;;
esac
`
	devScript := `#!/bin/sh
printf '%s\n' '{"name":"sanho","version":"v0.2.11-dev.abc","observation_reads_hardened":true,"read_schemas":[],"errors":[]}'
`
	v0210Script := `#!/bin/sh
if [ "$1" = version ] && [ "$2" = --contract ]; then
  printf '%s\n' '{"error":{"code":"invalid_arguments","message":"unknown flag: --contract"}}'
  exit 1
fi
printf '%s\n' '{"name":"sanho","version":"v0.2.10"}'
`
	writeBinary := func(script string) {
		t.Helper()
		tmp := binary + ".next"
		if err := os.WriteFile(tmp, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, binary); err != nil {
			t.Fatal(err)
		}
	}
	reg := domain.ToolRegistration{
		ID: domain.ToolSanho, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinVersionRange, Min: "v0.2.10"},
		CLI: &domain.ToolCLI{
			TargetMode: domain.TargetFlag, TargetFlag: "-C", HandshakeArgv: []string{"version", "--contract", "--json"},
			Environment: map[string]string{"PATH": "/usr/bin:/bin", "SANHO_HOME": f.root, "GIT_OPTIONAL_LOCKS": "0"},
		},
	}

	// Case 1: Swapping to incompatible binary + explicit Invoke advancing generation BEFORE next poll
	// must notify the open Watch stream with an "incompatible" frame (and reopening Watch returns 409).
	writeBinary(hardenedScript)
	savePlatformCLIRegistration(t, f, reg, root)
	stream := f.remote.openCockpitWatch(t, map[string]any{"tool": "sanho", "workspace": root, "focus": "focused"}, 10*time.Second)
	snap := stream.until(t, func(fr fanin.Frame) bool { return fr.Type == "snapshot" && fr.Tool == domain.ToolSanho })
	if snap.State != "current" {
		t.Fatalf("expected initial current snapshot, got %+v", snap)
	}
	writeBinary(devScript)
	// Explicit Invoke advances entry.generation before Watch's next poll tick!
	f.remote.invoke(t, router.Request{Tool: domain.ToolSanho, Operation: "status", Workspace: root}, http.StatusConflict)
	f.clock.advance(15 * time.Second)
	incompat := stream.until(t, func(fr fanin.Frame) bool { return fr.Type == "incompatible" && fr.Tool == domain.ToolSanho })
	if incompat.Type != "incompatible" {
		t.Fatalf("expected incompatible frame, got %+v", incompat)
	}
	stream.close()
	f.remote.request(t, "/gul.v2.Cockpit/Watch", map[string]any{"tool": "sanho", "workspace": root, "focus": "focused"}, http.StatusConflict, nil)

	// Case 2: Swapping to v0.2.10 fallback during Watch emits "resync" and reopening Watch returns 400.
	writeBinary(hardenedScript)
	savePlatformCLIRegistration(t, f, reg, root)
	stream2 := f.remote.openCockpitWatch(t, map[string]any{"tool": "sanho", "workspace": root, "focus": "focused"}, 10*time.Second)
	_ = stream2.until(t, func(fr fanin.Frame) bool { return fr.Type == "snapshot" && fr.Tool == domain.ToolSanho })
	writeBinary(v0210Script)
	f.clock.advance(15 * time.Second)
	_ = stream2.until(t, func(fr fanin.Frame) bool { return fr.Type == "resync" && fr.Tool == domain.ToolSanho })
	stream2.close()
	f.remote.request(t, "/gul.v2.Cockpit/Watch", map[string]any{"tool": "sanho", "workspace": root, "focus": "focused"}, http.StatusBadRequest, nil)

	// Case 3: Disabling Sanho during Watch emits "resync" and reopening Watch returns 503.
	writeBinary(hardenedScript)
	savePlatformCLIRegistration(t, f, reg, root)
	stream3 := f.remote.openCockpitWatch(t, map[string]any{"tool": "sanho", "workspace": root, "focus": "focused"}, 10*time.Second)
	_ = stream3.until(t, func(fr fanin.Frame) bool { return fr.Type == "snapshot" && fr.Tool == domain.ToolSanho })
	disabled := reg.Clone()
	disabled.Enabled = false
	savePlatformCLIRegistration(t, f, disabled, root)
	f.host.InvalidateCockpitRegistration(domain.ToolSanho)
	_ = stream3.until(t, func(fr fanin.Frame) bool { return fr.Type == "resync" && fr.Tool == domain.ToolSanho })
	stream3.close()
	f.remote.request(t, "/gul.v2.Cockpit/Watch", map[string]any{"tool": "sanho", "workspace": root, "focus": "focused"}, http.StatusServiceUnavailable, nil)

	// Case 4: Two consecutive binary swaps — 1st detected via explicit Invoke (advancing generation),
	// 2nd detected purely by polling — must BOTH trigger Refresh without being suppressed!
	f.clock.advance(15 * time.Second)
	hardenedScript2 := strings.Replace(hardenedScript, `"head":"h1"`, `"head":"h2"`, 1)
	writeBinary(hardenedScript)
	savePlatformCLIRegistration(t, f, reg, root)
	stream4 := f.remote.openCockpitWatch(t, map[string]any{"tool": "sanho", "workspace": root, "focus": "focused"}, 10*time.Second)
	_ = stream4.until(t, func(fr fanin.Frame) bool { return fr.Type == "snapshot" && fr.Tool == domain.ToolSanho })
	// 1st swap to another hardened binary, detected first by explicit Invoke (advances entry.generation).
	writeBinary(hardenedScript2)
	f.remote.invoke(t, router.Request{Tool: domain.ToolSanho, Operation: "status", Workspace: root}, http.StatusOK)
	f.clock.advance(15 * time.Second)
	_ = stream4.until(t, func(fr fanin.Frame) bool { return fr.Type == "resync" && fr.Tool == domain.ToolSanho })
	f.clock.advance(15 * time.Second)
	snap2 := stream4.until(t, func(fr fanin.Frame) bool { return fr.Type == "snapshot" && fr.Tool == domain.ToolSanho })
	if snap2.State != "current" {
		t.Fatalf("expected current snapshot after 1st swap, got %+v", snap2)
	}
	// 2nd consecutive swap (to v0.2.10), detected ONLY by polling on the next tick.
	writeBinary(v0210Script)
	f.clock.advance(15 * time.Second)
	_ = stream4.until(t, func(fr fanin.Frame) bool { return fr.Type == "resync" && fr.Tool == domain.ToolSanho })
	stream4.close()
	f.remote.request(t, "/gul.v2.Cockpit/Watch", map[string]any{"tool": "sanho", "workspace": root, "focus": "focused"}, http.StatusBadRequest, nil)
}
