package archtest

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var deployTestNamePattern = regexp.MustCompile(`^TestDeploy(Unit|Int)_`)

func readTierPackages(t *testing.T, root, tier string) []string {
	t.Helper()
	cmd := exec.Command("bash", "scripts/go-test-tiers.sh", tier)
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go-test-tiers.sh %s failed: %v (%s)", tier, err, stderr.String())
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		t.Fatalf("go-test-tiers.sh %s returned no packages", tier)
	}
	return fields
}

func listTestBearingPackages(t *testing.T, root string) map[string]bool {
	t.Helper()
	found := make(map[string]bool)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "vendor" || name == "frontend" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		found["./"+filepath.ToSlash(rel)] = true
		return nil
	})
	if err != nil {
		t.Fatalf("walk test files: %v", err)
	}
	if len(found) == 0 {
		t.Fatal("discovered zero test-bearing Go packages")
	}
	return found
}

func TestPackageTierPartitionCompleteness(t *testing.T) {
	root := filepath.Join("..", "..")
	actual := listTestBearingPackages(t, root)
	routineTiers := []string{"prepare", "unit", "int", "e2e-system"}
	assigned := make(map[string]string, len(actual))
	for _, tier := range routineTiers {
		pkgs := readTierPackages(t, root, tier)
		seenInTier := make(map[string]bool, len(pkgs))
		for _, pkg := range pkgs {
			if !strings.HasPrefix(pkg, "./") {
				t.Errorf("tier %s contains non-relative package path %q", tier, pkg)
			}
			if seenInTier[pkg] {
				t.Errorf("tier %s lists duplicate package %s", tier, pkg)
			}
			seenInTier[pkg] = true
			if prev, dup := assigned[pkg]; dup {
				t.Errorf("package %s assigned to both %s and %s", pkg, prev, tier)
			}
			assigned[pkg] = tier
			if !actual[pkg] {
				t.Errorf("tier %s lists zero-test or missing package %s", tier, pkg)
			}
		}
	}
	for pkg := range actual {
		if _, ok := assigned[pkg]; !ok {
			t.Errorf("test-bearing package %s is unassigned in scripts/go-test-tiers.sh", pkg)
		}
	}
}

func callsRequireDeploy(fn *ast.FuncDecl) bool {
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if sel.Sel.Name == "RequireDeploy" {
			found = true
			return false
		}
		return true
	})
	return found
}

func TestDeployTierRegistryCompleteness(t *testing.T) {
	root := filepath.Join("..", "..")
	actualDeployUnit := make(map[string]bool)
	actualDeployInt := make(map[string]bool)
	fset := token.NewFileSet()

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "vendor" || name == "frontend" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		pkg := "./" + filepath.ToSlash(rel)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			name := fn.Name.Name
			if !strings.HasPrefix(name, "TestDeployUnit") && !strings.HasPrefix(name, "TestDeployInt") {
				continue
			}
			if !deployTestNamePattern.MatchString(name) {
				t.Errorf("%s: %s must match ^TestDeploy(Unit|Int)_", pkg, name)
				continue
			}
			if pkg == "./internal/archtest" {
				t.Errorf("%s: archtest must not define deploy test %s", pkg, name)
				continue
			}
			if !callsRequireDeploy(fn) {
				t.Errorf("%s: %s must call testutil.RequireDeploy(t)", pkg, name)
			}
			if strings.HasPrefix(name, "TestDeployUnit_") {
				actualDeployUnit[pkg] = true
			} else {
				actualDeployInt[pkg] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan deploy tests: %v", err)
	}

	checkRegistry := func(tier string, actual map[string]bool) {
		registered := readTierPackages(t, root, tier)
		regSet := make(map[string]bool, len(registered))
		for _, pkg := range registered {
			if regSet[pkg] {
				t.Errorf("tier %s lists duplicate package %s", tier, pkg)
			}
			regSet[pkg] = true
			if !actual[pkg] {
				t.Errorf("tier %s lists %s, which defines no matching %s tests", tier, pkg, tier)
			}
		}
		var missing []string
		for pkg := range actual {
			if !regSet[pkg] {
				missing = append(missing, pkg)
			}
		}
		slices.Sort(missing)
		for _, pkg := range missing {
			t.Errorf("package %s defines %s tests but is missing from scripts/go-test-tiers.sh %s", pkg, tier, tier)
		}
	}

	checkRegistry("deploy-unit", actualDeployUnit)
	checkRegistry("deploy-int", actualDeployInt)
}
