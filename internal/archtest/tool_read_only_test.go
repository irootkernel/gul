package archtest

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const cockpitHTTP = "/gul.v2.Cockpit/"

// cockpitSharedRoutes are tool-independent Cockpit reads. Any file may name
// them; a tool-scoped request(...) call still uses only the policy's routes.
var cockpitSharedRoutes = []string{"ListWorkspaceRefs", "GetCorrelationLinks"}

const cliPolicySource = "internal/cockpit/clirunner/policy.go"

type readOnlyPolicy struct {
	tool, goID, area, readTable, browserReads string
	generation, commandPrefix                 string
	routes, probes, flags, guidance           []string
	reads                                     map[string]string // CLI command to native route
	aliases                                   map[string]string // Go read ID to CLI command
}

var readOnlyPolicies = []readOnlyPolicy{
	{
		tool: "podway", goID: "ToolPodway", area: "workflows", readTable: "podwayReadSet", browserReads: "PodwayReads",
		routes:     []string{"ListWorktrees", "Invoke", "Watch", "Focus"},
		probes:     []string{"version --json --identity", "version --json --read-schemas"},
		generation: "PodwayGeneration", commandPrefix: "--contract-generation 2 ",
		flags: []string{"--compact", "--timeout", "--session-id", "--session", "--execution",
			"--group-execution", "--definition-digest", "--attempt", "--item", "--archived", "--page-token", "--limit",
			"--contract-generation", "--json", "--worktree", "--identity"},
		guidance: []string{"mutation_templates", "allowed_actions", "recovery", "available_operations", "lifecycle_guidance"},
		reads: map[string]string{
			"status --compact": "session.status", "observe": "session.observe", "context show": "session.context",
			"history dag":      "history.dag",
			"history attempts": "history.attempts", "history blockers": "history.blockers", "history goal-revisions": "history.goal_revisions",
			"history item": "history.item", "group list": "group.list", "group show": "group.show",
			"group prior-work": "group.prior_work", "archive list": "session.archive_list", "archive show": "session.archive_show",
		},
		aliases: map[string]string{"PodwayObserveID": "observe", "PodwayContextShowID": "context show"},
	},
	{
		tool: "gaori", goID: "ToolGaori", area: "checks", readTable: "gaoriReadSet", browserReads: "GaoriReads",
		routes: []string{"ListWorktrees", "Invoke", "Watch", "Focus"},
		probes: []string{"version --json", "version --contract --json"},
		flags:  []string{"", "--repo", "--json", "--limit", "--scope", "--run-id", "--cursor", "--include-running", "--elapsed-ms", "--attempt-id", "--context-ref"},
		reads: map[string]string{
			"runs list": "", "runs show": "", "excerpt": "", "runs stats": "", "runs estimate": "",
		},
	},
	{
		tool: "sanho", goID: "ToolSanho", area: "docs-sync", readTable: "sanhoReadSet", browserReads: "SanhoReads",
		routes: []string{"ListWorktrees", "Invoke", "Watch", "Focus"},
		probes: []string{"version --contract --json", "version --json"},
		flags:  []string{"-C", "--json", "--max-count", "--inspect", "--all"},
		reads: map[string]string{
			"status": "", "log": "", "preview": "", "sync --inspect": "", "state --all": "", "version": "",
		},
	},
	{
		tool: "mulgae", goID: "ToolMulgae", area: "reviews", readTable: "mulgaeReadSet", browserReads: "MulgaeReads",
		routes: []string{"ListWorktrees", "Invoke", "Watch", "Focus"},
		probes: []string{"version --json"},
		flags: []string{"--run", "--limit", "--cursor", "--context-ref", "--severity", "--expected-project-binding",
			"--expected-publication-receipt", "--expected-content-sha256", "--requirements-limit", "--requirements-cursor",
			"--finding", "--offset", "--role", "--requirement"},
		reads: map[string]string{
			"runs list": "", "status": "", "inspect": "", "findings": "", "read-finding": "", "read-report": "",
		},
	},
}

func (p readOnlyPolicy) read(op string) bool {
	_, ok := p.reads[strings.TrimPrefix(op, p.commandPrefix)]
	return ok
}

func (p readOnlyPolicy) route(path string) bool {
	if _, suffix, found := strings.Cut(path, cockpitHTTP); found {
		// Download belongs to Library and Sorage. Tool-scoped calls still check p.routes.
		return suffix == "Download" || slices.Contains(cockpitSharedRoutes, suffix) || slices.Contains(p.routes, suffix)
	}
	lower := strings.ToLower(path)
	return !strings.HasPrefix(lower, "/gul.v2."+p.tool) && !strings.Contains(lower+"/", "/"+p.tool+"/") &&
		!strings.Contains(lower, "/"+p.area+"/")
}

