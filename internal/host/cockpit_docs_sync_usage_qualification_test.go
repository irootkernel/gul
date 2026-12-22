//go:build unix

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	configstore "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/testutil"
	"github.com/rootkernel/gul/test/acceptance/gaebokchifixture"
	"github.com/rootkernel/gul/test/acceptance/sanhofixture"
)

const e24ListWorktrees = "/gul.v2.Cockpit/ListWorktrees"

func TestCockpitSanhoV0210Qualification(t *testing.T) {
	sanho := sanhofixture.Open(t)
	f := e24Platform(t, sanho.Registration.CLI.Environment["HOME"])
	repo := sanho.NewRepository(t, filepath.Join(f.root, "Workspace"))
	app, sub := f.register(t, "app"), f.register(t, "app/sub")
	unmanaged, standalone := f.register(t, "unmanaged"), f.register(t, "never-fetched")
	sanho.BeginObservation(t, &repo)

	reg := sanho.Registration.Clone()
	trace := e24RecordCLI(t, sanho.Root, &reg)
	reg.WorkspaceIDs = []string{app, sub, unmanaged}
	e24SetTool(t, f, reg.ID, &reg)

	for _, browser := range []platformBrowser{f.local, f.remote} {
		e24Empty(t, browser.invoke(t, e24SanhoRequest(sub, "", "status"), http.StatusOK))
	}
	trace.requireCalls(t, "", "")

	for _, browser := range []platformBrowser{f.local, f.remote} {
		row := platformRow(t, browser.list(t, "sanho", app), domain.ToolSanho, domain.ToolCompatible)
		if row.GetPollingEnabled() {
			t.Fatal("Sanho v0.2.10 fallback must report polling_enabled=false")
		}
		inventory := e24Worktrees(t, browser, app)
		if len(inventory.Worktrees) != 5 {
			t.Fatalf("Sanho fixture inventory has %d worktrees", len(inventory.Worktrees))
		}
		browser.request(t, platformWatch, map[string]string{"tool": "sanho", "workspace": app}, http.StatusBadRequest, nil)
		stream := browser.openCockpitWatch(t, map[string]string{"workspace": app}, 5*time.Second)
		f.clock.advance(15 * time.Minute)
		stream.close()
	}
	e25RequireSanhoFallbackProbe(t, trace)

	for i, browser := range []platformBrowser{f.local, f.remote} {
		t.Logf("Sanho ingress %s", []string{"Mac-local", "remote"}[i])
		inventory := e24Worktrees(t, browser, app)
		for _, row := range inventory.Worktrees {
			if row.Branch == nil {
				t.Fatal("fixture lost its worktree branch label")
			}
			name := *row.Branch
			want, ok := map[string][2]int{"main": {0, 0}, "behind": {1, 0}, "ahead": {0, 1}, "unknown": {0, 0}, "blocked": {1, 0}}[name]
			if !ok {
				t.Fatal("unexpected fixture worktree")
			}
			ref := string(row.WorktreeRef)
			for _, op := range []string{"status", "log", "preview", "sync --inspect"} {
				body := browser.invoke(t, e24SanhoRequest(app, ref, op), http.StatusOK)
				e24Private(t, body, "workspace_id", "actor_email", sanhofixture.ActorEmail, f.root, sanho.Root, repo.CanonicalURL)
				result := e24Observed(t, body, "")
				doc := podwayJSON[map[string]json.RawMessage](t, result.Data)
				switch op {
				case "status":
					e24SanhoStatus(t, doc, name, repo.CanonicalHead, want)
				case "log":
					log := podwayJSON[struct {
						Entries []struct{ Subject string }
					}](t, result.Data)
					if len(log.Entries) != 2 || !strings.Contains(log.Entries[0].Subject, sanhofixture.DisplayText) {
						t.Fatal("Sanho log lost its display canary or canonical history")
					}
					e24Escaped(t, body)
				case "preview":
					if name == "blocked" && (string(doc["blocked"]) != "true" || string(doc["verdict"]) != `"sync_required"` ||
						!bytes.Contains(doc["conflicts"], []byte("conflict.md"))) {
						t.Fatalf("blocked preview did not report the fixture conflict (blocked=%s verdict=%s)", doc["blocked"], doc["verdict"])
					}
				case "sync --inspect":
					if string(doc["state"]) != `"none"` {
						t.Fatalf("unexpected sync inspection state %s", doc["state"])
					}
				}
			}
		}
		outside := e24Worktrees(t, browser, unmanaged)
		e24Empty(t, browser.invoke(t, e24SanhoRequest(unmanaged, string(outside.CurrentWorktreeRef), "status"), http.StatusOK))
	}
	calls := trace.calls(t)
	wantByCWD := map[string]int{"/": 2, repo.Unmanaged: 2}
	for _, dir := range repo.Worktrees {
		wantByCWD[dir] = 8
	}
	for _, call := range calls {
		op := strings.Join(call.argv, " ")
		if _, ok := wantByCWD[call.cwd]; !ok || call.cwd == "/" && op != "version --json" && op != "version --contract --json" {
			t.Fatal("Sanho executed outside an approved cwd")
		}
		wantByCWD[call.cwd]--
		switch op {
		case "version --contract --json", "version --json", "status --json", "log --max-count 50 --json", "preview --json", "sync --inspect --json":
		default:
			t.Fatal("Sanho invocation left its read-only argv allowlist")
		}
		e24Environment(t, call.env, reg.CLI.Environment)
	}
	for _, remaining := range wantByCWD {
		if remaining != 0 {
			t.Fatal("unexpected per-worktree process count")
		}
	}
	nativeStatus := e24FindCall(t, calls, repo.Root, "status --json")
	for _, canary := range []string{"gul-qualification:" + repo.Root, sanhofixture.ActorEmail, repo.CanonicalURL} {
		if !bytes.Contains(nativeStatus.body, []byte(canary)) {
			t.Fatal("native Sanho status did not contain a required privacy canary")
		}
	}
	nativeLog := e24FindCall(t, calls, repo.Root, "log --max-count 50 --json")
	if !bytes.Contains(nativeLog.body, []byte(filepath.Join(sanho.Root, "private-log-path"))) {
		t.Fatal("native Sanho log did not contain its host-path canary")
	}

	soloReg := repo.StandaloneRegistration
	soloReg.Locator.Path = reg.Locator.Path
	soloReg.WorkspaceIDs = []string{standalone}
	e24SetTool(t, f, soloReg.ID, &soloReg)
	for _, browser := range []platformBrowser{f.local, f.remote} {
		inventory := e24Worktrees(t, browser, standalone)
		body := browser.invoke(t, e24SanhoRequest(standalone, string(inventory.CurrentWorktreeRef), "status"), http.StatusOK)
		e24Private(t, body, "workspace_id", "actor_email", sanhofixture.ActorEmail, sanho.Root, f.root, repo.NeverFetchedURL)
		doc := podwayJSON[map[string]json.RawMessage](t, e24Observed(t, body, "").Data)
		canonical := podwayJSON[map[string]json.RawMessage](t, doc["canonical"])
		relation := podwayJSON[map[string]json.RawMessage](t, doc["relation"])
		if string(doc["siblings"]) != "[]" || string(doc["base"]) != "null" || string(relation["known"]) != "false" ||
			string(canonical["fetched_ever"]) != "false" || string(canonical["empty"]) != "true" || string(canonical["head"]) != `""` {
			t.Fatal("unfetched standalone status lost its empty or validity signals")
		}
	}
	standaloneReads := 0
	for _, call := range trace.calls(t) {
		if call.cwd == repo.NeverFetched {
			standaloneReads++
			if !slices.Equal(call.argv, []string{"status", "--json"}) || call.exit != "0" {
				t.Fatal("standalone fixture ran an unexpected native observation")
			}
			e24Environment(t, call.env, soloReg.CLI.Environment)
		}
	}
	if standaloneReads != 2 {
		t.Fatal("expected one standalone native status per ingress")
	}
	sanho.AssertReadOnlyGit(t, repo)
}

