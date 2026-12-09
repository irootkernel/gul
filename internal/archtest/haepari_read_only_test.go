package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/host"
)

// Haepari stays read-only (D16, D33; architecture §15.2.3). Each sensitive
// literal has exactly one owner site.
const (
	haepariCarrierSite = "internal/domain/haepari.go"
	haepariHeaderSite  = "internal/cockpit/serviceclient/headers.go"
	haepariRouteSite   = "internal/cockpit/contracts/haepari_observer.go"
	// The two protective denials that keep Haepari private state out of the
	// Library file picker. They must never be removed or weakened.
	haepariLibrarySite = "internal/files/library_native.go"
)

var (
	haepariNativeRoute     = regexp.MustCompile(`^/v1/(jobs|locks|resources|changes|operator)(/|\?|$)`)
	haepariLibraryFuncs    = []string{"protectedNativePath", "scan"}
	haepariFrontendInvoke  = regexp.MustCompile(`\{[^{}]*\btool:\s*["']haepari["'][^{}]*\}`)
	haepariFrontendOp      = regexp.MustCompile(`\boperation:\s*(["'][^"']*["']|[A-Za-z_$][\w$.]*)`)
	haepariFrontendLiteral = regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'|` + "`[^`]*`")
)

func haepariLiteralViolation(name, function, value string) string {
	lower := strings.ToLower(value)
	switch {
	case strings.Contains(value, "/v1/hello"):
		return "calls the Haepari hello route"
	case (strings.Contains(value, "HAEPARI_PARENT_CONTEXT") || strings.Contains(value, "HAEPARI_LOCK_GRANT")) && name != haepariCarrierSite:
		return "names a Haepari carrier environment variable"
	case (strings.Contains(lower, "x-haepari-parent-context") || strings.Contains(lower, "x-haepari-lock-grant")) && name != haepariHeaderSite:
		return "names a Haepari carrier header"
	case haepariNativeRoute.MatchString(value) && (name != haepariRouteSite || value != contracts.HaepariJobEventsEvent.Path):
		return "names a native Haepari route"
	case strings.Contains(lower, "io.rootkernel.haepari"):
		return "names the Haepari LaunchAgent"
	case strings.Contains(lower, ".haepari") &&
		(name != haepariLibrarySite || !slices.Contains(haepariLibraryFuncs, function) || value != ".haepari"):
		// Only the exact protective denial entry is allowed, and only there.
		return "names Haepari private state"
	}
	return ""
}

