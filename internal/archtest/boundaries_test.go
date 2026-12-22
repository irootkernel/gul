package archtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/auth"
)

const module = "github.com/rootkernel/gul/"

type listedPackage struct {
	ImportPath, Dir string
	Imports         []string
}

// Use the compiler's graph, including every newly added subpackage. Source
// inspection below also covers production files excluded by the current tags.
func dependencyGraph(root string) ([]listedPackage, error) {
	cmd := exec.Command("go", "list", "-deps", "-json", "./...")
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w: %s", err, stderr.String())
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	var packages []listedPackage
	for {
		var p listedPackage
		if err := decoder.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		if strings.HasPrefix(p.ImportPath, module) {
			packages = append(packages, p)
		}
	}
	return packages, nil
}
func under(value, prefix string) bool { return value == prefix || strings.HasPrefix(value, prefix+"/") }
func production(owner string) bool {
	return under(owner, "internal") && !under(owner, "internal/archtest") || under(owner, "cmd") || under(owner, "frontend/browser")
}
func retiredPackage(owner string) bool {
	for _, name := range []string{"composition", "reconnect", "observation", "action", "mutation", "replay", "sessionclose", "session", "history", "interaction", "interrupt", "recovery", "submit", "operation", "presentation", "gateway", "provider", "controller", "launch"} {
		if under(owner, "internal/"+name) {
			return true
		}
	}
	return false
}
func forbiddenImport(owner, dep string) bool {
	if !production(owner) {
		return false
	}
	if dep == "database/sql" && !under(owner, "internal/storage") {
		return true
	}
	if under(owner, "internal/cockpit/anchors") {
		if dep == "golang.org/x/sys/unix" {
			return false
		}
		pkg, err := build.Default.Import(dep, "", build.FindOnly)
		return err != nil || !pkg.Goroot
	}
	if strings.HasPrefix(dep, "google.golang.org/grpc") {
		return true
	}
	local := strings.TrimPrefix(dep, module)
	wire := under(local, "contract") || under(local, "api/generated")
	if retiredPackage(owner) || retiredPackage(local) || under(local, "api/generated/go/gul/v1") || under(local, "contract") {
		return true
	}
	if under(local, "test/acceptance") {
		return true
	}
	if strings.HasPrefix(dep, "github.com/wailsapp/") && !under(owner, "internal/desktop") {
		return true
	}
	switch {
	case under(owner, "internal/delivery"):
		return strings.HasPrefix(dep, "github.com/wailsapp/")
	case under(owner, "internal/desktop") || under(owner, "cmd"):
		return under(local, "internal/storage")
	case under(owner, "internal/app"):
		return wire || under(local, "internal/delivery") || under(local, "internal/desktop") || under(local, "internal/storage")
	case under(owner, "internal/cockpit/correlation"):
		switch dep {
		case module + "internal/domain", module + "internal/cockpit/anchors",
			module + "internal/cockpit/contracts":
			return false
		}
		pkg, err := build.Default.Import(dep, "", build.FindOnly)
		return err != nil || !pkg.Goroot
	case under(owner, "internal/cockpit/router") || under(owner, "internal/cockpit/fanin"):
		switch dep {
		case module + "internal/domain", module + "internal/cockpit/contracts",
			module + "internal/cockpit/serviceclient", module + "internal/cockpit/clirunner",
			module + "internal/cockpit/anchors":
			return false
		}
		pkg, err := build.Default.Import(dep, "", build.FindOnly)
		return err != nil || !pkg.Goroot
	case under(owner, "internal/cockpit"):
		return wire || under(local, "internal/storage") || under(local, "internal/delivery") ||
			under(local, "internal/desktop") || under(local, "internal/app") ||
			under(local, "internal/engine") || under(local, "internal/dolgoraev2")
	case under(owner, "internal/domain"):
		return under(local, "internal")
	case under(owner, "internal/storage"):
		return wire || under(local, "internal/app") || under(local, "internal/delivery") || under(local, "internal/desktop")
	case under(owner, "internal/workspace") || under(owner, "internal/files"):
		return under(local, "api/generated") ||
			under(local, "internal/app") || under(local, "internal/delivery") || under(local, "internal/desktop") || under(local, "internal/storage")
	case under(owner, "internal/engine") || under(owner, "internal/dolgoraev2"):
		return under(local, "api/generated") || under(local, "internal/delivery") || under(local, "internal/desktop") || under(local, "internal/storage")
	case under(owner, "internal/deployment"):
		return under(local, "api") || wire || under(local, "internal")
	case under(owner, "internal/auth"):
		return wire || under(local, "internal/app") || under(local, "internal/delivery") || under(local, "internal/desktop") || under(local, "internal/storage") || under(local, "internal/host")
	case under(owner, "internal/host"):
		return under(local, "internal/desktop")
	}
	return false
}
func graphViolations(packages []listedPackage) []string {
	var out []string
	graph := make(map[string][]string, len(packages))
	for _, p := range packages {
		graph[p.ImportPath] = p.Imports
	}
	for _, p := range packages {
		owner := strings.TrimPrefix(p.ImportPath, module)
		if retiredPackage(owner) {
			out = append(out, owner+": retired package")
		}
		// Service owners may not reach SQL through an otherwise unclassified
		// helper. Host/controller assembly keeps its explicit storage authority.
		protected := false
		for _, prefix := range []string{"internal/app", "internal/domain", "internal/workspace", "internal/files", "internal/auth", "internal/engine", "internal/dolgoraev2", "internal/cockpit"} {
			protected = protected || under(owner, prefix)
		}
		if protected {
			seen := map[string]bool{p.ImportPath: true}
			queue := append([]string(nil), p.Imports...)
			for len(queue) > 0 {
				dep := queue[0]
				queue = queue[1:]
				if seen[dep] {
					continue
				}
				seen[dep] = true
				if under(strings.TrimPrefix(dep, module), "internal/storage") {
					out = append(out, owner+" -> transitive storage dependency")
					break
				}
				queue = append(queue, graph[dep]...)
			}
		}
		for _, dep := range p.Imports {
			if forbiddenImport(owner, dep) {
				out = append(out, owner+" -> "+dep)
			}
		}
	}
	sort.Strings(out)
	return out
}

