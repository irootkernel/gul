package archtest

import (
	"fmt"
	"go/ast"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
)

// Mulgae stays read-only (D49, D51; architecture §15.2.4). Each sensitive
// literal has exactly one owner site.
const mulgaeContractSite = "internal/cockpit/contracts/mulgae.go"

var (
	// Every 027e31a top-level command other than the admitted reads and
	// version, plus the MCP-only lifecycle names.
	mulgaeDeniedCommands = []string{"context", "help", "init", "doctor", "review", "report", "providers", "heartbeat", "roles",
		"excerpt", "config", "schema", "clean", "export", "start", "run", "cancel", "await", "preflight"}
	mulgaeDeniedFlags = []string{"--output-path", "--resume-run", "--objective", "--requirements", "--artist-brief",
		"--current-target-sha256", "--source-identity-sha256", "--evidence-index", "--include-unverified",
		"--authorize-live-request", "--provider"}
	mulgaeURIOwners = []string{"stripMulgaeURIs", "redactMulgaeContent"}
	mulgaeStatePath = regexp.MustCompile(`(?i)(^|[/\\])\.mulgae($|[/\\])`)
)

// mulgaeForbidden is the Mulgae hook of goViolations. clirunnerScope is a
// Mulgae-scoped node inside internal/cockpit/clirunner.
func mulgaeForbidden(name, function string, clirunnerScope bool, osAlias string, n ast.Node, reject func(ast.Node, string)) {
	switch v := n.(type) {
	case *ast.BasicLit, *ast.BinaryExpr:
		value := goString(n.(ast.Expr))
		command, _, _ := strings.Cut(value, " ")
		flag, _, _ := strings.Cut(value, "=")
		lower := strings.ToLower(value)
		switch {
		case clirunnerScope && slices.Contains(mulgaeDeniedCommands, command):
			reject(n, "forbidden Mulgae command")
		case slices.Contains(mulgaeDeniedFlags, flag):
			reject(n, "forbidden Mulgae flag")
		case strings.Contains(lower, "mulgae-command-result") && (name != mulgaeContractSite || function != "isMulgaeCommandResult"):
			reject(n, "names the Mulgae command-result schema outside its rejection")
		case (strings.Contains(lower, ".mulgae/") || strings.Contains(lower, "mulgae://")) &&
			(name != mulgaeContractSite || !slices.Contains(mulgaeURIOwners, function)):
			reject(n, "names Mulgae private state outside its redaction")
		}
	case *ast.CompositeLit:
		terminal, readID := false, ""
		for _, entry := range v.Elts {
			if kv, ok := entry.(*ast.KeyValueExpr); ok {
				switch goName(kv.Key) {
				case "Purpose":
					terminal = goName(kv.Value) == "PurposeTerminal"
				case "ReadID":
					readID = goString(kv.Value)
				}
			}
		}
		if terminal && readID != "inspect" && readID != "findings" {
			reject(v, "terminal Mulgae read is not a literal inspect or findings")
		}
	case *ast.CallExpr:
		selector, selected := v.Fun.(*ast.SelectorExpr)
		calls := []string{"Open", "ReadFile", "OpenFile", "Stat"}
		file := osAlias != "" && (selected && goName(selector.X) == osAlias && slices.Contains(calls, selector.Sel.Name) ||
			osAlias == "." && !selected && slices.Contains(calls, goName(v.Fun)))
		if file && len(v.Args) > 0 && artifactPath(v.Args[0], mulgaeStatePath) {
			reject(v, "direct Mulgae private state access")
		}
	}
}

func mulgaePolicy(t *testing.T) readOnlyPolicy {
	t.Helper()
	for _, policy := range readOnlyPolicies {
		if policy.tool == "mulgae" {
			return policy
		}
	}
	t.Fatal("missing Mulgae read-only policy")
	return readOnlyPolicy{}
}

// TestMulgaeReadOnly scans production code with the Mulgae policy alone and
// pins its read list to the delivered contract table.
func TestMulgaeReadOnly(t *testing.T) {
	policy := mulgaePolicy(t)
	if got := slices.Sorted(maps.Keys(policy.reads)); !slices.Equal(got, slices.Sorted(slices.Values(contracts.MulgaeReadIDs()))) {
		t.Fatalf("policy reads %v, contract reads %v", got, contracts.MulgaeReadIDs())
	}
	bad, err := policyViolations("../..", []readOnlyPolicy{policy})
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range bad {
		t.Error(issue)
	}
}