func TestCockpitSanhoEPIC004Qualification(t *testing.T) {
	sanho := sanhofixture.OpenEPIC004(t)
	f := e24Platform(t, sanho.Registration.CLI.Environment["HOME"])
	repo := sanho.NewRepository(t, filepath.Join(f.root, "Workspace"))
	app, sub := f.register(t, "app"), f.register(t, "app/sub")
	unmanaged := f.register(t, "unmanaged")
	sanho.BeginObservation(t, &repo)

	reg := sanho.Registration.Clone()
	trace := e24RecordCLI(t, sanho.Root, &reg)
	reg.WorkspaceIDs = []string{app, sub, unmanaged}
	e24SetTool(t, f, reg.ID, &reg)

	for _, browser := range []platformBrowser{f.local, f.remote} {
		row := platformRow(t, browser.list(t, "sanho", app), domain.ToolSanho, domain.ToolCompatible)
		if !row.GetPollingEnabled() {
			t.Fatal("sanho-epic004 must report polling_enabled=true")
		}
	}
	trace.requireCalls(t, "/", "version --contract --json")

	// Verify -C <worktree-root> reads from neutral /, privacy redaction, and healthy siblings_status.
	var mainRef, behindRef string
	for _, browser := range []platformBrowser{f.local, f.remote} {
		inventory := e24Worktrees(t, browser, app)
		if len(inventory.Worktrees) != 5 {
			t.Fatalf("Sanho EPIC-004 inventory has %d worktrees", len(inventory.Worktrees))
		}
		for _, row := range inventory.Worktrees {
			if row.Branch == nil {
				t.Fatal("fixture lost worktree branch")
			}
			ref := string(row.WorktreeRef)
			switch *row.Branch {
			case "main":
				mainRef = ref
			case "behind":
				behindRef = ref
			}
			for _, op := range []string{"status", "log", "preview", "sync --inspect"} {
				body := browser.invoke(t, e24SanhoRequest(app, ref, op), http.StatusOK)
				e24Private(t, body, "workspace_id", "actor_email", sanhofixture.ActorEmail, f.root, sanho.Root, repo.CanonicalURL)
				result := e24Observed(t, body, "")
				doc := podwayJSON[map[string]json.RawMessage](t, result.Data)
				if op == "status" {
					if string(doc["siblings_status"]) != `{"known":true,"reason":null}` {
						t.Fatalf("%s healthy siblings_status = %s", *row.Branch, doc["siblings_status"])
					}
				}
			}
		}
	}
	for _, call := range trace.calls(t) {
		if call.cwd != "/" {
			t.Fatalf("sanho-epic004 ran outside neutral /: cwd=%q argv=%q", call.cwd, call.argv)
		}
		if len(call.argv) >= 2 && call.argv[0] == "-C" {
			if !slices.Contains(slices.Collect(maps.Values(repo.Worktrees)), call.argv[1]) {
				t.Fatalf("sanho-epic004 -C targeted unexpected path: %q", call.argv)
			}
		} else if !slices.Equal(call.argv, []string{"version", "--contract", "--json"}) {
			t.Fatalf("unexpected sanho-epic004 argv: %q", call.argv)
		}
		e24Environment(t, call.env, reg.CLI.Environment)
	}

	// Verify live visibility-gated Watch polling with focused 15s / unfocused 60s / hidden pause.
	stream := f.remote.openCockpitWatch(t, map[string]any{
		"tool":          "sanho",
		"workspace":     app,
		"worktree_ref":  mainRef,
		"worktree_refs": []string{mainRef, behindRef},
		"focus":         "focused",
	}, 15*time.Second)
	stream.forbid = []string{"workspace_id", "actor_email", sanhofixture.ActorEmail, sanho.Root, repo.CanonicalURL}
	seenRefs := map[string]bool{}
	for len(seenRefs) < 2 {
		frame := stream.until(t, func(fr fanin.Frame) bool { return fr.Type == "snapshot" && fr.Tool == domain.ToolSanho })
		if frame.WorktreeRef != "" {
			seenRefs[string(frame.WorktreeRef)] = true
		}
		raw, err := json.Marshal(frame.Data)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(raw, []byte(`"siblings_status":{"known":true,"reason":null}`)) {
			t.Fatalf("Watch snapshot missing healthy siblings_status: %s", raw)
		}
	}
	countReadsFor := func(worktreeRoot string) int {
		n := 0
		for _, c := range trace.calls(t) {
			if len(c.argv) >= 3 && c.argv[0] == "-C" && c.argv[1] == worktreeRoot && c.argv[2] == "status" {
				n++
			}
		}
		return n
	}
	mainBefore, behindBefore := countReadsFor(repo.Worktrees["main"]), countReadsFor(repo.Worktrees["behind"])
	f.clock.advance(15 * time.Second)
	platformEventually(t, func() bool { return countReadsFor(repo.Worktrees["main"]) > mainBefore })
	if countReadsFor(repo.Worktrees["behind"]) != behindBefore {
		t.Fatal("unfocused worktree polled at 15s focused cadence")
	}
	// Pause polling when hidden.
	f.remote.focus(t, stream, fanin.Hidden)
	time.Sleep(50 * time.Millisecond)
	mainHidden, behindHidden := countReadsFor(repo.Worktrees["main"]), countReadsFor(repo.Worktrees["behind"])
	f.clock.advance(5 * time.Minute)
	time.Sleep(100 * time.Millisecond)
	if countReadsFor(repo.Worktrees["main"]) != mainHidden || countReadsFor(repo.Worktrees["behind"]) != behindHidden {
		t.Fatal("hidden Watch still polled Sanho")
	}
	stream.close()

	// Verify siblings_status registry_backup and registry_unreadable end-to-end with byte-for-byte unchanged SANHO_HOME.
	sanhoHome := reg.CLI.Environment["SANHO_HOME"]
	statePath := filepath.Join(sanhoHome, "state.json")
	bakPath := filepath.Join(sanhoHome, "state.json.bak")
	origState, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bakPath, origState, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, []byte("{corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	beforeBackup := sanhofixture.SnapshotHome(t, sanhoHome)
	backupBody := f.remote.invoke(t, e24SanhoRequest(app, mainRef, "status"), http.StatusOK)
	sanhofixture.AssertHomeUnchanged(t, beforeBackup)
	backupDoc := podwayJSON[map[string]json.RawMessage](t, e24Observed(t, backupBody, "").Data)
	if string(backupDoc["siblings_status"]) != `{"known":true,"reason":"registry_backup"}` {
		t.Fatalf("expected registry_backup, got %s", backupDoc["siblings_status"])
	}

	if err := os.Remove(bakPath); err != nil {
		t.Fatal(err)
	}
	beforeUnreadable := sanhofixture.SnapshotHome(t, sanhoHome)
	unreadableBody := f.remote.invoke(t, e24SanhoRequest(app, mainRef, "status"), http.StatusOK)
	sanhofixture.AssertHomeUnchanged(t, beforeUnreadable)
	unreadableDoc := podwayJSON[map[string]json.RawMessage](t, e24Observed(t, unreadableBody, "").Data)
	if string(unreadableDoc["siblings_status"]) != `{"known":false,"reason":"registry_unreadable"}` {
		t.Fatalf("expected registry_unreadable, got %s", unreadableDoc["siblings_status"])
	}
	sanho.AssertReadOnlyGit(t, repo)
}

func TestCockpitSanhoDevIncompatible(t *testing.T) {
	sanho := sanhofixture.OpenDev(t)
	f := e24Platform(t, sanho.Registration.CLI.Environment["HOME"])
	app := f.register(t, ".")
	reg := sanho.Registration.Clone()
	reg.WorkspaceIDs = []string{app}
	e24SetTool(t, f, reg.ID, &reg)

	for _, browser := range []platformBrowser{f.local, f.remote} {
		row := platformRow(t, browser.list(t, "sanho", app), domain.ToolSanho, domain.ToolIncompatible)
		if row.GetPollingEnabled() {
			t.Fatal("incompatible sanho-dev must report polling_enabled=false")
		}
		platformStaticError(t, browser.invoke(t, e24SanhoRequest(app, "", "status"), http.StatusConflict), "incompatible", contracts.ActionIncompatible)
	}
}

func TestCockpitGaebokchiV011Incompatible(t *testing.T) {
	usage := gaebokchifixture.New(t, gaebokchifixture.Complete)
	f := e24Platform(t, usage.Registration.CLI.Environment["HOME"])
	e24SetTool(t, f, domain.ToolGaebokchi, &usage.Registration)

	for _, browser := range []platformBrowser{f.local, f.remote} {
		platformRow(t, browser.list(t, "gaebokchi", ""), domain.ToolGaebokchi, domain.ToolIncompatible)
		platformStaticError(t, browser.invoke(t, e24UsageRequest(""), http.StatusConflict), "incompatible", contracts.ActionIncompatible)
		platformStaticError(t, browser.invoke(t, e24UsageRequest("snapshot"), http.StatusConflict), "incompatible", contracts.ActionIncompatible)
	}
	if calls := usage.Calls(t); len(calls) != 0 {
		t.Fatalf("incompatible gaebokchi-v0.1.1 invoked providers: %v", calls)
	}
}

func TestCockpitGaebokchiEPIC016Qualification(t *testing.T) {
	gaebokchifixture.RequireEPIC016Binary(t)
	t.Run("NativeSnapshots", e24UsageNative)
	t.Run("SIGINT130", e24UsageSignal)
	t.Run("DeadlineGrace143AndNoDocument", e24UsageDeadlines)
	t.Run("Busy", func(t *testing.T) { e24UsageBusy(t, true) })
	t.Run("RemoteDeniedWhileBusy", func(t *testing.T) { e24UsageBusy(t, false) })
	t.Run("RemoteCooldown", e24UsageCooldown)
	t.Run("SyntheticUnknownStatus", e24UsageUnknownStatus)
}

func TestDeployInt_CockpitE24R225(t *testing.T) {
	testutil.RequireDeploy(t)
	sanho := sanhofixture.OpenEPIC004(t)
	usage := gaebokchifixture.NewEPIC016(t, gaebokchifixture.Complete)
	f := e24Platform(t, sanho.Registration.CLI.Environment["HOME"])
	sanho.NewRepository(t, filepath.Join(f.root, "Workspace"))
	app := f.register(t, "app")
	sanhoReg := sanho.Registration.Clone()
	sanhoReg.WorkspaceIDs = []string{app}
	e24SetTool(t, f, sanhoReg.ID, &sanhoReg)
	e24SetTool(t, f, usage.Registration.ID, &usage.Registration)
	prior := e24Observed(t, f.local.invoke(t, e24UsageRequest(""), http.StatusOK), "ready")

	for _, removed := range []domain.ToolRegistration{sanhoReg, usage.Registration} {
		for _, removal := range []struct {
			label  string
			reg    *domain.ToolRegistration
			health domain.ToolHealth
		}{
			{"Removed", nil, domain.ToolUnregistered},
			{"Disabled", e24Disabled(removed), domain.ToolUnavailable},
		} {
			t.Run(string(removed.ID)+"/"+removal.label, func(t *testing.T) {
				e24SetTool(t, f, removed.ID, removal.reg)
				platformRow(t, f.local.list(t, string(removed.ID), ""), removed.ID, removal.health)
				if removed.ID == domain.ToolSanho {
					platformStaticError(t, f.remote.invoke(t, e24SanhoRequest(app, "", "status"), http.StatusForbidden), "denied", contracts.ActionDenied)
					f.remote.request(t, e24ListWorktrees, map[string]string{"tool": "sanho", "workspace": app}, http.StatusForbidden, nil)
					platformRow(t, f.remote.list(t, "gaebokchi", ""), domain.ToolGaebokchi, domain.ToolCompatible)
					e24SameSnapshot(t, e24Observed(t, f.remote.invoke(t, e24UsageRequest("snapshot"), http.StatusOK), "ready"), prior)
					before := len(usage.Calls(t))
					prior = e24Observed(t, f.local.invoke(t, e24UsageRequest(""), http.StatusOK), "ready")
					if len(usage.Calls(t)) != before+2 {
						t.Fatal("Usage refresh did not invoke both providers after Sanho loss")
					}
				} else {
					for _, op := range []string{"snapshot", ""} {
						platformStaticError(t, f.remote.invoke(t, e24UsageRequest(op), http.StatusForbidden), "denied", contracts.ActionDenied)
					}
					platformRow(t, f.remote.list(t, "sanho", app), domain.ToolSanho, domain.ToolCompatible)
					inventory := e24Worktrees(t, f.remote, app)
					e24Observed(t, f.remote.invoke(t, e24SanhoRequest(app, string(inventory.CurrentWorktreeRef), "status"), http.StatusOK), "")
				}
			})
			e24SetTool(t, f, removed.ID, &removed)
		}
	}
}

func e24SanhoStatus(t *testing.T, doc map[string]json.RawMessage, branch, head string, want [2]int) {
	t.Helper()
	canonical := podwayJSON[struct {
		Head    string
		Empty   bool
		Fetched bool `json:"fetched_ever"`
		Age     *int `json:"data_age_seconds"`
	}](t, doc["canonical"])
	relation := podwayJSON[struct {
		Known         *bool
		Behind, Ahead *int
	}](t, doc["relation"])
	if canonical.Head != head || canonical.Empty || !canonical.Fetched || canonical.Age == nil || *canonical.Age < 0 ||
		relation.Known == nil || *relation.Known != (branch != "unknown") {
		t.Fatalf("%s: incorrect canonical or relation validity", branch)
	}
	if *relation.Known && (relation.Behind == nil || relation.Ahead == nil ||
		*relation.Behind != want[0] || *relation.Ahead != want[1]) {
		t.Fatalf("%s: wrong behind/ahead counters, want %v", branch, want)
	}
	for field, known := range map[string]bool{"publication": branch != "unknown", "working_copy": true} {
		value := podwayJSON[struct{ Known *bool }](t, doc[field])
		if value.Known == nil || *value.Known != known {
			t.Fatalf("%s: wrong %s validity", branch, field)
		}
	}
	preview := podwayJSON[struct {
		Known, Clean *bool
		Conflicts    []string
	}](t, doc["sync_preview"])
	if preview.Known == nil || branch == "unknown" && *preview.Known ||
		branch == "blocked" && (!*preview.Known || preview.Clean == nil || *preview.Clean || !slices.Contains(preview.Conflicts, "docs/conflict.md")) {
		t.Fatalf("%s: wrong sync preview validity or conflict", branch)
	}
	siblings := podwayJSON[[]map[string]json.RawMessage](t, doc["siblings"])
	if len(siblings) == 0 {
		t.Fatal("shared Sanho registry returned no siblings")
	}
	for _, sibling := range siblings {
		if len(sibling) != 5 {
			t.Fatal("unexpected sibling field count")
		}
		for _, key := range []string{"base_commit", "base_tree", "vs_mine", "vs_head", "last_updated_at"} {
			if sibling[key] == nil {
				t.Fatalf("sibling lost allowlisted field %s", key)
			}
		}
	}
}

func e24UsageNative(t *testing.T) {
	f, usage, trace := e24UsageFixture(t, gaebokchifixture.Complete, true)
	for _, browser := range []platformBrowser{f.local, f.remote} {
		platformRow(t, browser.list(t, "gaebokchi", ""), domain.ToolGaebokchi, domain.ToolCompatible)
		e24Empty(t, browser.invoke(t, e24UsageRequest("snapshot"), http.StatusOK))
	}
	trace.requireCalls(t, "/", "version --json")
	if len(usage.Calls(t)) != 0 {
		t.Fatal("health or cold snapshot started a provider")
	}

	for _, browser := range []platformBrowser{f.local, f.remote} {
		body := browser.invoke(t, e24UsageRequest(""), http.StatusOK)
		e24UsageCanary(t, usage, body)
		rows := e24UsageRows(t, e24Observed(t, body, "ready"))
		e24UsageRow(t, rows, "codex", "ok", 37)
		e24UsageRow(t, rows, "grok", "ok", 33)
		if rows["codex"].Period == nil || *rows["codex"].Period != "weekly" || rows["codex"].ResetAt == nil || *rows["codex"].ResetAt != "2026-09-26T08:36:14Z" ||
			rows["grok"].Period == nil || *rows["grok"].Period != "weekly" || rows["grok"].ResetAt == nil || *rows["grok"].ResetAt != "2026-09-26T15:52:30Z" {
			t.Fatalf("EPIC-016 period/reset_at mismatch: %+v", rows)
		}
	}
	nativeReady := 0
	for _, call := range trace.calls(t) {
		if call.exit == "0" && slices.Equal(call.argv, []string{"--json"}) {
			nativeReady++
			if !bytes.Contains(call.body, []byte(filepath.Join(usage.Root, "home", "private-account-path"))) {
				t.Fatal("native Gaebokchi output lacked its account path canary")
			}
		}
	}
	if nativeReady != 2 || len(usage.Calls(t)) != 4 {
		t.Fatal("expected one complete real query per ingress")
	}
	usage.SetScenario(t, gaebokchifixture.Incomplete)
	partial := e24Observed(t, f.local.invoke(t, e24UsageRequest(""), http.StatusOK), "ready")
	rows := e24UsageRows(t, partial)
	if rows["codex"].Status == "ok" || rows["codex"].Percent != nil {
		t.Fatal("incomplete Codex row lost its failure status")
	}
	e24UsageRow(t, rows, "grok", "not_measured", -1)
	wire := e24NativeUsage(t, trace, 1).body
	native := podwayJSON[struct{ Results []e24UsageValue }](t, wire)
	if len(native.Results) != 2 || native.Results[1].Provider != "grok" || native.Results[1].Status != "ok" ||
		native.Results[1].Percent == nil || *native.Results[1].Percent != 0 {
		t.Fatal("D36 case lacked the native Grok ok/0% input")
	}
	usage.SetScenario(t, gaebokchifixture.InvalidConfig)
	providerCalls := len(usage.Calls(t))
	platformStaticError(t, f.local.invoke(t, e24UsageRequest(""), http.StatusBadGateway), "USAGE_QUERY_FAILED", contracts.ActionOperatorRepair)
	if len(e24NativeUsage(t, trace, 2).body) != 0 || len(usage.Calls(t)) != providerCalls {
		t.Fatal("invalid native configuration yielded stdout or invoked a provider")
	}
	e24SameSnapshot(t, e24Observed(t, f.remote.invoke(t, e24UsageRequest("snapshot"), http.StatusOK), "ready"), partial)
}

func e24UsageSignal(t *testing.T) {
	f, usage, trace := e24UsageFixture(t, gaebokchifixture.BlockedForBusy, true)
	pending := e24StartUsage(t, f.local)
	usage.WaitForQuota(t)
	platformEventually(t, func() bool {
		for name := range usage.ProviderEnvironments(t) {
			if _, id, _ := strings.Cut(name, "."); strings.HasPrefix(name, "grok.") {
				pid, err := strconv.Atoi(id)
				return err == nil && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
			}
		}
		return false
	})
	if err := syscall.Kill(trace.runningPID(t), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	result := e24Observed(t, pending(t), "ready")
	e24NativeUsage(t, trace, 130)
	e24InterruptedRows(t, result)
	e24SameSnapshot(t, e24Observed(t, f.remote.invoke(t, e24UsageRequest("snapshot"), http.StatusOK), "ready"), result)
}

func e24UsageDeadlines(t *testing.T) {
	f, usage, trace := e24UsageFixture(t, gaebokchifixture.Complete, true)
	reg := usage.Registration
	reg.CLI.DeadlineMillis = 1500
	e24SetTool(t, f, reg.ID, &reg)
	previous := e24Observed(t, f.local.invoke(t, e24UsageRequest(""), http.StatusOK), "ready")
	usage.SetScenario(t, gaebokchifixture.SlowCodex)
	grace := e24Observed(t, f.local.invoke(t, e24UsageRequest(""), http.StatusOK), "timeout")
	e24NativeUsage(t, trace, 143)
	e24InterruptedRows(t, grace)
	if !grace.ObservedAt.After(*previous.ObservedAt) || bytes.Equal(grace.Data, previous.Data) {
		t.Fatal("SIGTERM grace did not supply new data and time")
	}
	e24SameSnapshot(t, e24Observed(t, f.remote.invoke(t, e24UsageRequest("snapshot"), http.StatusOK), "ready"), grace)

	usage.SetScenario(t, gaebokchifixture.HangNoOutput)
	pending := e24StartUsage(t, f.local)
	usage.WaitForQuota(t)
	pid := trace.runningPID(t)
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	resumeOnFailure := true
	t.Cleanup(func() {
		if resumeOnFailure {
			_ = syscall.Kill(pid, syscall.SIGCONT)
		}
	})
	usage.ReleaseQuota(t) // Provider owns a separate process group. Let it exit before Gul kills the stopped CLI.
	body := pending(t)
	resumeOnFailure = false
	e24SameSnapshot(t, e24Observed(t, body, "timeout"), grace)
	e24SameSnapshot(t, e24Observed(t, f.remote.invoke(t, e24UsageRequest("snapshot"), http.StatusOK), "ready"), grace)
	unfinished := 0
	for _, call := range trace.calls(t) {
		if call.exit == "" {
			unfinished++
			if len(call.body) != 0 {
				t.Fatal("no-document deadline emitted native stdout")
			}
		}
	}
	if unfinished != 1 {
		t.Fatal("expected one group kill before native publication")
	}
}

func e24UsageBusy(t *testing.T, remote bool) {
	t.Helper()
	f, usage, _ := e24UsageFixture(t, gaebokchifixture.BlockedForBusy, remote)
	pending := e24StartUsage(t, f.local)
	usage.WaitForQuota(t)
	platformEventually(t, func() bool { return len(usage.Calls(t)) == 2 })
	status, code, class := http.StatusTooManyRequests, "busy", contracts.ActionUnavailable
	if !remote {
		status, code, class = http.StatusForbidden, "denied", contracts.ActionDenied
	}
	platformStaticError(t, f.remote.invoke(t, e24UsageRequest(""), status), code, class)
	if len(usage.Calls(t)) != 2 {
		t.Fatal("parallel refresh started another provider")
	}
	usage.ReleaseQuota(t)
	e24Observed(t, pending(t), "ready")
}

func e24UsageCooldown(t *testing.T) {
	f, usage, _ := e24UsageFixture(t, gaebokchifixture.Complete, true)
	first := e24Observed(t, f.remote.invoke(t, e24UsageRequest(""), http.StatusOK), "ready")
	f.clock.advance(5*time.Minute - time.Second)
	resp, err := f.remote.post(t.Context(), t, platformInvoke, e24UsageRequest(""), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusTooManyRequests ||
		resp.Header.Get("X-Gul-Usage-Fetched-At") != first.ObservedAt.Format(time.RFC3339) {
		t.Fatalf("incorrect remote cooldown status or fetch-time header: HTTP %d, %v", resp.StatusCode, err)
	}
	platformStaticError(t, body, "usage_cooldown", contracts.ActionUnavailable)
	if len(usage.Calls(t)) != 2 {
		t.Fatal("cooldown attempted a provider query")
	}
	f.clock.advance(time.Second)
	e24Observed(t, f.remote.invoke(t, e24UsageRequest(""), http.StatusOK), "ready")
	if len(usage.Calls(t)) != 4 {
		t.Fatal("refresh at the five-minute boundary did not query both providers")
	}
}

func e24UsageUnknownStatus(t *testing.T) {
	f, usage, trace := e24UsageFixture(t, gaebokchifixture.Complete, true)
	// v0.1.1 only emits its closed status set. Supply a future wire row at
	// the subprocess boundary and exercise the same authenticated Invoke.
	const future = `{"results":[{"target_id":"fixture","provider":"codex","account":"fixture","status":"fixture_future","used_percent":90}]}`
	e24Write(t, filepath.Join(string(trace), "synthetic"), future, 0600)
	result := e24Observed(t, f.remote.invoke(t, e24UsageRequest(""), http.StatusOK), "ready")
	e24UsageRow(t, e24UsageRows(t, result), "codex", "unknown_status", -1)
	if len(usage.Calls(t)) != 0 {
		t.Fatal("synthetic status input started a provider")
	}
	t.Log("unknown_status input was a test-only wire document")
}

func e24Platform(t *testing.T, isolatedHome string) *platformFixture {
	t.Helper()
	t.Setenv("HOME", isolatedHome)
	var root, sockets string
	t.Cleanup(func() {
		if root != "" {
			if err := os.RemoveAll(root); err != nil {
				t.Errorf("remove E24 Host fixture: %v", err)
			}
		}
		for _, path := range []string{root, filepath.Join(sockets, "d.sock"), filepath.Join(sockets, "s.sock"), sockets} {
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("E24 Host fixture path did not reach ENOENT: %v", err)
			}
		}
	})
	c := config(t)
	root, sockets = filepath.Dir(c.DataDirectory), platformSockets(t)
	return platformConfigured(t, c, sockets, "", nil)
}

func e24SetTool(t *testing.T, f *platformFixture, id domain.ToolID, reg *domain.ToolRegistration) {
	t.Helper()
	store := f.host.cockpitTools.store
	current, err := store.Get()
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Update(current.Revision, func(record *configstore.Record) error {
		if record.Tools == nil {
			record.Tools = make(map[domain.ToolID]domain.ToolRegistration)
		}
		if reg == nil {
			delete(record.Tools, id)
		} else {
			record.Tools[id] = reg.Clone()
		}
		return nil
	})
	if err != nil {
		t.Fatalf("update %s qualification registration: %v", id, err)
	}
}

func e24Disabled(reg domain.ToolRegistration) *domain.ToolRegistration {
	reg.Enabled = false
	return &reg
}

func e24Worktrees(t *testing.T, b platformBrowser, workspace string) router.Worktrees {
	t.Helper()
	body := b.request(t, e24ListWorktrees, map[string]string{"tool": "sanho", "workspace": workspace}, http.StatusOK, nil)
	inventory := podwayJSON[router.Worktrees](t, body)
	if inventory.Workspace != workspace || inventory.CurrentWorktreeRef == "" {
		t.Fatal("ListWorktrees returned no current worktree ref")
	}
	return inventory
}

func e24SanhoRequest(workspace, ref, op string) router.Request {
	return router.Request{Tool: domain.ToolSanho, Workspace: workspace, WorktreeRef: ref, Operation: op}
}

func e24UsageRequest(op string) router.Request {
	return router.Request{Tool: domain.ToolGaebokchi, Operation: op}
}

func e24Empty(t *testing.T, body []byte) {
	t.Helper()
	if !bytes.Equal(bytes.TrimSpace(body), []byte(`{"state":"empty"}`)) {
		t.Fatal("expected the empty browser response")
	}
}

func e24Observed(t *testing.T, body []byte, state string) router.Result {
	t.Helper()
	result := podwayJSON[router.Result](t, body)
	if result.State != state || result.Data == nil || result.ObservedAt == nil ||
		result.ObservedAt.IsZero() || result.ObservedAt.Location() != time.UTC {
		t.Fatalf("expected a UTC observation and data for browser state %q, got %q (has data=%t)",
			state, result.State, result.Data != nil)
	}
	return result
}

func e24Private(t *testing.T, body []byte, forbidden ...string) {
	t.Helper()
	for _, marker := range forbidden {
		if bytes.Contains(body, []byte(marker)) {
			t.Fatal("browser JSON contained a native-only field or privacy canary")
		}
	}
}

func e24Escaped(t *testing.T, body []byte) {
	t.Helper()
	if bytes.Contains(body, []byte("<script>")) || !bytes.Contains(body, []byte(`\u003cscript\u003e`)) {
		t.Fatal("display canary did not cross the browser wire as escaped JSON")
	}
}

const e24AmbientCanary = "e24-must-not-reach-a-provider"

func e24UsageFixture(t *testing.T, scenario gaebokchifixture.Scenario, remote bool) (*platformFixture, gaebokchifixture.Fixture, e24Trace) {
	t.Helper()
	for _, key := range []string{"DOLGORAE_ACTOR_TOKEN", "AQUARIUM_CONTEXT", "OPENAI_API_KEY", "XAI_API_KEY"} {
		t.Setenv(key, e24AmbientCanary)
	}
	usage := gaebokchifixture.NewEPIC016(t, scenario)
	f := e24Platform(t, usage.Registration.CLI.Environment["HOME"])
	usage.Registration.Remote = remote
	trace := e24RecordCLI(t, usage.Root, &usage.Registration)
	e24SetTool(t, f, domain.ToolGaebokchi, &usage.Registration)
	t.Cleanup(func() {
		for _, call := range trace.calls(t) {
			argv := strings.Join(call.argv, " ")
			if call.cwd != "/" || argv != "version --json" && argv != "--json" {
				t.Error("Gaebokchi left its neutral cwd or argv allowlist")
			}
			e24Environment(t, call.env, usage.Registration.CLI.Environment)
		}
		for name, env := range usage.ProviderEnvironments(t) {
			provider, _, _ := strings.Cut(name, ".")
			want := map[string]string{
				"HOME":   usage.Registration.CLI.Environment["HOME"],
				"TMPDIR": usage.Registration.CLI.Environment["TMPDIR"],
				"PATH":   usage.Registration.CLI.Environment["PATH"],
			}
			switch provider {
			case "codex":
				want["CODEX_HOME"] = filepath.Join(want["HOME"], "codex")
			case "grok":
				want["GROK_HOME"] = filepath.Join(want["HOME"], "grok")
			default:
				t.Fatal("unexpected fake provider")
			}
			e24Environment(t, env, want)
		}
	})
	return f, usage, trace
}

func e24Environment(t *testing.T, env []string, want map[string]string) {
	t.Helper()
	got := make(map[string]string)
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || strings.Contains(value, e24AmbientCanary) {
			t.Fatal("native command had malformed environment or received an ambient credential canary")
		}
		switch key {
		case "PWD", "SHLVL", "_":
			// Shell bookkeeping from the recorder or the fake provider script.
		default:
			got[key] = value
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("native environment differs from the declared fixture (got keys %v, want keys %v)",
			slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
}

type e24UsageValue struct {
	Provider, Account, Status string
	Percent                   *float64 `json:"used_percent"`
	Period                    *string  `json:"period"`
	ResetAt                   *string  `json:"reset_at"`
}

func e24UsageRows(t *testing.T, result router.Result) map[string]e24UsageValue {
	t.Helper()
	doc := podwayJSON[struct{ Results []json.RawMessage }](t, result.Data)
	rows := make(map[string]e24UsageValue)
	for _, raw := range doc.Results {
		fields := podwayJSON[map[string]json.RawMessage](t, raw)
		row := podwayJSON[e24UsageValue](t, raw)
		if bytes.Equal(fields["reset_at"], []byte("null")) {
			t.Fatal("null reset_at must be omitted from browser DTO")
		}
		if row.Status != "ok" && fields["used_percent"] != nil {
			t.Fatalf("%s row reported a percentage for %s", row.Provider, row.Status)
		}
		rows[row.Provider] = row
	}
	if len(rows) == 0 || len(rows) != len(doc.Results) {
		t.Fatal("usage returned no rows or repeated a fixture provider")
	}
	return rows
}

func e24UsageRow(t *testing.T, rows map[string]e24UsageValue, provider, status string, percent float64) {
	t.Helper()
	row := rows[provider]
	if row.Status != status || percent < 0 && row.Percent != nil ||
		percent >= 0 && (row.Percent == nil || *row.Percent != percent) {
		t.Fatalf("%s: want status %s and percentage %g (-1 means omitted), got %s", provider, status, percent, row.Status)
	}
}

func e24InterruptedRows(t *testing.T, result router.Result) {
	t.Helper()
	rows := e24UsageRows(t, result)
	e24UsageRow(t, rows, "codex", "cancelled", -1)
	e24UsageRow(t, rows, "grok", "ok", 33)
}

func e24SameSnapshot(t *testing.T, got, previous router.Result) {
	t.Helper()
	if !bytes.Equal(got.Data, previous.Data) || !got.ObservedAt.Equal(*previous.ObservedAt) {
		t.Fatal("Usage changed the cached data or fetch time")
	}
}

func e24UsageCanary(t *testing.T, fixture gaebokchifixture.Fixture, body []byte) {
	t.Helper()
	e24Private(t, body, fixture.Root, "private-account-path", e24AmbientCanary)
	e24Escaped(t, body)
	rows := e24UsageRows(t, e24Observed(t, body, "ready"))
	if !strings.Contains(rows["codex"].Account, gaebokchifixture.DisplayText) {
		t.Fatal("Gaebokchi account lost the decoded display canary")
	}
}

// e24StartUsage retains the HTTP request while the owning test controls the
// quota gate. Its cleanup also joins the request on a failed assertion.
func e24StartUsage(t *testing.T, b platformBrowser) func(*testing.T) []byte {
	t.Helper()
	type reply struct {
		status int
		body   []byte
		err    error
	}
	// The ordinary fixture client times out after three seconds. A stopped
	// CLI needs its registered deadline and the full SIGTERM grace interval.
	client := *b.client
	client.Timeout = 0
	b.client = &client
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	done := make(chan struct{})
	var out reply
	t.Cleanup(func() {
		cancel()
		<-done
	})
	go func() {
		defer close(done)
		response, err := b.post(ctx, t, platformInvoke, e24UsageRequest(""), nil)
		if err != nil {
			out.err = err
			return
		}
		defer response.Body.Close()
		out.status = response.StatusCode
		out.body, out.err = io.ReadAll(response.Body)
	}()
	return func(t *testing.T) []byte {
		t.Helper()
		<-done
		cancel()
		if out.err != nil || out.status != http.StatusOK {
			t.Fatalf("running usage refresh returned HTTP %d: %v", out.status, out.err)
		}
		return out.body
	}
}

type e24Trace string

type e24Call struct {
	cwd, exit string
	argv, env []string
	body      []byte
	pid       int
}

func e24RecordCLI(t *testing.T, root string, reg *domain.ToolRegistration) e24Trace {
	t.Helper()
	records := filepath.Join(root, "native-calls")
	platformMkdir(t, records)
	wrapper := filepath.Join(root, "record-cli")
	binary := reg.Locator.Path
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }
	// The inner shell execs the pinned binary in Gul's CLI process group.
	// The outer shell keeps the native exit and stdout for evidence and
	// forwards the exact document and exit through that same group.
	script := fmt.Sprintf(`#!/bin/sh
record=%s/call.$$
/bin/mkdir "$record" || exit 95
printf '%%s\n' "$PWD" > "$record/cwd"
printf '%%s\n' "$@" > "$record/argv"
/usr/bin/env > "$record/env"
trap ':' TERM
if [ "$*" = "--json" ] && [ -f %s/synthetic ]; then
    /bin/cat %s/synthetic > "$record/stdout"
    code=$?
else
    /bin/sh -c 'printf "%%s\n" "$$" > "$1/pid"; shift; exec "$@"' trace-exec "$record" %s "$@" > "$record/stdout"
    code=$?
fi
printf '%%s\n' "$code" > "$record/exit"
/bin/cat "$record/stdout"
exit "$code"
`, quote(records), quote(records), quote(records), quote(binary))
	e24Write(t, wrapper, script, 0700)
	reg.Locator.Path = wrapper
	trace := e24Trace(records)
	t.Cleanup(func() {
		for _, call := range trace.calls(t) {
			if call.pid > 1 {
				e24WaitExit(t, call.pid)
			}
		}
	})
	return trace
}

func e24WaitExit(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		if time.Now().After(deadline) {
			t.Errorf("owned native CLI PID %d did not exit", pid)
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (trace e24Trace) calls(t *testing.T) []e24Call {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(string(trace), "call.*"))
	if err != nil {
		t.Fatal(err)
	}
	var calls []e24Call
	for _, path := range paths {
		read := func(name string) []byte {
			t.Helper()
			raw, err := os.ReadFile(filepath.Join(path, name))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			return raw
		}
		pid, _ := strconv.Atoi(strings.TrimSpace(string(read("pid"))))
		calls = append(calls, e24Call{
			cwd: strings.TrimSpace(string(read("cwd"))), argv: strings.Split(strings.TrimSpace(string(read("argv"))), "\n"),
			env: strings.Split(strings.TrimSpace(string(read("env"))), "\n"), exit: strings.TrimSpace(string(read("exit"))),
			body: read("stdout"), pid: pid,
		})
	}
	return calls
}

func (trace e24Trace) requireCalls(t *testing.T, cwd, argv string) {
	t.Helper()
	calls := trace.calls(t)
	if argv == "" {
		if len(calls) != 0 {
			t.Fatalf("cold route started %d native CLI commands", len(calls))
		}
		return
	}
	if len(calls) != 1 || calls[0].cwd != cwd || strings.Join(calls[0].argv, " ") != argv || calls[0].exit != "0" {
		t.Fatalf("expected only one successful %s probe, saw %d commands", argv, len(calls))
	}
}

func (trace e24Trace) runningPID(t *testing.T) int {
	t.Helper()
	for _, call := range trace.calls(t) {
		if call.pid > 1 && call.exit == "" && syscall.Kill(call.pid, 0) == nil {
			return call.pid
		}
	}
	t.Fatal("quota gate had no live native Gaebokchi PID")
	return 0
}

func e24FindCall(t *testing.T, calls []e24Call, cwd, argv string) e24Call {
	t.Helper()
	for _, call := range calls {
		if call.cwd == cwd && strings.Join(call.argv, " ") == argv {
			return call
		}
	}
	t.Fatalf("fixture did not reach %s", argv)
	return e24Call{}
}

func e24NativeUsage(t *testing.T, trace e24Trace, exit int) e24Call {
	t.Helper()
	for _, call := range trace.calls(t) {
		if slices.Equal(call.argv, []string{"--json"}) && call.exit == strconv.Itoa(exit) {
			if exit != 2 && !json.Valid(call.body) {
				t.Fatalf("native usage exit %d did not publish a JSON document", exit)
			}
			return call
		}
	}
	t.Fatalf("usage fixture did not record native exit %d", exit)
	return e24Call{}
}

func e25RequireSanhoFallbackProbe(t *testing.T, trace e24Trace) {
	t.Helper()
	calls := trace.calls(t)
	if len(calls) != 2 {
		t.Fatalf("expected two Sanho v0.2.10 fallback probes, saw %d commands", len(calls))
	}
	seenContract, seenVersion := false, false
	for _, c := range calls {
		if c.cwd != "/" {
			t.Fatalf("Sanho probe ran outside /: %q", c.cwd)
		}
		switch strings.Join(c.argv, " ") {
		case "version --contract --json":
			seenContract = c.exit == "1"
		case "version --json":
			seenVersion = c.exit == "0"
		}
	}
	if !seenContract || !seenVersion {
		t.Fatalf("Sanho v0.2.10 fallback probes did not match contract(1)+version(0): %+v", calls)
	}
}

func e24Write(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}
