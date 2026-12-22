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
			switch node := n.(type) {
			case *ast.AssignStmt:
				for i := 0; i < len(node.Lhs) && i < len(node.Rhs); i++ {
					lhs, rhs := node.Lhs[i], node.Rhs[i]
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
			case *ast.KeyValueExpr:
				if checkContracts {
					if lit, ok := node.Key.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						if key, err := strconv.Unquote(lit.Value); err == nil && key == "context_refs" {
							if !exprUsesAllowedRefGuard(node.Value, guardedVars) {
								out = append(out, fmt.Sprintf("%s: composite literal context_refs bypasses shared PublicContextRefs guard", relPath))
							}
						}
					}
				}
				if checkDelivery {
					if ident, ok := node.Key.(*ast.Ident); ok && ident.Name == "ContextRefs" {
						if !exprUsesAllowedRefGuard(node.Value, guardedVars) {
							out = append(out, fmt.Sprintf("%s: composite literal ContextRefs bypasses contracts.Public*ContextRefs", relPath))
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

	// Negative & positive AST fixtures (assignment + composite literal KeyValueExpr).
	for _, tc := range []struct {
		path, body string
		bad        bool
	}{
		{"internal/cockpit/contracts/x.go", `func f(out, doc map[string]any){ out["context_refs"] = doc["context_refs"] }`, true},
		{"internal/cockpit/contracts/x.go", `func f(out, doc map[string]any){ if refs := publicContextRefs(doc["context_refs"]); refs != nil { out["context_refs"] = refs } }`, false},
		{"internal/cockpit/contracts/x.go", `func f(doc map[string]any) map[string]any { return map[string]any{"context_refs": doc["context_refs"]} }`, true},
		{"internal/cockpit/contracts/x.go", `func f(doc map[string]any) map[string]any { refs, _ := publicContextRefsFromAny(doc["context_refs"]); return map[string]any{"context_refs": refs} }`, false},
		{"internal/delivery/api/x.go", `func f(out, s *S){ out.ContextRefs = s.ContextRefs }`, true},
		{"internal/delivery/api/x.go", `func f(out, s *S){ out.ContextRefs = contracts.PublicWireContextRefs(s.ContextRefs) }`, false},
		{"internal/delivery/api/x.go", `func f(s *S) *S { return &S{ContextRefs: s.ContextRefs} }`, true},
		{"internal/delivery/api/x.go", `func f(s *S) *S { return &S{ContextRefs: contracts.PublicWireContextRefs(s.ContextRefs)} }`, false},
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

	// 3. Producer browser projections: Podway session.context, Gaori runs list, Haeryong document, Sorage handoff.
	zero := 0
	wsUUID := "11111111-1111-4111-8111-111111111111"
	sessUUID := "22222222-2222-4222-8222-222222222222"
	podReg := contracts.ReadRegistration{
		Tool: domain.ToolPodway, ID: contracts.PodwayContextShowID, Profile: contracts.ProfilePodway,
		Operation: "session.context", Schemas: []string{contracts.PodwaySessionContextV1}, Remote: true,
	}
	podRes, err := contracts.DecodeRead(podReg, contracts.ReadInput{
		Body:     []byte(`{"schema":"podway.output/v4","command":"session.context","request_id":"c1","generated_at":"2026-12-21T00:00:00Z","workspace":{"uuid":"` + wsUUID + `","latest_workspace_sequence":1},"result":{"schema":"podway.session-context-result/v1","workspace":"` + wsUUID + `","session":"` + sessUUID + `","session_location":"current","context_refs":["` + pubRef + `","` + handleRaw + `","` + grantRef + `","` + mutRef + `"]},"warnings":[]}`),
		ExitCode: &zero,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, remote := range []bool{false, true} {
		out, err := contracts.ProjectCLIRead(podRes, remote)
		if err != nil {
			t.Fatal(err)
		}
		assertClean(fmt.Sprintf("podway.session.context(remote=%t)", remote), out)
	}

	gaoriReg := contracts.ReadRegistration{Tool: domain.ToolGaori, ID: "runs list", Profile: contracts.ProfileGaori, Schemas: []string{"gaori.runs-list/v1"}, Remote: true}
	gaoriRes, err := contracts.DecodeRead(gaoriReg, contracts.ReadInput{
		Body:     []byte(`{"schema":"gaori.runs-list/v1","tool_version":"v0.2.0","source":{"revision":"rev1"},"page":{"next_cursor":null},"data":{"runs":[{"native_id":"r1","command_id":"unit","status":"passed","context_refs":["` + pubRef + `","` + handleRaw + `","` + grantRef + `","` + mutRef + `"]}],"skipped_runs":0}}`),
		ExitCode: &zero,
	})
	if err != nil {
		t.Fatal(err)
	}
	gaoriOut, err := contracts.ProjectCLIRead(gaoriRes, true)
	if err != nil {
		t.Fatal(err)
	}
	assertClean("gaori.runs-list", gaoriOut)

	hrReg := contracts.ReadRegistration{Tool: domain.ToolHaeryong, ID: "library-document", Profile: contracts.ProfileHaeryong, Schemas: []string{contracts.HaeryongLibrarySchema}, Remote: true}
	hrRes, err := contracts.DecodeRead(hrReg, contracts.ReadInput{
		Body:       []byte(`{"request_id":"c2","data":{"document_id":"doc-1","title":"Doc","context_refs":["` + pubRef + `","` + handleRaw + `","` + grantRef + `","` + mutRef + `"]}}`),
		HTTPStatus: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	hrOut, err := contracts.ProjectRemote(hrRes)
	if err != nil {
		t.Fatal(err)
	}
	assertClean("haeryong.library-document", hrOut)

	sorageReg := contracts.ReadRegistration{Tool: domain.ToolSorage, ID: "handoff.get", Profile: contracts.ProfileSorage, Schemas: []string{"sorage.envelope/v1"}, Remote: true}
	sorageRes, err := contracts.DecodeRead(sorageReg, contracts.ReadInput{
		Body:       []byte(`{"ok":true,"data":{"id":"h-1","title":"Handoff","reviewState":"pending","rowVersion":1,"revision":1,"senderKind":"project","senderProjectId":"p1","recipientProjectId":"p2","context_refs":["` + pubRef + `","` + handleRaw + `","` + grantRef + `","` + mutRef + `"]},"meta":{"requestId":"c3"}}`),
		HTTPStatus: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	sorageOut, err := contracts.ProjectRemote(sorageRes)
	if err != nil {
		t.Fatal(err)
	}
	assertClean("sorage.handoff.get", sorageOut)

	// 4. Podway Watch frame projections (E30-FB-001): status --compact, observe, history dag.
	for _, tc := range []struct {
		id     string
		op     string
		schema string
		result string
	}{
		{
			id:     "status --compact",
			op:     "session.status",
			schema: "podway.scoped-compact-status-result/v1",
			result: `{"schema":"podway.scoped-compact-status-result/v1","workspace":"` + wsUUID + `","workspace_sequence":1,"lifecycle":"active","retained_group_count":0,"trace_length":1,"request_id":"` + reqSentinel + `","context_refs":["` + pubRef + `","` + handleRaw + `","` + handleDoubleEnc + `"],"cursor":{"session":"` + sessUUID + `","session_revision":1,"attempt":{"session":"` + sessUUID + `","node":"` + handleRaw + `","attempt":1,"scope":{"kind":"base"}}},"items":[{"item":"` + grantRef + `","revision":1,"recorded":true}]}`,
		},
		{
			id:     contracts.PodwayObserveID,
			op:     "session.observe",
			schema: "podway.observation-result/v8",
			result: `{"schema":"podway.observation-result/v8","workspace":"` + wsUUID + `","workspace_sequence":2,"lifecycle":"active","retained_group_count":0,"trace_length":1,"title":"` + handleRaw + `","request_id":"` + reqSentinel + `","context_refs":["` + pubRef + `","` + handleRaw + `"],"open_blockers":["blk-1","` + handleRaw + `","` + handleDoubleEnc + `","` + grantRef + `","` + mutRef + `"],"counters":[{"scope":"base","node":"step-1","attempt_count":1,"decision_entry":1}],"goal":{"statement":"` + mutRef + `","revision":1,"outcome":"open","criteria":[{"id":"c1","statement":"` + grantRef + `","status":"pending"}]},"guidance":{"ready":true,"items":[{"item":"safe","required":true,"satisfied":true}]}}`,
		},
		{
			id:     "history dag",
			op:     "history.dag",
			schema: "podway.successor-history-dag-result/v1",
			result: `{"schema":"podway.successor-history-dag-result/v1","workspace":"` + wsUUID + `","session":"` + sessUUID + `","session_location":"current","session_revision":1,"request_id":"` + reqSentinel + `","context_refs":["` + pubRef + `","` + handleRaw + `"],"detail":{"definition_digest":"sha256:abcd","projection_digest":"sha256:ef01","scope":{"kind":"base"}},"graph":{"schema":"podway.dag/v1","entry":"start","definition_digest":"sha256:abcd","nodes":[{"id":"start","use":"task","type":"step","entry":true,"terminal":false},{"id":"` + handleRaw + `","use":"` + grantRef + `","type":"step","entry":false,"terminal":true}],"edges":[{"from":"start","to":"` + mutRef + `","effect":"advance"}],"execution_group":{"anchor":"start","success_return":"done"}}}`,
		},
	} {
		wReg := contracts.ReadRegistration{
			Tool: domain.ToolPodway, ID: tc.id, Profile: contracts.ProfilePodway,
			Operation: tc.op, Schemas: []string{tc.schema}, Remote: true,
		}
		wRes, err := contracts.DecodeRead(wReg, contracts.ReadInput{
			Body:     []byte(`{"schema":"podway.output/v4","command":"` + tc.op + `","request_id":"env-` + reqSentinel + `","generated_at":"2026-12-21T00:00:00Z","workspace":{"uuid":"` + wsUUID + `","latest_workspace_sequence":2},"result":` + tc.result + `,"warnings":[]}`),
			ExitCode: &zero,
		})
		if err != nil {
			t.Fatalf("DecodeRead(PodwayWatch %s): %v", tc.id, err)
		}
		wOut, err := contracts.ProjectPodwayWatch(wRes)
		if err != nil {
			t.Fatalf("ProjectPodwayWatch(%s): %v", tc.id, err)
		}
		assertClean("podway.watch."+tc.id, wOut)
	}
	if _, err := contracts.ProjectPodwayWatch(podRes); err != contracts.ErrRemoteProjection {
		t.Fatalf("ProjectPodwayWatch(session.context) = %v, want ErrRemoteProjection", err)
	}
}

func TestSpawnObserverTestOnly(t *testing.T) {
	root := filepath.Join("..", "..")
	var violations []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "frontend", "evidence", "docs", "test":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if rel == "internal/cockpit/clirunner/runner.go" {
			return nil
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		file, parseErr := parser.ParseFile(token.NewFileSet(), rel, raw, parser.SkipObjectResolution)
		if parseErr != nil {
			return parseErr
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if ok && sel.Sel.Name == "SetSpawnObserver" {
				violations = append(violations, fmt.Sprintf("%s: non-test caller of SetSpawnObserver is forbidden", rel))
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) > 0 {
		t.Fatalf("SetSpawnObserver boundary violations:\n%s", strings.Join(violations, "\n"))
	}
}