func TestMulgaeReadOnlyFixtures(t *testing.T) {
	policy := mulgaePolicy(t)
	const clirunnerMulgae = "internal/cockpit/clirunner/mulgae.go"
	const hostMulgae = "internal/host/cockpit_mulgae.go"
	for _, tc := range []struct {
		name, path, source string
		bad                bool
	}{
		{"review argv", clirunnerMulgae, `var argv = []string{"review", "--run", id}`, true},
		{"doctor argv", clirunnerMulgae, `func f() { args.argv = append(args.argv, "doctor") }`, true},
		{"assigned argv", clirunnerMulgae, `func f() { args.argv = mulgaeArgv(id) }`, true},
		{"readArgv return", cliPolicySource, `func readArgv() ([]string, error) { if tool == domain.ToolMulgae { return append(mulgaeArgv(id), "--output", "aquarium-json"), nil } }`, true},
		{"approved readArgv return", cliPolicySource, `func readArgv() ([]string, error) { if tool == domain.ToolMulgae { return append(args.argv, "--output", "aquarium-json"), nil } }`, false},
		{"approved flag", clirunnerMulgae, `func f() { args.token("--expected-publication-receipt", &p.PublicationReceipt, true) }`, false},
		{"unapproved flag token", clirunnerMulgae, `func f() { args.token("--provider", &p.Role, false) }`, true},
		{"include-unverified", "internal/added.go", `var flag = "--include-unverified"`, true},
		{"authorize-live-request", "internal/added.go", `var flag = "--authorize-live-request=true"`, true},
		{"private state read", "internal/added.go", `import "os"; var raw, _ = os.ReadFile(".mulgae/runs/x")`, true},
		{"private state path builder", "internal/added.go", `import "os"; func f() { dir := filepath.Join(root, ".mulgae"); os.Stat(dir) }`, true},
		{"command-result elsewhere", mulgaeContractSite, `func decode() bool { return schema == "mulgae-command-result.v27" }`, true},
		{"command-result owner", mulgaeContractSite, `func isMulgaeCommandResult(doc object) bool { return strings.HasPrefix(schema, "mulgae-command-result.") }`, false},
		{"private URI elsewhere", "internal/added.go", `var uri = ".mulgae/runs"`, true},
		{"private URI in another contract function", mulgaeContractSite, `func f() bool { return strings.Contains(s, "mulgae://") }`, true},
		{"strip owner", mulgaeContractSite, `func stripMulgaeURIs() bool { return strings.Contains(form, ".mulgae/") || strings.Contains(form, "mulgae://") }`, false},
		{"redaction owner", mulgaeContractSite, `func redactMulgaeContent() bool { return strings.Contains(form, ".mulgae/") || strings.Contains(form, "mulgae://") }`, false},
		{"router excerpt", "internal/cockpit/router/added.go", `var op = Request{Tool: domain.ToolMulgae, Operation: "excerpt"}`, true},
		{"router read", "internal/cockpit/router/added.go", `var op = Request{Tool: domain.ToolMulgae, Operation: "findings"}`, false},
		{"terminal content read", hostMulgae, `var req = clirunner.Request{ReadID: "read-finding", Purpose: clirunner.PurposeTerminal}`, true},
		{"terminal dynamic read", "internal/added.go", `func f(id string) { _ = clirunner.Request{ReadID: id, Purpose: clirunner.PurposeTerminal} }`, true},
		{"terminal literal reads", hostMulgae, `var reqs = []clirunner.Request{{ReadID: "inspect", Purpose: clirunner.PurposeTerminal}, {ReadID: "findings", Purpose: clirunner.PurposeTerminal}}`, false},
		{"contract probe", clirunnerMulgae, `var argv = []string{"version", "--contract", "--json"}`, true},
		{"approved probe", clirunnerMulgae, `var argv = []string{"version", "--json"}`, false},
		{"schema key in contracts", mulgaeContractSite, `func f(doc object) any { return doc["schema"] }`, false},
		{"review word in host", hostMulgae, `func f(viewer fanin.Viewer) bool { return viewer.Review != "" && kind == "review" }`, false},
		{"review word in contracts", mulgaeContractSite, `var kinds = []string{"review", "run"}`, false},
		{"frontend reviews route", "frontend/src/reviews-view.tsx", `fetch("/gul.v2.Cockpit/Review")`, true},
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
	for _, command := range mulgaeDeniedCommands {
		t.Run(command, func(t *testing.T) {
			raw := fmt.Appendf(nil, "package fixture\nvar argv = []string{%q}", command)
			if violations, err := policy.goViolations(clirunnerMulgae, raw); err != nil || len(violations) == 0 {
				t.Fatalf("unflagged Mulgae command %q: %v, %v", command, violations, err)
			}
			// The command rule is limited to the CLI runner package.
			if violations, err := policy.goViolations(hostMulgae, raw); err != nil || len(violations) != 0 {
				t.Fatalf("host literal %q flagged: %v, %v", command, violations, err)
			}
		})
	}
}