func (p readOnlyPolicy) toolRef(expr ast.Node) bool {
	hit := false
	seen := make(map[*ast.Object]bool)
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		if n == nil || hit {
			return false
		}
		switch v := n.(type) {
		case *ast.Ident:
			hit = strings.Contains(strings.ToLower(v.Name), p.tool)
			if obj := v.Obj; !hit && obj != nil && !seen[obj] {
				seen[obj] = true
				switch decl := obj.Decl.(type) {
				case *ast.ValueSpec:
					if len(decl.Names) == 1 && len(decl.Values) == 1 {
						ast.Inspect(decl.Values[0], visit)
					}
				case *ast.AssignStmt:
					if len(decl.Lhs) == 1 && len(decl.Rhs) == 1 {
						ast.Inspect(decl.Rhs[0], visit)
					}
				}
			}
		case *ast.BasicLit:
			for _, word := range strings.Fields(goString(v)) {
				if strings.EqualFold(filepath.Base(word), p.tool) {
					hit = true
				}
			}
		}
		return !hit
	}
	ast.Inspect(expr, visit)
	return hit
}

func goString(expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.BasicLit:
		if v.Kind == token.STRING {
			s, _ := strconv.Unquote(v.Value)
			return s
		}
	case *ast.BinaryExpr:
		if v.Op == token.ADD {
			left, right := goString(v.X), goString(v.Y)
			if left != "" && right != "" {
				return left + right
			}
		}
	}
	return ""
}

func goName(expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return v.Sel.Name
	}
	return ""
}

func goText(n ast.Node) string {
	var out bytes.Buffer
	_ = format.Node(&out, token.NewFileSet(), n)
	return out.String()
}

func (p readOnlyPolicy) goRead(expr ast.Expr) string {
	if alias, ok := p.aliases[goName(expr)]; ok {
		return alias
	}
	return goString(expr)
}

func (p readOnlyPolicy) checkGoTable(value ast.Expr, reject func(ast.Node, string)) {
	table, ok := value.(*ast.CompositeLit)
	if !ok {
		reject(value, "dynamic CLI read table")
		return
	}
	seen := make(map[string]bool)
	for _, field := range table.Elts {
		row, ok := field.(*ast.CompositeLit)
		width, commandIndex := 5, 2
		switch p.tool {
		case "gaori", "sanho":
			width, commandIndex = 3, 0
		case "mulgae":
			width, commandIndex = 4, 0
		}
		if !ok || len(row.Elts) != width {
			reject(field, "invalid CLI read row")
			continue
		}
		command := goString(row.Elts[commandIndex])
		binding, allowed := p.reads[command]
		id := command
		if p.tool == "podway" && command == "archive list --limit" && goName(row.Elts[3]) == "PodwayArchiveListV3" {
			id, binding, allowed = "archive list", "session.archive_list", true
		}
		if !allowed || seen[command] || p.goRead(row.Elts[0]) != id || p.tool == "podway" && goString(row.Elts[1]) != binding {
			reject(field, "unapproved CLI command or native route")
		}
		seen[command] = true
	}
	if p.tool == "podway" {
		if !seen["archive list --limit"] {
			reject(table, "missing paged Podway archive binding")
		}
		delete(seen, "archive list --limit")
	}
	if len(seen) != len(p.reads) {
		reject(table, "incomplete CLI read allowlist")
	}
}

func (p readOnlyPolicy) goArgvAssignment(lhs, rhs ast.Expr, reject func(ast.Node, string)) {
	name := goText(lhs)
	if !strings.HasSuffix(name, ".argv") {
		return
	}
	call, ok := rhs.(*ast.CallExpr)
	if ok {
		callee := goText(call.Fun)
		switch {
		case callee == "append" && len(call.Args) >= 2:
			if goText(call.Args[0]) == name && !call.Ellipsis.IsValid() {
				switch goString(call.Args[1]) {
				case "--timeout":
					if len(call.Args) == 3 && goString(call.Args[2]) == "250ms" {
						return
					}
				case "--attempt":
					if len(call.Args) == 3 && goText(call.Args[2]) == "string(raw)" {
						return
					}
				}
			}
			prefix := "[]string{\"--contract-generation\", contracts." + p.generation + "}"
			read := "strings.Fields(strings.TrimPrefix(id, \"--contract-generation \"+contracts." + p.generation + "+\" \"))"
			if p.generation != "" && name == "args.argv" && len(call.Args) == 2 && call.Ellipsis.IsValid() &&
				goText(call.Args[0]) == prefix && goText(call.Args[1]) == read {
				return
			}
		case callee == "slices.Insert" && name == "next.argv":
			if goText(call) == `slices.Insert(slices.Clone(call.argv), slices.Index(call.argv, "--json"), "--page-token", token)` {
				return
			}
		}
	}
	reject(rhs, "unapproved or dynamic CLI argv")
}