var browserFetch = regexp.MustCompile(`\bfetch\s*\(`)
var browserPostMessage = regexp.MustCompile(`\bpostMessage\s*\(`)
var browserSessionStorage = regexp.MustCompile(`\bsessionStorage\b`)

var browserBans = []*regexp.Regexp{
	browserFetch, regexp.MustCompile(`\bWebSocket\b`),
	regexp.MustCompile(`\bXMLHttpRequest\b`), regexp.MustCompile(`\bEventSource\b`),
	regexp.MustCompile(`\bsendBeacon\s*\(`), browserPostMessage,
	regexp.MustCompile(`\bimport\s*\(`), regexp.MustCompile(`\blocalStorage\b`),
	browserSessionStorage, regexp.MustCompile(`\binnerHTML\b`),
	regexp.MustCompile(`\bdangerouslySetInnerHTML\b`), regexp.MustCompile(`\bindexedDB\b`),
	regexp.MustCompile(`api/generated/(?:ts|go)/gul/v1`),
	regexp.MustCompile(`contract/generated`), regexp.MustCompile(`(?i)from ["'][^"']*wails`),
}
var pushAPIs = regexp.MustCompile(`\b(?:PushManager|pushManager|requestPermission|setAppBadge|clearAppBadge)\b`)
var htmlBans = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bon[a-z]+\s*=`),
	regexp.MustCompile(`(?i)\b(?:src|href)\s*=\s*["'](?:https?:)?//`),
	regexp.MustCompile(`(?is)<script\b[^>]*>[^<]*\S[^<]*</script>`),
}

