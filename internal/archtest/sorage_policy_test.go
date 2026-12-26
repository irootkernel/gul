package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/host"
)

const (
	sorageContractSite = "internal/cockpit/contracts/sorage.go"
	sorageLibrarySite  = "internal/files/library_native.go"
)

var sorageLibraryFuncs = []string{"protectedNativePath", "scan"}

func sorageLiteralViolation(name, function, value string) string {
	lower := strings.ToLower(value)
	switch {
	case strings.Contains(lower, "state/api-token") || strings.Contains(lower, `state\api-token`) || lower == "api-token":
		return "references Sorage state/api-token (R2-12)"
	case strings.Contains(lower, "/api/v1/diagnostics") || lower == "diagnostics.get":
		return "references Sorage diagnostics route (R3-11)"
	case strings.Contains(lower, "/handoffs/upload") ||
		strings.Contains(lower, "/import-path") ||
		(strings.Contains(lower, "/revise") && name != sorageContractSite):
		return "references retired/local-only Sorage compose/upload/revise route (D16 / Item 14)"
	case strings.Contains(lower, "/artifact/reveal") ||
		strings.Contains(lower, "/vault/move") ||
		strings.Contains(lower, "/token/rotate"):
		return "references local-only Sorage route"
	case lower == "channel.create" || lower == "channel.add" || lower == "channel.remove" ||
		lower == "channel.post" || lower == "channel.ack" || lower == "channel.close":
		return "references forbidden Channel write/ack operation (REQ-SORAGE-008)"
	case strings.Contains(lower, ".sorage") &&
		(name != sorageLibrarySite || !slices.Contains(sorageLibraryFuncs, function) || value != ".sorage"):
		return "references Sorage private home directory outside library protective denial"
	}
	return ""
}

func sorageGoViolations(name string, src []byte) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	execNames := map[string]bool{}
	for _, spec := range file.Imports {
		if path, _ := strconv.Unquote(spec.Path.Value); path == "os/exec" {
			local := "exec"
			if spec.Name != nil {
				local = spec.Name.Name
			}
			execNames[local] = true
		}
	}
	var out []string
	reject := func(reason string) { out = append(out, fmt.Sprintf("%s: %s", name, reason)) }
	inspect := func(function string, node ast.Node) {
		ast.Inspect(node, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				if value, err := strconv.Unquote(n.Value); n.Kind == token.STRING && err == nil {
					if reason := sorageLiteralViolation(name, function, value); reason != "" {
						reject(reason)
					}
				}
			case *ast.CallExpr:
				call, ok := n.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkg, named := call.X.(*ast.Ident)
				if !named || !execNames[pkg.Name] || (call.Sel.Name != "Command" && call.Sel.Name != "CommandContext") {
					return true
				}
				for _, arg := range n.Args {
					if lit, ok := arg.(*ast.BasicLit); ok && strings.Contains(strings.ToLower(lit.Value), "sorage") {
						reject("starts a Sorage CLI/daemon process (D33)")
					}
				}
			}
			return true
		})
	}
	for _, decl := range file.Decls {
		function := ""
		if fn, ok := decl.(*ast.FuncDecl); ok {
			function = fn.Name.Name
		}
		inspect(function, decl)
	}
	return out, nil
}

func sorageViolations(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if entry.IsDir() {
			if name != "." && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules" || entry.Name() == "vendor") ||
				name != "." && !under(name, "internal") && !under(name, "cmd") {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		bad, err := sorageGoViolations(name, raw)
		out = append(out, bad...)
		return err
	})
	return out, err
}

func TestSoragePolicyStatic(t *testing.T) {
	bad, err := sorageViolations("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range bad {
		t.Error(issue)
	}
}