func (p readOnlyPolicy) goOperationAllowed(name, function, field string, expr ast.Expr) bool {
	if p.read(p.goRead(expr)) {
		return true
	}
	// These sites forward IDs from the checked table or the marker reader.
	switch {
	case p.tool == "gaori" && name == "internal/cockpit/clirunner/gaori.go" && function == "readGaoriList" && field == "ReadID":
		return goText(expr) == "contracts.GaoriConfigCheckID"
	case name == "internal/cockpit/contracts/pins.go" && function == p.tool+"Reads" && field == "Command":
		return goText(expr) == "row.command"
	case name == "internal/host/cockpit_events.go" && function == p.tool+"Source" && field == "ReadID":
		return goText(expr) == "id"
	}
	return false
}

var rawLogPath = regexp.MustCompile(`(?i)(^|[/\\])(?:\.gaori(?:$|[/\\])|raw[-_.]?logs?(?:$|[./\\]))|\.raw\.log(?:$|[/\\])`)

func gaoriArtifactPath(expr ast.Expr) bool {
	return artifactPath(expr, rawLogPath, "rawlog", "rawlogpath")
}

// Inspect literal path segments, concatenations and locals passed into a path
// builder. This is a guard on direct file opens, not a general dataflow engine.
func artifactPath(expr ast.Expr, pattern *regexp.Regexp, names ...string) bool {
	seen := make(map[*ast.Object]bool)
	var walk func(ast.Node) bool
	found := false
	walk = func(node ast.Node) bool {
		if found || node == nil {
			return false
		}
		if expr, ok := node.(ast.Expr); ok && pattern.MatchString(goString(expr)) {
			found = true
			return false
		}
		ident, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		if slices.Contains(names, strings.ToLower(ident.Name)) {
			found = true
			return false
		}
		obj := ident.Obj
		if obj == nil || seen[obj] {
			return false
		}
		seen[obj] = true
		switch decl := obj.Decl.(type) {
		case *ast.ValueSpec:
			for i, lhs := range decl.Names {
				if lhs.Name == ident.Name && i < len(decl.Values) {
					ast.Inspect(decl.Values[i], walk)
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range decl.Lhs {
				if goName(lhs) == ident.Name && i < len(decl.Rhs) {
					ast.Inspect(decl.Rhs[i], walk)
				}
			}
		}
		return false
	}
	ast.Inspect(expr, walk)
	return found
}

func (p readOnlyPolicy) goViolations(name string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return nil, err
	}
	var out []string
	reject := func(n ast.Node, why string) {
		out = append(out, fmt.Sprintf("%s: %s %s", fset.Position(n.Pos()), p.tool, why))
	}
	processImports := make(map[string]bool)
	osAlias := ""
	for _, spec := range file.Imports {
		path := goString(spec.Path)
		switch path {
		case "os/exec", "os", "syscall", "golang.org/x/sys/unix":
			alias := filepath.Base(path)
			if spec.Name != nil {
				alias = spec.Name.Name
			}
			processImports[alias] = true
			if path == "os" {
				osAlias = alias
			}
		}
	}
	toolFile := strings.Contains(strings.ToLower(filepath.Base(name)), p.tool)
	cliPackage := under(name, "internal/cockpit/clirunner")
	ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
		scoped, function := toolFile, ""
		mulgaeReturn := false
		for at, parent := range stack {
			switch v := parent.(type) {
			case *ast.FuncDecl:
				function = v.Name.Name
				scoped = scoped || p.toolRef(v.Name)
			case *ast.CaseClause:
				for _, label := range v.List {
					scoped = scoped || p.toolRef(label)
				}
			case *ast.IfStmt:
				child := n
				if at+1 < len(stack) {
					child = stack[at+1]
				}
				scoped = scoped || child == v.Body && p.toolRef(v.Cond)
				mulgaeReturn = mulgaeReturn || name == cliPolicySource && function == "readArgv" &&
					child == v.Body && goText(v.Cond) == "tool == domain.ToolMulgae"
			}
		}
		if p.tool == "mulgae" {
			mulgaeForbidden(name, function, scoped && cliPackage, osAlias, n, reject)
		}
		switch v := n.(type) {
		case *ast.BasicLit, *ast.BinaryExpr:
			path := goString(n.(ast.Expr))
			if p.tool == "gaori" && (scoped || cliPackage) {
				command, _, _ := strings.Cut(path, " ")
				flag, _, _ := strings.Cut(path, "=")
				if scoped && slices.Contains([]string{"run", "summarize", "clean", "rules"}, command) ||
					slices.Contains([]string{"--output-dir", "--summary", "--refresh", "--config", "--sample"}, flag) {
					reject(n, "forbidden Gaori command or flag")
				}
			}
			if p.tool == "sanho" && (scoped && cliPackage || name == cliPolicySource && scoped) {
				command, _, _ := strings.Cut(path, " ")
				flag, _, _ := strings.Cut(path, "=")
				if slices.Contains([]string{"init", "pull", "clean", "migrate", "doctor", "show", "check", "diff", "hook"}, command) ||
					path == "sync" || slices.Contains([]string{"--refresh", "--workspace", "--path"}, flag) {
					reject(n, "forbidden Sanho command or flag")
				}
			}
			if strings.HasPrefix(path, "/") && !p.route(path) {
				// Check a constant concatenation as one route.
				if len(stack) == 0 || goString(exprNode(stack[len(stack)-1])) == "" {
					reject(n, "unapproved HTTP route "+path)
				}
			}
		case *ast.ValueSpec:
			for i, ident := range v.Names {
				if ident.Name == p.readTable && i < len(v.Values) {
					p.checkGoTable(v.Values[i], reject)
				}
			}
		case *ast.AssignStmt:
			if name == cliPolicySource && function == "prepare" && slices.ContainsFunc(v.Lhs, func(lhs ast.Expr) bool {
				return goName(lhs) == "argv"
			}) {
				switch goText(v) {
				case "argv, err := readArgv(policy, req.Params, req.Purpose)",
					"argv = append(argv, t.reg.CLI.TargetFlag, req.Target.Root)",
					`argv = append([]string{"-C", req.Target.Root}, argv...)`:
				default:
					reject(v, "unapproved final CLI argv assignment")
				}
			}
			if scoped && cliPackage && len(v.Lhs) == len(v.Rhs) {
				for i, lhs := range v.Lhs {
					p.goArgvAssignment(lhs, v.Rhs[i], reject)
				}
			}
		case *ast.ReturnStmt:
			if name == cliPolicySource && function == "readArgv" && len(v.Results) != 0 {
				argv := goText(v.Results[0])
				if argv != "nil" && argv != `append(args.argv, "--json")` &&
					!(mulgaeReturn && argv == `append(args.argv, "--output", "aquarium-json")`) {
					reject(v.Results[0], "unapproved CLI argv return")
				}
			}
		case *ast.KeyValueExpr:
			if name == cliPolicySource && function == "prepare" && goName(v.Key) == "argv" && goText(v.Value) != "argv" {
				reject(v, "unapproved final CLI argv")
			}
			if goName(v.Key) == p.goID {
				if entries, ok := v.Value.(*ast.CompositeLit); ok {
					for _, entry := range entries.Elts {
						if kv, ok := entry.(*ast.KeyValueExpr); ok && !p.read(p.goRead(kv.Key)) {
							reject(kv, "unapproved or dynamic router registration")
						}
					}
				}
			}
		case *ast.CompositeLit:
			if array, ok := v.Type.(*ast.ArrayType); ok && goName(array.Elt) == "string" && scoped && len(v.Elts) > 0 {
				var argv []string
				for _, arg := range v.Elts {
					argv = append(argv, goString(arg))
				}
				if argv[0] == "version" && !slices.Contains(p.probes, strings.Join(argv, " ")) {
					reject(v, "unapproved CLI identity probe")
				}
			}
			for _, entry := range v.Elts {
				if kv, ok := entry.(*ast.KeyValueExpr); ok && goName(kv.Key) == "Tool" && p.toolRef(kv.Value) {
					scoped = true
				}
			}
			if scoped {
				for _, entry := range v.Elts {
					if kv, ok := entry.(*ast.KeyValueExpr); ok {
						switch goName(kv.Key) {
						case "Operation", "ReadID", "Command":
							if !p.goOperationAllowed(name, function, goName(kv.Key), kv.Value) {
								reject(kv, "unapproved or dynamic router operation")
							}
						}
					}
				}
			}
		case *ast.CallExpr:
			selector, selected := v.Fun.(*ast.SelectorExpr)
			if p.tool == "gaori" && osAlias != "" && len(v.Args) > 0 {
				open := selected && goName(selector.X) == osAlias && slices.Contains([]string{"Open", "ReadFile", "OpenFile"}, selector.Sel.Name) ||
					osAlias == "." && !selected && slices.Contains([]string{"Open", "ReadFile", "OpenFile"}, goName(v.Fun))
				if open && gaoriArtifactPath(v.Args[0]) {
					reject(v, "direct Gaori artifact or raw log read")
				}
			}
			process := selected && processImports[goName(selector.X)] &&
				slices.Contains([]string{"Command", "CommandContext", "StartProcess", "Exec", "ForkExec"}, selector.Sel.Name)
			if process && (scoped || cliPackage || p.toolRef(v)) &&
				!(name == "internal/cockpit/clirunner/process_unix.go" && function == "runProcess" && goText(v) == "exec.Command(binary, argv...)") {
				reject(v, "process execution outside the reviewed CLI runner")
			}
			callee := goName(v.Fun)
			if cliPackage && callee == "runProcess" && !(name == "internal/cockpit/clirunner/runner.go" && function == "execute" &&
				len(v.Args) == 6 && goText(v.Args[1]) == "t.reg.Locator.Path" && goText(v.Args[2]) == "call.argv") {
				reject(v, "unapproved CLI process dispatch")
			}
			if scoped && cliPackage && slices.Contains([]string{"token", "toggle", "number"}, callee) &&
				len(v.Args) > 0 && !slices.Contains(p.flags, goString(v.Args[0])) {
				reject(v, "unapproved or dynamic CLI flag")
			}
			if p.tool == "podway" && scoped && !selected && callee == "read" && len(v.Args) > 0 && !p.read(p.goRead(v.Args[0])) {
				reject(v, "unapproved or dynamic Podway read")
			}
			switch callee {
			case "Handle", "HandleFunc", "Method", "Route":
				if len(v.Args) > 1 && (scoped || p.toolRef(v)) && !slices.Contains(p.routes, strings.TrimPrefix(goString(v.Args[0]), cockpitHTTP)) {
					reject(v, "unapproved or dynamic tool HTTP registration")
				}
			case "Register", "Dispatch", "RegisterOperation", "HandleOperation":
				for i, arg := range v.Args {
					if goName(arg) == p.goID && i+1 < len(v.Args) && !p.read(p.goRead(v.Args[i+1])) {
						reject(v, "unapproved or dynamic router registration")
					}
				}
			}
		}
		return true
	})
	return out, nil
}