func browserViolations(name, source string) []string {
	var out []string
	for _, re := range browserBans {
		// The Library has one same-origin transport and one closed native /
		// viewer channel port. Keep raw network and message APIs there.
		if name == "frontend/src/platform/library-transport.ts" && (re == browserFetch || re == browserPostMessage) {
			continue
		}
		// REQ-SORAGE-007 / R2-20 confines per-tab Memo recovery and unsaved
		// draft storage strictly to memos-storage.ts; ban sessionStorage elsewhere.
		if name == "frontend/src/memos-storage.ts" && re == browserSessionStorage {
			continue
		}
		if re.MatchString(source) {
			out = append(out, name+": "+re.String())
		}
	}
	if !strings.HasPrefix(name, "frontend/src/platform/") && pushAPIs.MatchString(source) {
		out = append(out, name+": PWA APIs outside platform")
	}
	return out
}
func sourceViolations(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if rel == "api" || under(rel, "api/generated") {
				return nil
			}
			if rel == "." {
				return nil
			}
			if rel == "internal" || rel == "cmd" || rel == "frontend" || strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/") || rel == "frontend/src" || strings.HasPrefix(rel, "frontend/src/") || rel == "frontend/browser" || strings.HasPrefix(rel, "frontend/browser/") {
				return nil
			}
			return filepath.SkipDir
		}
		if strings.HasPrefix(rel, "api/generated/") && strings.Contains(rel, "/gul/v1/") {
			out = append(out, rel+": retired browser API")
			return nil
		}
		ext := filepath.Ext(rel)
		frontend := strings.HasPrefix(rel, "frontend/src/") && !strings.HasPrefix(rel, "frontend/src/test-support/") && (ext == ".ts" || ext == ".tsx" || ext == ".js" || ext == ".jsx" || ext == ".mjs") && !regexp.MustCompile(`\.(?:test|d)\.(?:ts|tsx|js|jsx|mjs)$`).MatchString(rel)
		goFile := ext == ".go" && !strings.HasSuffix(rel, "_test.go") && production(filepath.ToSlash(filepath.Dir(rel)))
		if !frontend && !goFile && rel != "frontend/index.html" {
			return nil
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		if frontend {
			out = append(out, browserViolations(rel, string(data))...)
		}
		if rel == "frontend/index.html" {
			for _, re := range htmlBans {
				if re.Match(data) {
					out = append(out, rel+": "+re.String())
				}
			}
		}
		if goFile {
			owner := filepath.ToSlash(filepath.Dir(rel))
			if retiredPackage(owner) {
				out = append(out, rel+": retired package")
			}
			file, err := parser.ParseFile(token.NewFileSet(), name, data, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range file.Imports {
				dep, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					return err
				}
				if forbiddenImport(owner, dep) {
					out = append(out, rel+" -> "+dep)
				}
				if under(owner, "internal/host") && (under(strings.TrimPrefix(dep, module), "contract") || under(strings.TrimPrefix(dep, module), "api/generated")) {
					assembly := map[string]bool{"internal/host/runtime.go": true, "internal/host/runtime_reads.go": true, "internal/host/runtime_controller.go": true, "internal/host/diagnostics.go": true}
					if !assembly[rel] {
						out = append(out, rel+": wire outside host assembly")
					}
				}
			}
			if regexp.MustCompile(`\bListenAndServe\b`).Match(data) {
				out = append(out, rel+": listener outside host lifecycle")
			}
			if (under(owner, "cmd") || under(owner, "internal/desktop")) && regexp.MustCompile(`\bNewService\s*\(`).Match(data) {
				out = append(out, rel+": service assembly in delivery shell")
			}
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

func TestProductionBoundaries(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	packages, err := dependencyGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) == 0 {
		t.Fatal("empty dependency graph")
	}
	violations := graphViolations(packages)
	source, err := sourceViolations(root)
	if err != nil {
		t.Fatal(err)
	}
	violations = append(violations, source...)
	if len(violations) > 0 {
		t.Fatalf("architecture boundaries:\n%s", strings.Join(violations, "\n"))
	}
}

func TestGraphDiscoversNewNestedPackagesAndIndirectBoundary(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"go.mod":                     "module " + strings.TrimSuffix(module, "/") + "\n\ngo 1.27.1\n",
		"cmd/example/main.go":        "package main\nimport _ \"github.com/rootkernel/gul/cmd/example/added\"\nfunc main(){}\n",
		"cmd/example/added/added.go": "package added\nimport _ \"github.com/rootkernel/gul/internal/storage\"\n",
		"internal/storage/store.go":  "package storage\nimport _ \"database/sql\"\n",
	}
	for name, body := range files {
		name = filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	graph, err := dependencyGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	bad := graphViolations(graph)
	if len(bad) != 1 || !strings.Contains(bad[0], "cmd/example/added -> "+module+"internal/storage") {
		t.Fatal("new helper escaped dependency graph", bad)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd/example/added/added.go"), []byte("package added\nimport _ \"strings\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	graph, err = dependencyGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if bad := graphViolations(graph); len(bad) != 0 {
		t.Fatal("allowed dependency refused", bad)
	}
}
func TestRetiredAndSourceBoundaryFixtures(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		allowed      bool
	}{
		{"internal/engine/ignored.go", "//go:build ignore\npackage engine\nimport _ \"database/sql\"\n", false},
		{"internal/host/new.go", "package host\nimport _ \"" + module + "contract/port\"\n", false},
		{"internal/host/runtime.go", "package host\nimport _ \"" + module + "contract/port\"\n", false},
		{"cmd/gul/new.go", "package main\nfunc x(){ NewService() }\n", false},
		{"internal/host/new.go", "package host\nfunc x(){ ListenAndServe() }\n", false},
		{"internal/session/new.go", "package session\n", false},
		{"api/generated/ts/gul/v1/new.ts", "export {};\n", false},
		{"frontend/src/new.ts", "import x from '../../api/generated/ts/gul/v1/gul_pb';\n", false},
		{"internal/delivery/api/new.go", "package api\nimport _ \"" + module + "api/generated/go/gul/v1\"\n", false},
		{"internal/files/contractprovider/new.go", "package files\nimport _ \"" + module + "contract/port\"\n", false},
		{"internal/deployment/new.go", "package deployment\nimport _ \"" + module + "api/other\"\n", false},
		{"internal/dolgoraev2/new.go", "package dolgoraev2\nimport _ \"google.golang.org/grpc\"\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			name := filepath.Join(root, tc.name)
			if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(name, []byte(tc.source), 0600); err != nil {
				t.Fatal(err)
			}
			bad, err := sourceViolations(root)
			if err != nil || (len(bad) == 0) != tc.allowed {
				t.Fatal("source boundary fixture", bad, err)
			}
		})
	}
}
func TestServiceStorageReachabilityAndAssemblyException(t *testing.T) {
	for _, owner := range []string{"internal/engine", "internal/dolgoraev2", "internal/cockpit/serviceclient"} {
		graph := []listedPackage{
			{ImportPath: module + owner, Imports: []string{module + "internal/helper"}},
			{ImportPath: module + "internal/helper", Imports: []string{module + "internal/storage"}},
			{ImportPath: module + "internal/storage", Imports: []string{"database/sql"}},
		}
		bad := graphViolations(graph)
		if len(bad) != 1 || !strings.Contains(bad[0], "transitive storage") {
			t.Fatal("helper concealed storage dependency", bad)
		}
		graph[1].Imports = []string{"strings"}
		if bad := graphViolations(graph); len(bad) != 0 {
			t.Fatal("service helper refused", bad)
		}
	}
	if bad := graphViolations([]listedPackage{
		{ImportPath: module + "cmd/gul", Imports: []string{module + "internal/host"}},
		{ImportPath: module + "internal/host", Imports: []string{module + "internal/storage"}},
		{ImportPath: module + "internal/storage", Imports: []string{"database/sql"}},
	}); len(bad) != 0 {
		t.Fatal("host assembly refused", bad)
	}
}
func TestAuthPasswordLimitsMatchBrowserContract(t *testing.T) {
	if auth.MinPasswordCharacters != gulv2.MinimumPasswordCharacters || auth.MaxPasswordBytes != gulv2.MaximumPasswordBytes {
		t.Fatal("auth password limits differ from the browser contract")
	}
}