func TestSoragePoliciesAndEvents(t *testing.T) {
	manifest, err := contracts.SorageManifest()
	if err != nil {
		t.Fatal(err)
	}
	ops := map[string]contracts.Operation{}
	for _, op := range manifest.Operations {
		ops[op.ID] = op
	}
	policies := router.SoragePolicies()
	for id, pol := range policies {
		op, found := ops[id]
		if !found {
			t.Errorf("policy %s missing from Sorage manifest", id)
			continue
		}
		if op.Class == "local_only" || id == "diagnostics.get" {
			t.Errorf("policy %s binds forbidden/local_only op %+v", id, op)
		}
		if strings.HasPrefix(id, "memo.") {
			if slices.Contains(pol.QueryFields, "asUser") || slices.Contains(pol.BodyFields, "asUser") {
				t.Errorf("memo policy %s must not declare asUser", id)
			}
		}
		if strings.HasPrefix(id, "channel.") {
			if op.Class != "read" || pol.RemoteClass != "read" {
				t.Errorf("channel policy %s must be read-only with RemoteClass=read, got op=%+v pol=%+v", id, op, pol)
			}
			if pol.Requires != "channels.read" {
				t.Errorf("channel policy %s must require channels.read capability, got %q", id, pol.Requires)
			}
			for _, badField := range []string{"asUser", "wait", "timeout", "interval"} {
				if slices.Contains(pol.QueryFields, badField) || slices.Contains(pol.BodyFields, badField) {
					t.Errorf("channel policy %s must not admit %q query/body field", id, badField)
				}
			}
		}
		for _, badQuery := range []string{"wait", "timeout", "interval"} {
			if slices.Contains(pol.QueryFields, badQuery) {
				t.Errorf("policy %s must not admit blocking wait query field %q", id, badQuery)
			}
		}
		if op.Class == "admin_config" && pol.RemoteClass != "" {
			t.Errorf("admin_config policy %s must not declare RemoteClass", id)
		}
	}
	// Retired EPIC-027 Sorage ADR-0043 Path A operations must be absent from the 71-op
	// manifest, unbound in SoragePolicies, and excluded from SorageAdmittedOperation.
	for _, retired := range []string{
		"session.exchange", "handoff.upload", "handoff.revise.upload",
	} {
		if op, ok := ops[retired]; ok {
			t.Errorf("retired EPIC-027 operation %s must be absent from 71-op manifest, got %+v", retired, op)
		}
		if _, bound := policies[retired]; bound {
			t.Errorf("retired operation %s must not be bound in SoragePolicies", retired)
		}
		if contracts.SorageAdmittedOperation(retired) {
			t.Errorf("retired operation %s must not be admitted in SorageAdmittedOperation", retired)
		}
	}
	for _, forbidden := range []string{
		"handoff.import_path", "handoff.revise.path",
		"handoff.artifact.reveal", "vault.move", "token.rotate", "project.create", "project.bind",
		"diagnostics.get",
	} {
		op, ok := ops[forbidden]
		if !ok || op.Class != "local_only" {
			t.Errorf("expected %s to be declared local_only in manifest, got %+v", forbidden, op)
		}
		if _, bound := policies[forbidden]; bound {
			t.Errorf("forbidden/local_only operation %s must not be bound in SoragePolicies", forbidden)
		}
	}
	// Item 14 Option A retired op must remain unbound under D16 ceiling
	// and excluded from the static admitted allowlist / transport request guard.
	for _, unbound := range []string{
		"handoff.revise.no_change",
	} {
		if _, ok := ops[unbound]; !ok {
			t.Errorf("expected %s to exist in K6 manifest", unbound)
		}
		if _, bound := policies[unbound]; bound {
			t.Errorf("deferred/retired operation %s must remain unbound in SoragePolicies", unbound)
		}
		if contracts.SorageAdmittedOperation(unbound) {
			t.Errorf("deferred/retired operation %s must not be admitted in SorageAdmittedOperation", unbound)
		}
	}
	// REQ-SORAGE-008: Admit ONLY the three read-only Channel operations;
	// ZERO Channel write/wait/ack operations may ever be admitted.
	for _, chRead := range []string{"channel.list", "channel.get", "channel.messages"} {
		if _, ok := ops[chRead]; !ok {
			t.Errorf("expected %s to exist in K6 manifest", chRead)
		}
		if _, bound := policies[chRead]; !bound {
			t.Errorf("admitted Channel read %s missing from SoragePolicies", chRead)
		}
		if !slices.Contains(contracts.SorageReadIDs, chRead) {
			t.Errorf("admitted Channel read %s missing from SorageReadIDs", chRead)
		}
		if !contracts.SorageAdmittedOperation(chRead) {
			t.Errorf("admitted Channel read %s missing from SorageAdmittedOperation", chRead)
		}
	}
	for _, chWrite := range []string{
		"channel.create", "channel.add", "channel.remove",
		"channel.post", "channel.ack", "channel.close",
	} {
		if _, bound := policies[chWrite]; bound {
			t.Errorf("forbidden Channel write/ack operation %s must not be bound in SoragePolicies", chWrite)
		}
		if slices.Contains(contracts.SorageReadIDs, chWrite) {
			t.Errorf("forbidden Channel write/ack operation %s must not be in SorageReadIDs", chWrite)
		}
		if contracts.SorageAdmittedOperation(chWrite) {
			t.Errorf("forbidden Channel write/ack operation %s must not be admitted in SorageAdmittedOperation", chWrite)
		}
	}
	for id := range policies {
		if !contracts.SorageAdmittedOperation(id) {
			t.Errorf("bound policy %s missing from contracts.SorageAdmittedOperation", id)
		}
	}
	for _, id := range contracts.SorageAdmittedOperationIDs {
		if _, bound := policies[id]; !bound {
			t.Errorf("admitted operation %s missing from router.SoragePolicies", id)
		}
	}
	events := host.SorageEvents()
	if len(events) != 1 {
		t.Fatalf("expected 1 Sorage Watch event source, got %d", len(events))
	}
	for src := range events {
		if src.Operation != "runtime.changes" || src.Mode != "poll" || src.Marker != "data.marker" {
			t.Errorf("unexpected Sorage Watch source: %+v", src)
		}
		if src.Operation == "handoff.content" || src.Operation == "diagnostics.get" || strings.HasPrefix(src.Operation, "channel.") {
			t.Errorf("forbidden Watch poll operation: %+v", src)
		}
	}
}