func exprNode(n ast.Node) ast.Expr {
	expr, _ := n.(ast.Expr)
	return expr
}

// Tokenize string keys as well as identifiers, skipping comments. Both
// bracket access and destructuring then use the same field rules.
var frontendTokens = regexp.MustCompile("(?s)//[^\\r\\n]*|/\\*.*?\\*/|\"(?:\\\\.|[^\"\\\\])*\"|'(?:\\\\.|[^'\\\\])*'|`(?:\\\\.|[^`\\\\])*`|[A-Za-z_$][A-Za-z0-9_$]*|[^\\s]")

func (p readOnlyPolicy) frontendViolations(name string, src []byte) []string {
	tokens := frontendTokens.FindAllString(string(src), -1)
	tokens = slices.DeleteFunc(tokens, func(s string) bool { return strings.HasPrefix(s, "//") || strings.HasPrefix(s, "/*") })
	scoped := strings.HasPrefix(filepath.Base(name), p.area+"-") || slices.ContainsFunc(tokens, func(s string) bool {
		return frontendValue(s) == p.tool || s == p.browserReads
	})
	var out []string
	reject := func(why string) { out = append(out, name+": "+p.tool+" "+why) }
	closedType, depth := "", 0
	for i, tok := range tokens {
		value := frontendValue(tok)
		prev, next, arg := "", "", ""
		if i > 0 {
			prev = tokens[i-1]
		}
		if i+1 < len(tokens) {
			next = tokens[i+1]
		}
		if i+2 < len(tokens) {
			arg = tokens[i+2]
		}
		if strings.HasPrefix(value, "/") {
			path := value
			for j := i + 1; j+1 < len(tokens) && tokens[j] == "+" && frontendValue(tokens[j+1]) != tokens[j+1]; j += 2 {
				path += frontendValue(tokens[j+1])
			}
			closedTransport := name == "frontend/src/platform/library-transport.ts" && value == cockpitHTTP &&
				next == "+" && arg == "operation"
			if !p.route(path) && !closedTransport {
				reject("unapproved HTTP path " + path)
			}
		}
		if slices.Contains(p.guidance, value) && (value != "recovery" || scoped || prev == "." || prev == "[") {
			reject("guidance field " + value)
		}
		if tok == "type" && (next == "CockpitInputs" || next == p.browserReads) && arg == "=" && i+3 < len(tokens) && tokens[i+3] == "{" {
			closedType, depth = next, 0
		}
		if closedType != "" {
			switch tok {
			case "{":
				depth++
			case "}":
				depth--
				if depth == 0 {
					closedType = ""
				}
			}
			if depth == 1 && next == ":" && (closedType == "CockpitInputs" && !slices.Contains(p.routes, value) &&
				!slices.Contains(cockpitSharedRoutes, value) && value != "Download" ||
				closedType == p.browserReads && !p.read(value)) {
				reject("unapproved frontend operation " + value)
			}
		}
		if scoped && value == "operation" && next == ":" && (prev == "{" || prev == ",") &&
			!p.read(frontendValue(arg)) && !(closedType == "" && name == "frontend/src/platform/library-transport.ts" &&
			(arg == "K" || frontendValue(arg) == "library-file" || frontendValue(arg) == "get-drafts-id-file")) {
			reject("unapproved or dynamic Invoke operation " + arg)
		}
		if (tok == "requestCockpit" || scoped && tok == "request") && next == "(" &&
			!slices.Contains(p.routes, frontendValue(arg)) {
			typedBridge := name == "frontend/src/auth-client.ts" && tok == "requestCockpit" && arg == "operation"
			libraryTransport := name == "frontend/src/platform/library-transport.ts" && tok == "request"
			if !typedBridge && !libraryTransport {
				reject("unapproved or dynamic Cockpit request " + arg)
			}
		}
	}
	return out
}