func TestImportPolicyNegativeAndPositiveFixtures(t *testing.T) {
	for _, owner := range []string{"internal/delivery/api/new", "internal/desktop/new", "cmd/gul/new", "internal/app/new", "internal/domain/new", "internal/workspace/new", "internal/launch/new", "internal/files/new", "internal/host/new", "internal/deployment/new", "internal/auth/new", "internal/engine/new", "internal/provider/new", "internal/controller/new", "internal/gateway/new"} {
		for _, dep := range []string{"database/sql", module + "contract/scenario", module + "contract/scenario/helper", module + "test/acceptance/v2fixture", "github.com/wailsapp/wails/v3/pkg/application"} {
			if under(owner, "internal/desktop") && strings.HasPrefix(dep, "github.com/wailsapp/") {
				continue
			}
			if !forbiddenImport(owner, dep) {
				t.Errorf("negative fixture allowed %s -> %s", owner, dep)
			}
		}
	}
	for _, tc := range [][2]string{
		{"internal/storage/new", module + "internal/delivery/web"},
		{"internal/storage/new", module + "contract/port"},
		{"internal/storage/new", module + "api/generated/go/gul/v2"},
		{"internal/app/new", module + "internal/storage"},
		{"cmd/gul/new", module + "internal/storage"},
		{"internal/workspace/new", module + "contract/port"},
		{"internal/workspace/contractprovider/new", module + "internal/storage"},
		{"internal/auth/new", module + "internal/host"},
		{"internal/auth/new", module + "api/generated/go/gul/v2"},
		{"internal/domain/new", module + "internal/app"},
		{"internal/deployment/new", module + "api/generated/go/gul/v2"},
		{"internal/gateway/new", module + "internal/storage"},
		{"internal/gateway/new", module + "api/generated/go/gul/v2"},
	} {
		if !forbiddenImport(tc[0], tc[1]) {
			t.Error("negative fixture escaped", tc)
		}
	}
	for _, tc := range [][2]string{
		{"internal/storage/new", "database/sql"},
		{"internal/desktop", "github.com/wailsapp/wails/v3/pkg/application"},
		{"internal/engine", module + "internal/dolgoraev2"},
	} {
		if forbiddenImport(tc[0], tc[1]) {
			t.Error("positive fixture refused", tc)
		}
	}
}
func TestBrowserAndHTMLBoundaryFixtures(t *testing.T) {
	for _, source := range []string{"fetch('/api')", "new WebSocket('x')", "new XMLHttpRequest()", "new EventSource('x')", "navigator.sendBeacon('/x')", "window.postMessage('x')", "import('./x')", "localStorage.x", "sessionStorage.x", "node.innerHTML='x'", "dangerouslySetInnerHTML: {}", "indexedDB.open('x')", "import 'contract/generated'", "import x from 'wails/runtime'"} {
		if len(browserViolations("frontend/src/added/nested.jsx", source)) == 0 {
			t.Error("browser fixture escaped", source)
		}
	}
	if bad := browserViolations("frontend/src/memos-storage.ts", "window.sessionStorage.getItem('k')"); len(bad) != 0 {
		t.Error("memos-storage sessionStorage fixture refused", bad)
	}
	if len(browserViolations("frontend/src/memos-view.tsx", "window.sessionStorage.getItem('k')")) == 0 {
		t.Error("sessionStorage outside memos-storage escaped")
	}
	if len(browserViolations("frontend/src/memos-storage.ts", "window.localStorage.getItem('k')")) == 0 {
		t.Error("localStorage inside memos-storage escaped")
	}
	for _, source := range []string{"new PushManager()", "registration.pushManager.subscribe({})", "Notification.requestPermission()", "navigator.setAppBadge()", "navigator.clearAppBadge()"} {
		if len(browserViolations("frontend/src/added.ts", source)) == 0 {
			t.Error("PWA fixture escaped", source)
		}
		if bad := browserViolations("frontend/src/platform/added.ts", source); len(bad) != 0 {
			t.Error("platform fixture refused", bad)
		}
	}
	for _, source := range []string{`<a onclick="x()">x</a>`, `<script src="https://example.invalid/a.js"></script>`, `<link href="//example.invalid/a.css">`, `<script>alert(1)</script>`} {
		matched := false
		for _, re := range htmlBans {
			matched = matched || re.MatchString(source)
		}
		if !matched {
			t.Error("HTML fixture escaped", source)
		}
	}
	root := t.TempDir()
	name := filepath.Join(root, "frontend/src/added/nested.jsx")
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("fetch('/api')"), 0600); err != nil {
		t.Fatal(err)
	}
	bad, err := sourceViolations(root)
	if err != nil || len(bad) != 1 {
		t.Fatal("new browser subdirectory escaped", bad, err)
	}
}