func TestSoragePolicyFixtures(t *testing.T) {
	for _, tc := range []struct {
		name, path, source string
		bad                bool
	}{
		{"cli exec", "internal/host/added.go", `import "os/exec"; var cmd = exec.Command("sorage", "daemon", "start")`, true},
		{"aliased cli exec", "cmd/gul/added.go", `import run "os/exec"; var cmd = run.CommandContext(ctx, "/usr/local/bin/sorage", "status")`, true},
		{"unrelated exec", "cmd/gul/added.go", `import "os/exec"; var cmd = exec.Command("git", "status")`, false},
		{"state api token", "internal/cockpit/serviceclient/added.go", `const p = "state/api-token"`, true},
		{"diagnostics route", "internal/host/added.go", `const p = "/api/v1/diagnostics"`, true},
		{"upload route", "internal/host/added.go", `const p = "/api/v1/handoffs/upload"`, true},
		{"import path route", "internal/host/added.go", `const p = "/api/v1/handoffs/import-path"`, true},
		{"revise outside contract", "internal/host/added.go", `const p = "/api/v1/handoffs/{id}/revise"`, true},
		{"revise in contract", sorageContractSite, `const p = "/api/v1/handoffs/{id}/revise"`, false},
		{"vault move", "internal/host/added.go", `const p = "/api/v1/vault/move"`, true},
		{"token rotate", "internal/host/added.go", `const p = "/api/v1/token/rotate"`, true},
		{"artifact reveal", "internal/host/added.go", `const p = "/api/v1/handoffs/{id}/artifact/reveal"`, true},
		{"library deny entry", sorageLibrarySite, `func (t *NativeImportTree) scan(name string) bool { return name == ".sorage" }`, false},
		{"private state elsewhere", "internal/host/added.go", `const p = ".sorage/state"`, true},
		{"channel write post", "internal/host/added.go", `const op = "channel.post"`, true},
		{"channel write ack", "internal/host/added.go", `const op = "channel.ack"`, true},
		{"channel read allowed", "internal/host/added.go", `const op = "channel.messages"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			violations, err := sorageGoViolations(tc.path, []byte("package fixture\n"+tc.source))
			if err != nil {
				t.Fatal(err)
			}
			if got := len(violations) != 0; got != tc.bad {
				t.Fatalf("violations=%v, want bad=%t", violations, tc.bad)
			}
		})
	}
}