func frontendValue(tok string) string {
	if len(tok) >= 2 && strings.ContainsRune("\"'`", rune(tok[0])) {
		return tok[1 : len(tok)-1]
	}
	return tok
}

func readOnlyViolations(root string) ([]string, error) {
	return policyViolations(root, readOnlyPolicies)
}

func policyViolations(root string, policies []readOnlyPolicy) ([]string, error) {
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
			if name != "." && (strings.HasPrefix(entry.Name(), ".") || name == "test" || name == "e2e" ||
				entry.Name() == "node_modules" || entry.Name() == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(name)
		goFile := ext == ".go" && !strings.HasSuffix(name, "_test.go")
		frontend := under(name, "frontend/src") && slices.Contains([]string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts", ".html"}, ext) &&
			!strings.HasSuffix(strings.TrimSuffix(name, ext), ".test") && !strings.HasSuffix(strings.TrimSuffix(name, ext), ".spec")
		if !goFile && !frontend {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, policy := range policies {
			if goFile {
				bad, err := policy.goViolations(name, raw)
				if err != nil {
					return err
				}
				out = append(out, bad...)
			} else {
				out = append(out, policy.frontendViolations(name, raw)...)
			}
		}
		return nil
	})
	return out, err
}

func TestToolReadOnly(t *testing.T) {
	bad, err := readOnlyViolations("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range bad {
		t.Error(issue)
	}
}

func TestToolReadOnlyFixtures(t *testing.T) {
	policy := readOnlyPolicies[0]
	for _, tc := range []struct {
		name, path, source string
		bad                bool
	}{
		{"HTTP read", "internal/added.go", `const path = "/gul.v2.Cockpit/Watch"`, false},
		{"HTTP mutation", "internal/added.go", `const path = "/gul.v2." + "Cockpit/Mutate"`, true},
		{"router read", "internal/cockpit/router/added.go", `var op = Request{Tool: domain.ToolPodway, Operation: "archive list"}`, false},
		{"bare archive router op", "internal/cockpit/router/added.go", `var op = Request{Tool: domain.ToolPodway, Operation: "archive"}`, true},
		{"dynamic router op", "internal/cockpit/router/added.go", `var op = Request{Tool: domain.ToolPodway, Operation: input.Operation}`, true},
		{"router registration", "internal/cockpit/router/added.go", `var m = map[domain.ToolID]map[string]Policy{domain.ToolPodway: {"complete": {}}}`, true},
		{"other HTTP namespace", "internal/server/added.go", `func f() { mux.Handle("/api/v2/write", podwayHandler) }`, true},
		{"owned argv", "internal/cockpit/clirunner/podway.go", `func f() { args.argv = append(args.argv, "--timeout", "250ms") }`, false},
		{"bare archive argv", "internal/cockpit/clirunner/podway.go", `func f() { args.argv = []string{"archive"} }`, true},
		{"mutation flag", "internal/cockpit/clirunner/podway.go", `func f() { args.token("--force", &value, true) }`, true},
		{"dynamic argv", "internal/cockpit/clirunner/podway.go", `func f() { args.argv = append(args.argv, operation...) }`, true},
		{"unapproved readArgv return flag", cliPolicySource, `func readArgv() ([]string, error) { return append(args.argv, "--json", "--force"), nil }`, true},
		{"unapproved prepare command", cliPolicySource, `func (t *Tool) prepare() { argv = append(argv, t.reg.CLI.TargetFlag, req.Target.Root, "archive") }`, true},
		{"unrelated process", "cmd/gul/added.go", `import "os/exec"; var cmd = exec.Command("git", "status")`, false},
		{"new process", "cmd/gul/added.go", `import launch "os/exec"; var cmd = launch.Command("/opt/bin/podway", "start")`, true},
		{"aliased binary", "cmd/gul/added.go", `import "os/exec"; func f() { bin := "/opt/bin/podway"; exec.Command(bin, args...) }`, true},
		{"identity probe", "internal/cockpit/clirunner/podway.go", `var argv = []string{"version", "--json", "--identity"}`, false},
		{"unapproved identity flag", "internal/cockpit/clirunner/podway.go", `var argv = []string{"version", "--json", "--write"}`, true},
		{"frontend read", "frontend/src/workflows-detail.tsx", `client.invoke(target, {operation: "archive show"})`, false},
		{"frontend mutation", "frontend/src/workflows-detail.tsx", `request("Mutate", {tool: "podway"})`, true},
		{"frontend computed mutation", "frontend/src/added.ts", `requestCockpit(nextOperation, {tool: "podway"})`, true},
		{"frontend concatenated path", "frontend/src/added.ts", `fetch("/gul.v2." + "Cockpit/Complete")`, true},
		{"frontend safe guidance", "frontend/src/workflows-detail.tsx", `value.guidance?.ready /* value.allowed_actions */`, false},
		{"frontend native templates", "frontend/src/added.ts", `data["mutation_templates"]`, true},
		{"frontend native actions", "frontend/src/added.ts", `const {allowed_actions} = data`, true},
		{"frontend recovery", "frontend/src/workflows-detail.tsx", `data["recovery"]`, true},
		{"frontend available operations", "frontend/src/added.ts", `data.guidance.available_operations`, true},
		{"frontend lifecycle operations", "frontend/src/added.ts", `data["lifecycle_guidance"].operations`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var bad []string
			if strings.HasSuffix(tc.path, ".go") {
				var err error
				bad, err = policy.goViolations(tc.path, []byte("package fixture\n"+tc.source))
				if err != nil {
					t.Fatal(err)
				}
			} else {
				bad = policy.frontendViolations(tc.path, []byte(tc.source))
			}
			if (len(bad) > 0) != tc.bad {
				t.Fatalf("violations=%v want flagged=%t", bad, tc.bad)
			}
		})
	}
	root := t.TempDir()
	path := filepath.Join(root, "pkg", "nested", "platform.go")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	const tagged = "//go:build excluded_fixture\n\npackage fixture\nconst route = \"/gul.v2.Cockpit/Advance\"\n"
	if err := os.WriteFile(path, []byte(tagged), 0600); err != nil {
		t.Fatal(err)
	}
	bad, err := readOnlyViolations(root)
	if err != nil || len(bad) != len(readOnlyPolicies) || slices.ContainsFunc(bad, func(issue string) bool {
		return !strings.Contains(issue, "pkg/nested/platform.go")
	}) {
		t.Fatalf("build-tagged file coverage: %v, %v", bad, err)
	}
}