func haepariGoViolations(name string, src []byte) ([]string, error) {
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
					if reason := haepariLiteralViolation(name, function, value); reason != "" {
						reject(reason)
					}
				}
			case *ast.CallExpr:
				call, ok := n.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkg, named := call.X.(*ast.Ident)
				if !named || !execNames[pkg.Name] || call.Sel.Name != "Command" && call.Sel.Name != "CommandContext" {
					return true
				}
				for _, arg := range n.Args {
					if lit, ok := arg.(*ast.BasicLit); ok && strings.Contains(strings.ToLower(lit.Value), "haepari") {
						reject("starts a Haepari process (D33)")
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

func haepariFrontendViolations(name string, src []byte) []string {
	var out []string
	for _, literal := range haepariFrontendLiteral.FindAllString(string(src), -1) {
		value := literal[1 : len(literal)-1]
		if reason := haepariLiteralViolation(name, "", value); reason != "" {
			out = append(out, fmt.Sprintf("%s: %s", name, reason))
		}
	}
	for _, request := range haepariFrontendInvoke.FindAllString(string(src), -1) {
		for _, match := range haepariFrontendOp.FindAllStringSubmatch(request, -1) {
			operation := strings.Trim(match[1], `"'`)
			if !strings.ContainsAny(match[1][:1], `"'`) || !slices.Contains(contracts.HaepariObserverReads, operation) {
				out = append(out, fmt.Sprintf("%s: Haepari operation %s is not an observer read", name, match[1]))
			}
		}
	}
	return out
}

func haepariViolations(root string) ([]string, error) {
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
				name != "." && !under(name, "internal") && !under(name, "cmd") && !under(name, "frontend") ||
				under(name, "frontend") && name != "frontend" && !under(name, "frontend/src") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(name)
		base := strings.TrimSuffix(name, ext)
		goFile := ext == ".go" && !strings.HasSuffix(name, "_test.go")
		frontend := under(name, "frontend/src") && slices.Contains([]string{".ts", ".tsx"}, ext) &&
			!strings.HasSuffix(base, ".test") && !strings.HasSuffix(base, ".spec")
		if !goFile && !frontend {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if goFile {
			bad, err := haepariGoViolations(name, raw)
			out = append(out, bad...)
			return err
		}
		out = append(out, haepariFrontendViolations(name, raw)...)
		return nil
	})
	return out, err
}

func TestHaepariReadOnly(t *testing.T) {
	bad, err := haepariViolations("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range bad {
		t.Error(issue)
	}
	// The named exception must keep both protective denials in place.
	raw, err := os.ReadFile("../../" + haepariLibrarySite)
	// Every spelling counts: quoted, raw, longer paths and comments.
	if err != nil || strings.Count(strings.ToLower(string(raw)), ".haepari") != 2 {
		t.Fatalf("protective .haepari denials changed in %s: %v", haepariLibrarySite, err)
	}
}

func TestHaepariPoliciesNeverBlocking(t *testing.T) {
	manifest, err := contracts.HaepariObserverManifest()
	if err != nil {
		t.Fatal(err)
	}
	operations := map[string]contracts.Operation{}
	for _, op := range manifest.Operations {
		operations[op.ID] = op
	}
	for id := range router.HaepariObserverPolicies() {
		op, found := operations[id]
		if !found || op.Class != "read" || len(op.Effects) != 0 || op.Method != http.MethodGet {
			t.Errorf("policy %s binds %+v", id, op)
		}
		if op.Blocking && (id != contracts.HaepariChangesEvent.Operation || contracts.HaepariChangesEvent.Mode != "wait") {
			t.Errorf("blocking policy %s", id)
		}
	}
	for source, event := range host.HaepariObserverEvents() {
		for _, id := range []string{event.SnapshotOperation, event.BaselineOperation, event.PathReadID} {
			if op, found := operations[id]; id != "" && (!found || op.Blocking || op.Class != "read") {
				t.Errorf("%+v reads %s: %+v", source, id, op)
			}
		}
	}
	// Two-way guard: every admitted route passes; everything else is refused.
	rootDir, err := os.MkdirTemp("/tmp", "e26a.")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(rootDir)
	reg, err := serviceclient.HaepariObserverRegistration(domain.ToolRegistration{ID: domain.ToolHaepari,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: rootDir},
		Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", InstallationID: "fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	concrete := func(path string) string { return strings.ReplaceAll(path, "{id}", "e26-local") }
	admitted := append(slices.Clone(contracts.HaepariObserverReads), contracts.HaepariChangesEvent.Operation)
	for id, op := range operations {
		err := reg.RequestGuard(op.Method, concrete(op.Path))
		if slices.Contains(admitted, id) != (err == nil) {
			t.Errorf("guard %s %s: %v", op.Method, op.Path, err)
		}
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
			if reg.RequestGuard(method, concrete(op.Path)) == nil {
				t.Errorf("guard admitted %s %s", method, op.Path)
			}
		}
	}
	for _, id := range []string{"wait", "lock.wait", "resource.doctor", "logs", "artifacts", "operator.projection", "submit", "cancel"} {
		if op := operations[id]; op.ID != id || reg.RequestGuard(op.Method, concrete(op.Path)) == nil {
			t.Errorf("guard admitted %s", id)
		}
	}
	for _, path := range []string{"/aquarium/v1/describe", contracts.HaepariObserverManifestPath} {
		if err := reg.RequestGuard(http.MethodGet, path); err != nil {
			t.Errorf("guard refused discovery %s: %v", path, err)
		}
	}
	for _, path := range []string{"/v1/jobs/a%2Fb", "/v1/jobs/../logs", "/v1/hello", "/v1/jobs/-x/events"} {
		if reg.RequestGuard(http.MethodGet, path) == nil {
			t.Errorf("guard admitted %s", path)
		}
	}
}

func TestHaepariReadOnlyFixtures(t *testing.T) {
	for _, tc := range []struct {
		name, path, source string
		bad                bool
	}{
		{"logs route", "internal/added.go", `const path = "/v1/jobs/{id}/logs"`, true},
		{"events route outside contract", "internal/added.go", `const path = "/v1/jobs/{id}/events"`, true},
		{"events route in contract", haepariRouteSite, `var e = EventSource{Path: "/v1/jobs/{id}/events"}`, false},
		{"other route in contract", haepariRouteSite, `const path = "/v1/operator/projection"`, true},
		{"hello", "internal/added.go", `const path = "/v1/hello"`, true},
		{"hello at owner site", haepariRouteSite, `const path = "/v1/hello"`, true},
		{"carrier environment", "internal/added.go", `var keys = []string{"HAEPARI_LOCK_GRANT"}`, true},
		{"carrier list", haepariCarrierSite, `var HaepariCarrierEnvironment = []string{"HAEPARI_PARENT_CONTEXT", "HAEPARI_LOCK_GRANT"}`, false},
		{"carrier header", "internal/added.go", `func f(h http.Header) { h.Set("X-Haepari-Lock-Grant", "g") }`, true},
		{"reserved header", haepariHeaderSite, `func reservedHeader(name string) bool { return name == "X-Haepari-Parent-Context" || name == "X-Haepari-Lock-Grant" }`, false},
		{"process", "cmd/gul/added.go", `import "os/exec"; var cmd = exec.Command("haepari", "daemon", "run")`, true},
		{"aliased process", "cmd/gul/added.go", `import run "os/exec"; var cmd = run.CommandContext(ctx, "/opt/bin/haepari")`, true},
		{"unrelated process", "cmd/gul/added.go", `import "os/exec"; var cmd = exec.Command("git", "status")`, false},
		{"launch agent", "internal/added.go", `const label = "io.rootkernel.haepari.release"`, true},
		{"library deny path", haepariLibrarySite, `func protectedNativePath(home string) []string { return []string{filepath.Join(home, ".haepari")} }`, false},
		{"library deny entry", haepariLibrarySite, `func (t *NativeImportTree) scan(name string) bool { return slices.Contains([]string{".sorage", ".haepari"}, name) }`, false},
		{"library deny subpath", haepariLibrarySite, `func protectedNativePath(home string) []string { return []string{filepath.Join(home, ".haepari/control.sock")} }`, true},
		{"library deny raw subpath", haepariLibrarySite, "func (t *NativeImportTree) scan(name string) bool { return name == `.haepari/x` }", true},
		{"library other function", haepariLibrarySite, `func readHaepari(home string) string { return filepath.Join(home, ".haepari") }`, true},
		{"private state elsewhere", "internal/files/added.go", `func f(home string) string { return filepath.Join(home, ".haepari") }`, true},
		{"frontend read", "frontend/src/resources.tsx", `client.invoke({tool: "haepari", operation: "jobs.list"})`, false},
		{"frontend logs", "frontend/src/resources.tsx", `client.invoke({tool: "haepari", operation: "logs"})`, true},
		{"frontend computed", "frontend/src/resources.tsx", `client.invoke({tool: "haepari", operation: next})`, true},
		{"frontend route", "frontend/src/resources.tsx", `fetch("/v1/locks")`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var violations []string
			if strings.HasSuffix(tc.path, ".go") {
				var err error
				violations, err = haepariGoViolations(tc.path, []byte("package fixture\n"+tc.source))
				if err != nil {
					t.Fatal(err)
				}
			} else {
				violations = haepariFrontendViolations(tc.path, []byte(tc.source))
			}
			if got := len(violations) != 0; got != tc.bad {
				t.Fatalf("violations %v, want bad=%t", violations, tc.bad)
			}
		})
	}
}