func TestCockpitImportBoundaryFixtures(t *testing.T) {
	for _, owner := range []string{"internal/cockpit/serviceclient", "internal/cockpit/another/nested", "internal/cockpit/router", "internal/cockpit/fanin", "internal/cockpit/correlation"} {
		for _, dep := range []string{
			"internal/storage", "internal/delivery/web", "internal/desktop",
			"internal/app", "internal/engine", "internal/dolgoraev2", "api/generated/go/gul/v2",
		} {
			if !forbiddenImport(owner, module+dep) {
				t.Errorf("cockpit fixture escaped %s -> %s", owner, dep)
			}
		}
	}
	for _, dep := range []string{
		"database/sql", "golang.org/x/sync/singleflight", "github.com/google/uuid",
		module + "internal/cockpit/router", module + "internal/cockpit/fanin",
		module + "internal/cockpit/clirunner", module + "internal/cockpit/serviceclient",
		module + "internal/auth",
	} {
		if !forbiddenImport("internal/cockpit/correlation", dep) {
			t.Errorf("correlation leaf boundary escaped -> %s", dep)
		}
	}
	for _, dep := range []string{
		"context", "sync", "time",
		module + "internal/domain",
		module + "internal/cockpit/anchors",
		module + "internal/cockpit/contracts",
	} {
		if forbiddenImport("internal/cockpit/correlation", dep) {
			t.Errorf("allowed correlation dependency refused: %s", dep)
		}
	}
	for _, dep := range []string{"github.com/google/uuid", "golang.org/x/sys/unix", module + "internal/auth", module + "internal/cockpit/unregistered"} {
		for _, owner := range []string{"internal/cockpit/router", "internal/cockpit/fanin"} {
			if !forbiddenImport(owner, dep) {
				t.Error("restricted cockpit import escaped", owner, dep)
			}
		}
	}
	for _, fixture := range [][2]string{
		{"internal/cockpit/fanin", "context"},
		{"internal/cockpit/fanin", module + "internal/domain"},
		{"internal/cockpit/fanin", module + "internal/cockpit/contracts"},
		{"internal/cockpit/fanin", module + "internal/cockpit/serviceclient"},
		{"internal/cockpit/fanin", module + "internal/cockpit/clirunner"},
		{"internal/cockpit/fanin", module + "internal/cockpit/anchors"},
		{"internal/cockpit/router", "net/http"},
		{"internal/cockpit/router", module + "internal/domain"},
		{"internal/cockpit/router", module + "internal/cockpit/contracts"},
		{"internal/cockpit/router", module + "internal/cockpit/serviceclient"},
		{"internal/cockpit/router", module + "internal/cockpit/clirunner"},
		{"internal/cockpit/router", module + "internal/cockpit/anchors"},
		{"internal/cockpit/serviceclient", "net/http"},
		{"internal/cockpit/serviceclient", "golang.org/x/sys/unix"},
		{"internal/cockpit/serviceclient", module + "internal/domain"},
		{"internal/cockpit/serviceclient", module + "internal/cockpit/contracts"},
		{"internal/dolgoraev2", module + "internal/cockpit/serviceclient"},
	} {
		if forbiddenImport(fixture[0], fixture[1]) {
			t.Error("allowed cockpit dependency refused", fixture)
		}
	}
}