func TestGaoriReadOnlyFixtures(t *testing.T) {
	policy := readOnlyPolicies[1]
	for _, tc := range []struct {
		name, path, source string
		bad                bool
	}{
		{"registered read", cliPolicySource, `var op = Request{Tool: domain.ToolGaori, ReadID: "runs list"}`, false},
		{"allowed flags", "internal/cockpit/clirunner/gaori.go", `func f() { args.token("--scope", &scope, false) }`, false},
		{"attempt flag", cliPolicySource, `func gaoriRead() { args.token("--attempt-id", &attempt, false) }`, false},
		{"internal config check", "internal/cockpit/clirunner/gaori.go", `func (t Tool) readGaoriList() { t.prepare(Request{ReadID: contracts.GaoriConfigCheckID, Purpose: purposeGaoriConfig}) }`, false},
		{"router config check", "internal/cockpit/router/added.go", `var op = Request{Tool: domain.ToolGaori, Operation: "config check"}`, true},
		{"browser config check", "frontend/src/checks-client.ts", `client.invoke(target, {operation: "config check"})`, true},
		{"CLI mutation", cliPolicySource, `var op = Request{Tool: domain.ToolGaori, ReadID: "run"}`, true},
		{"unknown browser read", "frontend/src/checks-detail.tsx", `client.invoke(target, {operation: "clean"})`, true},
		{"registered browser read", "frontend/src/checks-detail.tsx", `client.invoke(target, {operation: "runs show"})`, false},
		{"closed browser reads", "frontend/src/platform/library-transport.ts", `type GaoriReads = {"runs list": Params}; type ChecksReads = {[K in keyof GaoriReads]: {operation: K; cli: GaoriReads[K]}}[keyof GaoriReads]`, false},
		{"mapped operation outside transport", "frontend/src/checks-client.ts", `type ChecksReads = {[K in keyof GaoriReads]: {operation: K; cli: GaoriReads[K]}}[keyof GaoriReads]`, true},
		{"unrelated open", "internal/added.go", `import "os"; var f, _ = os.Open("artifact.json")`, false},
		{"literal artifact", "internal/added.go", `import "os"; var f, _ = os.Open(".gaori/runs/attempt/summary.json")`, true},
		{"path builder", "internal/added.go", `import fs "os"; func f() { name := filepath.Join(root, ".gaori", "runs"); fs.ReadFile(name) }`, true},
		{"raw log filename suffix", "internal/added.go", `import "os"; var _, _ = os.ReadFile("/tmp/unit.raw.log")`, true},
		{"concatenated raw log", "internal/added.go", `import "os"; const log = "/tmp/raw" + ".log"; var f, _ = os.OpenFile(log, 0, 0)`, true},
		{"path parameter", "internal/added.go", `import "os"; func f(rawLogPath string) { os.ReadFile(rawLogPath) }`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var violations []string
			if strings.HasSuffix(tc.path, ".go") {
				var err error
				violations, err = policy.goViolations(tc.path, []byte("package fixture\n"+tc.source))
				if err != nil {
					t.Fatal(err)
				}
			} else {
				violations = policy.frontendViolations(tc.path, []byte(tc.source))
			}
			if (len(violations) > 0) != tc.bad {
				t.Fatalf("violations=%v want flagged=%t", violations, tc.bad)
			}
		})
	}
	for _, arg := range []string{"run", "summarize", "clean", "rules", "--output-dir", "--summary", "--refresh", "--config", "--sample"} {
		t.Run(arg, func(t *testing.T) {
			raw := fmt.Appendf(nil, "package fixture\nvar argv = []string{%q}", arg)
			violations, err := policy.goViolations("internal/cockpit/clirunner/gaori.go", raw)
			if err != nil || len(violations) == 0 {
				t.Fatalf("unflagged argv %q: %v, %v", arg, violations, err)
			}
		})
	}
}

