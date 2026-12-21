package archtest

import (
	"encoding/json"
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

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/correlation"
	"github.com/rootkernel/gul/internal/domain"
)

var forbiddenTimeFuncs = map[string]bool{
	"NewTicker": true,
	"Tick":      true,
	"AfterFunc": true,
	"NewTimer":  true,
	"After":     true,
	"Sleep":     true,
}

func correlationTimerAndLoopViolations(name string, src []byte) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	timeAliases := map[string]bool{}
	for _, spec := range file.Imports {
		if path, _ := strconv.Unquote(spec.Path.Value); path == "time" {
			alias := "time"
			if spec.Name != nil {
				alias = spec.Name.Name
			}
			timeAliases[alias] = true
		}
	}

	var out []string
	var walk func(node ast.Node, inLoop bool)
	walk = func(node ast.Node, inLoop bool) {
		if node == nil {
			return
		}
		switch n := node.(type) {
		case *ast.ForStmt:
			ast.Inspect(n.Init, func(c ast.Node) bool { walk(c, inLoop); return false })
			ast.Inspect(n.Cond, func(c ast.Node) bool { walk(c, inLoop); return false })
			ast.Inspect(n.Post, func(c ast.Node) bool { walk(c, inLoop); return false })
			for _, stmt := range n.Body.List {
				walk(stmt, true)
			}
			return
		case *ast.RangeStmt:
			walk(n.X, inLoop)
			for _, stmt := range n.Body.List {
				walk(stmt, true)
			}
			return
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok && timeAliases[pkg.Name] && forbiddenTimeFuncs[sel.Sel.Name] {
					out = append(out, fmt.Sprintf("%s: forbidden timer/sleep call %s.%s", name, pkg.Name, sel.Sel.Name))
				}
			}
		case *ast.GoStmt:
			if inLoop {
				out = append(out, fmt.Sprintf("%s: goroutine spawned inside loop", name))
			}
			if lit, ok := n.Call.Fun.(*ast.FuncLit); ok {
				ast.Inspect(lit.Body, func(inner ast.Node) bool {
					switch inner.(type) {
					case *ast.ForStmt, *ast.RangeStmt:
						out = append(out, fmt.Sprintf("%s: goroutine literal contains background loop", name))
						return false
					}
					return true
				})
			}
		}
		ast.Inspect(node, func(child ast.Node) bool {
			if child == node || child == nil {
				return true
			}
			walk(child, inLoop)
			return false
		})
	}
	for _, decl := range file.Decls {
		walk(decl, false)
	}
	return out, nil
}

func TestCorrelationNoTimersOrBackgroundLoops(t *testing.T) {
	dir := filepath.Join("..", "..", "internal", "cockpit", "correlation")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var violations []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		bad, err := correlationTimerAndLoopViolations("internal/cockpit/correlation/"+entry.Name(), raw)
		if err != nil {
			t.Fatal(err)
		}
		violations = append(violations, bad...)
	}
	if len(violations) > 0 {
		t.Fatalf("correlation timer/background loop violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestCorrelationTimerGuardFixtures(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		bad        bool
	}{
		{"NewTicker", `import "time"; func f(){ _ = time.NewTicker(time.Second) }`, true},
		{"Tick", `import "time"; func f(){ _ = time.Tick(time.Second) }`, true},
		{"AfterFunc", `import "time"; func f(){ _ = time.AfterFunc(time.Second, func(){}) }`, true},
		{"NewTimer", `import "time"; func f(){ _ = time.NewTimer(time.Second) }`, true},
		{"After", `import "time"; func f(){ <-time.After(time.Second) }`, true},
		{"Sleep", `import t "time"; func f(){ t.Sleep(t.Second) }`, true},
		{"go in loop", `func f(){ for range 3 { go work() } }`, true},
		{"go literal loop", `func f(){ go func(){ for {} }() }`, true},
		{"bounded singleflight go", `func f(){ go runOne() }`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad, err := correlationTimerAndLoopViolations("fixture.go", []byte("package fixture\n"+tc.body))
			if err != nil {
				t.Fatal(err)
			}
			if (len(bad) > 0) != tc.bad {
				t.Fatalf("got violations=%v, want bad=%t", bad, tc.bad)
			}
		})
	}
}

var allowedContextRefGuardFuncs = []string{
	"PublicContextRefs",
	"PublicWireContextRefs",
	"publicContextRefs",
	"publicContextRefsFromAny",
	"libraryCorrelationRefs",
}

func exprUsesAllowedRefGuard(expr ast.Expr, guardedVars map[string]bool) bool {
	switch e := expr.(type) {
	case *ast.CallExpr:
		switch fn := e.Fun.(type) {
		case *ast.Ident:
			return slices.Contains(allowedContextRefGuardFuncs, fn.Name)
		case *ast.SelectorExpr:
			return slices.Contains(allowedContextRefGuardFuncs, fn.Sel.Name)
		}
	case *ast.Ident:
		return guardedVars[e.Name]
	}
	return false
}

