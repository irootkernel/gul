package host

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/reviews"
)

// mulgaeShim writes a test-owned #!/bin/sh wrapper that traces argv and
// then runs body.
func mulgaeShim(t *testing.T, real *reviews.Isolated, name, body string) (string, string) {
	t.Helper()
	trace := filepath.Join(real.Env["TMPDIR"], name+".calls")
	shim := filepath.Join(real.Env["TMPDIR"], name)
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + trace + "'\n" + body
	if err := os.WriteFile(shim, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return shim, trace
}

func mulgaeTrace(t *testing.T, trace string) []string {
	t.Helper()
	raw, err := os.ReadFile(trace)
	if err != nil {
		t.Fatalf("missing Mulgae trace: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func mulgaeRealHost(t *testing.T, real *reviews.Isolated, shim string) (*platformFixture, string) {
	t.Helper()
	f := newPlatform(t)
	id := f.register(t, ".")
	sorage := f.sorage.registration(true)
	sorage.WorkspaceIds = []string{id}
	f.desktop.save(t, sorage)
	savePlatformCLIRegistration(t, f, reviews.Registration(shim, real.Env), id)
	return f, id
}

// mulgaeWildcardHealthy proves a Mulgae failure does not invalidate the
// wildcard Watch for the other tools.
func mulgaeWildcardHealthy(t *testing.T, f *platformFixture, id string) {
	t.Helper()
	stream := f.remote.openCockpitWatch(t, map[string]any{"workspace": id, "focus": "focused"}, 15*time.Second)
	stream.until(t, func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolSorage && frame.Type == "snapshot" && platformFrameTitle(frame) == "sorage-initial"
	})
	stream.close()
}

func TestMulgae027e31aIncompatible(t *testing.T) {
	real := reviews.IsolatedEnvironment(t)
	raw, err := real.Command(t, real.Project, "version", "--json").Output()
	if err != nil || string(raw) != "{\"name\":\"mulgae\",\"version\":\"v0.1.29\"}\n" {
		t.Fatalf("unexpected Mulgae handshake: %q (%v)", raw, err)
	}
	shim, trace := mulgaeShim(t, real, "mulgae-trace", "exec '"+real.Binary+"' \"$@\"\n")
	f, id := mulgaeRealHost(t, real, shim)
	unchanged := reviews.Unchanged(t, filepath.Join(f.root, "Workspace"))

	platformRow(t, f.remote.list(t, "mulgae", id), domain.ToolMulgae, domain.ToolIncompatible)
	entry := f.host.cockpitTools.registered[domain.ToolMulgae]
	entry.mu.Lock()
	active, registrationErr := entry.cli, entry.err
	entry.mu.Unlock()
	if active != nil || !errors.Is(registrationErr, contracts.ErrIncompatible) {
		t.Fatalf("expected Mulgae to fail at registration: %v", registrationErr)
	}
	for _, in := range []*clirunner.ReadParams{nil, {RunID: reviews.RunA}} {
		operation := "runs list"
		if in != nil {
			operation = "status"
		}
		platformStaticError(t, f.remote.invoke(t, mulgaeRequestFor(id, operation, in), http.StatusConflict), "incompatible", contracts.ActionIncompatible)
	}
	f.remote.request(t, platformWatch, map[string]any{"tool": "mulgae", "workspace": id, "review": reviews.RunA}, http.StatusConflict, nil)
	mulgaeWildcardHealthy(t, f, id)
	for _, call := range mulgaeTrace(t, trace) {
		if call != "version --json" {
			t.Fatalf("incompatible Mulgae executed %q", call)
		}
	}
	unchanged()
}

func mulgaeRequestFor(id, operation string, params *clirunner.ReadParams) router.Request {
	return router.Request{Tool: domain.ToolMulgae, Operation: operation, Workspace: id, CLI: params}
}

func TestMulgae027e31aCommandResultRejected(t *testing.T) {
	real := reviews.IsolatedEnvironment(t)
	// Captures: the released build answers --output json with v27 documents.
	for _, command := range []string{"status", "inspect"} {
		cmd := real.Command(t, real.Project, command, "--run", reviews.RunA, "--output", "json")
		out, err := cmd.Output()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() == 0 {
			t.Fatalf("%s capture: %v", command, err)
		}
		var doc map[string]any
		if json.Unmarshal(out, &doc) != nil || doc["schema_version"] != "mulgae-command-result.v27" {
			t.Fatalf("%s capture: %s", command, out)
		}
		t.Logf("%s --output json exited %d", command, exit.ExitCode())
		code := exit.ExitCode()
		registration := contracts.ReadRegistration{Tool: domain.ToolMulgae, ID: command, Profile: contracts.ProfileAquarium,
			ToolVersion: reviews.Version, Schemas: []string{contracts.MulgaeReadBinding(command)}, Remote: true, Errors: reviews.Handshake().Errors}
		if _, err := contracts.DecodeRead(registration, contracts.ReadInput{Body: out, ExitCode: &code}); !errors.Is(err, contracts.ErrMulgaeCommandResult) {
			t.Fatalf("%s decoded: %v", command, err)
		}
	}

	handshake := filepath.Join(real.Env["TMPDIR"], "handshake.json")
	if err := os.WriteFile(handshake, []byte(reviews.HandshakeJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	// With translation: Gul's aquarium-json argv becomes --output json in <P>.
	translate := `if [ "$*" = "version --json" ]; then exec /bin/cat '` + handshake + `'; fi
root=
skip=
for arg do
  shift
  case $skip in
    root) root=$arg; skip=; continue;;
    output) skip=; continue;;
  esac
  case $arg in
    --project-root) skip=root; continue;;
    --output) skip=output; continue;;
  esac
  set -- "$@" "$arg"
done
cd "$root" || exit 90
exec '` + real.Binary + `' "$@" --output json
`
	shim, trace := mulgaeShim(t, real, "mulgae-translate", translate)
	f, id := mulgaeRealHost(t, real, shim)
	workspace := filepath.Join(f.root, "Workspace")
	// Both shims spawn the real binary with the Workspace as its root.
	unchanged := reviews.Unchanged(t, workspace)
	platformRow(t, f.remote.list(t, "mulgae", id), domain.ToolMulgae, domain.ToolCompatible)
	platformStaticError(t, f.remote.invoke(t, mulgaeRequestFor(id, "status", &clirunner.ReadParams{RunID: reviews.RunA}), http.StatusConflict),
		"incompatible", contracts.ActionIncompatible)
	platformRow(t, f.remote.list(t, "mulgae", id), domain.ToolMulgae, domain.ToolIncompatible)
	calls := mulgaeTrace(t, trace)
	read := calls[len(calls)-1]
	if read != "status --run "+reviews.RunA+" --output aquarium-json --project-root "+workspace {
		t.Fatalf("Gul read argv %q", read)
	}
	mulgaeWildcardHealthy(t, f, id)

	// Without translation: the build rejects aquarium-json with exit 2 and
	// empty stdout, which is incompatible too.
	passthrough := `if [ "$*" = "version --json" ]; then exec /bin/cat '` + handshake + `'; fi
exec '` + real.Binary + `' "$@"
`
	shim, trace = mulgaeShim(t, real, "mulgae-passthrough", passthrough)
	savePlatformCLIRegistration(t, f, reviews.Registration(shim, real.Env), id)
	platformRow(t, f.remote.list(t, "mulgae", id), domain.ToolMulgae, domain.ToolCompatible)
	platformStaticError(t, f.remote.invoke(t, mulgaeRequestFor(id, "status", &clirunner.ReadParams{RunID: reviews.RunA}), http.StatusConflict),
		"incompatible", contracts.ActionIncompatible)
	platformRow(t, f.remote.list(t, "mulgae", id), domain.ToolMulgae, domain.ToolIncompatible)
	if calls := mulgaeTrace(t, trace); !strings.HasSuffix(calls[len(calls)-1], "--output aquarium-json --project-root "+workspace) {
		t.Fatalf("passthrough argv %q", calls[len(calls)-1])
	}
	unchanged()
}