func TestAnchorImportBoundaryFixtures(t *testing.T) {
	const owner = "internal/cockpit/anchors/nested"
	if !forbiddenImport("internal/cockpit/anchors", "database/sql") {
		t.Error("anchors must reject direct imports of database/sql")
	}
	allowed := []string{"context", "os/exec", "golang.org/x/sys/unix"}
	forbidden := []string{
		module + "internal/domain", module + "internal/storage", module + "internal/delivery/web",
		module + "internal/desktop", module + "internal/app", module + "internal/engine",
		module + "internal/dolgoraev2", module + "api/generated/go/gul/v2",
		module + "internal/cockpit/contracts", "github.com/google/uuid", "golang.org/x/sys/cpu", "database/sql",
	}
	for _, dep := range allowed {
		if forbiddenImport(owner, dep) {
			t.Errorf("allowed anchor dependency refused: %s", dep)
		}
	}
	imports := append(allowed, forbidden...)
	graph := graphViolations([]listedPackage{{ImportPath: module + owner, Imports: imports}})
	// The graph has one additional transitive-storage report.
	if len(graph) != len(forbidden)+1 {
		t.Fatalf("unexpected anchor graph violations: %v", graph)
	}
	root := t.TempDir()
	dir := filepath.Join(root, owner)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var source strings.Builder
	source.WriteString("//go:build fixture_excluded\n\npackage nested\n")
	for _, dep := range imports {
		fmt.Fprintf(&source, "import _ %q\n", dep)
	}
	if err := os.WriteFile(filepath.Join(dir, "excluded.go"), []byte(source.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	violations, err := sourceViolations(root)
	if err != nil {
		t.Fatal(err)
	}
	want := make([]string, 0, len(forbidden))
	for _, dep := range forbidden {
		want = append(want, owner+"/excluded.go -> "+dep)
	}
	sort.Strings(want)
	if strings.Join(violations, "\n") != strings.Join(want, "\n") {
		t.Errorf("anchor source violations = %v, want %v", violations, want)
	}
}