func TestSanhoReadOnlyFixtures(t *testing.T) {
	policy := readOnlyPolicies[2]
	for _, tc := range []struct {
		name, path, source string
		bad                bool
	}{
		{"registered read", cliPolicySource, `var op = Request{Tool: domain.ToolSanho, ReadID: "status"}`, false},
		{"allowed -C prepend", cliPolicySource, `func (t *Tool) prepare() { argv = append([]string{"-C", req.Target.Root}, argv...) }`, false},
		{"allowed probe", cliPolicySource, `var argv = []string{"version", "--contract", "--json"}`, false},
		{"allowed fallback probe", cliPolicySource, `var argv = []string{"version", "--json"}`, false},
		{"router read", "internal/cockpit/router/added.go", `var op = Request{Tool: domain.ToolSanho, Operation: "sync --inspect"}`, false},
		{"router bare sync", "internal/cockpit/router/added.go", `var op = Request{Tool: domain.ToolSanho, Operation: "sync"}`, true},
		{"router show", "internal/cockpit/router/added.go", `var op = Request{Tool: domain.ToolSanho, Operation: "show"}`, true},
		{"browser read", "frontend/src/docs-sync-view.tsx", `client.invoke(target, {operation: "preview"})`, false},
		{"browser refresh flag", "frontend/src/docs-sync-view.tsx", `client.invoke(target, {operation: "sync"})`, true},
		{"unapproved flag token", "internal/cockpit/clirunner/sanho.go", `func f() { args.token("--force", &v, false) }`, true},
		{"unapproved direct exec", "cmd/gul/added.go", `import "os/exec"; var cmd = exec.Command("/opt/bin/sanho", "sync")`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var violations []string
			if strings.HasSuffix(tc.path, ".go") {
				var err error
				violations, err = policy.goViolations(tc.path, []byte("package fixture\n"+tc.source))
				if err != nil {
					t.Fatal(err)
				}
			} else {
				violations = policy.frontendViolations(tc.path, []byte(tc.source))
			}
			if (len(violations) > 0) != tc.bad {
				t.Fatalf("violations=%v want flagged=%t", violations, tc.bad)
			}
		})
	}
	for _, arg := range []string{"sync", "init", "pull", "clean", "migrate", "doctor", "show", "check", "diff", "hook", "--refresh", "--path", "--workspace"} {
		t.Run(arg, func(t *testing.T) {
			raw := fmt.Appendf(nil, "package fixture\nvar argv = []string{%q}", arg)
			violations, err := policy.goViolations("internal/cockpit/clirunner/sanho.go", raw)
			if err != nil || len(violations) == 0 {
				t.Fatalf("unflagged sanho argv %q: %v, %v", arg, violations, err)
			}
		})
	}
}