func contextRefGuardViolations(relPath string, src []byte) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), relPath, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []string
	checkContracts := strings.HasPrefix(relPath, "internal/cockpit/contracts/")
	checkDelivery := strings.HasPrefix(relPath, "internal/delivery/")
	if !checkContracts && !checkDelivery {
		return nil, nil
	}

	inspectBody := func(body *ast.BlockStmt) {
		if body == nil {
			return
		}
		guardedVars := map[string]bool{}
		ast.Inspect(body, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for i := 0; i < len(assign.Lhs) && i < len(assign.Rhs); i++ {
				lhs, rhs := assign.Lhs[i], assign.Rhs[i]
				if ident, ok := lhs.(*ast.Ident); ok && exprUsesAllowedRefGuard(rhs, guardedVars) {
					guardedVars[ident.Name] = true
				}
				if checkContracts {
					if idx, ok := lhs.(*ast.IndexExpr); ok {
						if lit, ok := idx.Index.(*ast.BasicLit); ok && lit.Kind == token.STRING {
							if key, err := strconv.Unquote(lit.Value); err == nil && key == "context_refs" {
								if !exprUsesAllowedRefGuard(rhs, guardedVars) {
									out = append(out, fmt.Sprintf("%s: raw context_refs assignment bypasses shared PublicContextRefs guard", relPath))
								}
							}
						}
					}
				}
				if checkDelivery {
					if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "ContextRefs" {
						if !exprUsesAllowedRefGuard(rhs, guardedVars) {
							out = append(out, fmt.Sprintf("%s: browser proto .ContextRefs assignment bypasses contracts.Public*ContextRefs", relPath))
						}
					}
				}
			}
			return true
		})
	}

	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok {
			inspectBody(fn.Body)
		}
	}
	return out, nil
}

func TestBrowserContextRefsSingleGuardAST(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	var violations []string
	for _, sub := range []string{"internal/cockpit/contracts", "internal/delivery"} {
		err := filepath.WalkDir(filepath.Join(root, sub), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			bad, err := contextRefGuardViolations(filepath.ToSlash(rel), raw)
			if err != nil {
				return err
			}
			violations = append(violations, bad...)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(violations) > 0 {
		t.Fatalf("context_refs guard AST violations:\n%s", strings.Join(violations, "\n"))
	}

	// Negative & positive AST fixtures.
	for _, tc := range []struct {
		path, body string
		bad        bool
	}{
		{"internal/cockpit/contracts/x.go", `func f(out, doc map[string]any){ out["context_refs"] = doc["context_refs"] }`, true},
		{"internal/cockpit/contracts/x.go", `func f(out, doc map[string]any){ if refs := publicContextRefs(doc["context_refs"]); refs != nil { out["context_refs"] = refs } }`, false},
		{"internal/delivery/api/x.go", `func f(out, s *S){ out.ContextRefs = s.ContextRefs }`, true},
		{"internal/delivery/api/x.go", `func f(out, s *S){ out.ContextRefs = contracts.PublicWireContextRefs(s.ContextRefs) }`, false},
	} {
		bad, err := contextRefGuardViolations(tc.path, []byte("package fixture\n"+tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if (len(bad) > 0) != tc.bad {
			t.Fatalf("%s: violations=%v, want bad=%t", tc.path, bad, tc.bad)
		}
	}
}

func TestBrowserContextRefsHandleCanarySweep(t *testing.T) {
	pubRef := "aq:git:repo:" + strings.Repeat("a", 64)
	reqSentinel := "canary-req-id-9876"
	grantSentinel := "canary-grant-id-5432"
	mutSentinel := "canary-mut-key-1098"
	handleRaw := "aq:haepari:lock-request:" + reqSentinel
	handleDoubleEnc := "aq%253Ahaepari%253Alock-request%253A" + reqSentinel
	grantRef := "aq:haepari:grant-id:" + grantSentinel
	mutRef := "aq:haepari:mutation-key:" + mutSentinel

	canaries := []string{reqSentinel, grantSentinel, mutSentinel, "lock-request", "lock_request", "grant-id", "mutation-key"}
	assertClean := func(label string, raw []byte) {
		t.Helper()
		lower := strings.ToLower(string(raw))
		for _, c := range canaries {
			if strings.Contains(lower, c) {
				t.Fatalf("%s leaked canary %q in %s", label, c, raw)
			}
		}
	}

	// 1. Direct PublicContextRefs & PublicWireContextRefs.
	mixed := []string{pubRef, handleRaw, handleDoubleEnc, grantRef, mutRef}
	for name, got := range map[string][]string{
		"PublicContextRefs":     contracts.PublicContextRefs(mixed),
		"PublicWireContextRefs": contracts.PublicWireContextRefs(mixed),
	} {
		b, _ := json.Marshal(got)
		assertClean(name, b)
		if !slices.Equal(got, []string{pubRef}) {
			t.Fatalf("%s = %v, want [%s]", name, got, pubRef)
		}
	}

	// 2. Correlation Graph -> BrowserLinkSet JSON.
	g := correlation.NewGraph(correlation.GraphOptions{})
	g.Upsert(correlation.Record{
		Tool:        domain.ToolHaepari,
		Kind:        "lock",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopeHaepariInstall, ID: "hp-1"},
		RecordID:    "lock-pub-1",
		ContextRefs: []anchors.Ref{anchors.Ref(pubRef), anchors.Ref(grantRef), anchors.Ref(mutRef)},
		JoinRefs:    []anchors.Ref{anchors.Ref(handleRaw)},
	})
	g.Upsert(correlation.Record{
		Tool:        domain.ToolMulgae,
		Kind:        "run",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopeMulgaeProject, ID: pubRef},
		RecordID:    "r_01930000-0000-7000-8000-000000000001",
		SelfRef:     "aq:mulgae:run:r_01930000-0000-7000-8000-000000000001",
		RepoRef:     anchors.Ref(pubRef),
		ContextRefs: []anchors.Ref{anchors.Ref(handleRaw), anchors.Ref(handleDoubleEnc), anchors.Ref(grantRef), anchors.Ref(mutRef)},
	})
	links := g.LinksForRecord(correlation.ScopeKey{Kind: correlation.ScopeMulgaeProject, ID: pubRef}, "r_01930000-0000-7000-8000-000000000001")
	rawLinks, err := json.Marshal(links)
	if err != nil {
		t.Fatal(err)
	}
	assertClean("correlation.BrowserLinkSet", rawLinks)
}