// TestCockpitSharedRouteFixtures pins the shared ListWorkspaceRefs route for
// every CLI-tool policy (E26-T3).
func TestCockpitSharedRouteFixtures(t *testing.T) {
	const transport = "frontend/src/platform/library-transport.ts"
	for _, policy := range readOnlyPolicies {
		for _, tc := range []struct {
			name, path, source string
			bad                bool
		}{
			{"Go route constant", "internal/delivery/api/added.go", `const cockpitListWorkspaceRefsPath = "/gul.v2.Cockpit/ListWorkspaceRefs"`, false},
			{"Go unknown route", "internal/delivery/api/added.go", `const path = "/gul.v2.Cockpit/ListAnything"`, true},
			{"CockpitInputs key", transport, `type CockpitInputs = {ListWorktrees: A; Invoke: B; Watch: C; Focus: D; ListWorkspaceRefs: Record<string, never>; Download: SorageDownload};`, false},
			{"CockpitInputs unknown key", transport, `type CockpitInputs = {ListWorktrees: A; ListAnything: Record<string, never>};`, true},
			{"frontend shared path", "frontend/src/workspace-refs.ts", `fetch("/gul.v2.Cockpit/ListWorkspaceRefs")`, false},
			{"frontend unknown path", "frontend/src/added.ts", `fetch("/gul.v2.Cockpit/ListAnything")`, true},
			{"scoped shared request", "frontend/src/added.ts", `request("ListWorkspaceRefs", {tool: "` + policy.tool + `"})`, true},
			{"scoped download request", "frontend/src/added.ts", `request("Download", {tool: "` + policy.tool + `"})`, true},
		} {
			t.Run(policy.tool+"/"+tc.name, func(t *testing.T) {
				var violations []string
				if strings.HasSuffix(tc.path, ".go") {
					var err error
					violations, err = policy.goViolations(tc.path, []byte("package fixture\n"+tc.source))
					if err != nil {
						t.Fatal(err)
					}
				} else {
					violations = policy.frontendViolations(tc.path, []byte(tc.source))
				}
				if (len(violations) > 0) != tc.bad {
					t.Fatalf("violations=%v want flagged=%t", violations, tc.bad)
				}
			})
		}
	}
}
