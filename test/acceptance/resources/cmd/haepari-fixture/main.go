// haepari-fixture serves the E26-T3 Resources scenario state (PLAN §3.4.1) on
// an isolated fixture socket for a browser campaign against an isolated Gul
// Candidate. It is test-only: it never reads a Haepari home or socket.
//
// It prints one JSON line {root, socket, installation_id, refs, holder}, then
// reads one command per line from stdin and answers each with {"ok":true} or
// {"error":"..."}. EOF or "quit" closes the fixture and removes its root.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/test/acceptance/resources"
	"github.com/rootkernel/gul/test/acceptance/reviews"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, in io.Reader, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("haepari-fixture", flag.ContinueOnError)
	flags.SetOutput(errOut)
	projects := map[string]*string{
		"a": flags.String("project-a", "", "Git repository attached as Workspace A"),
		"b": flags.String("project-b", "", "Git repository attached as Workspace B"),
		"c": flags.String("project-c", "", "Git repository that stays unattached"),
	}
	installation := flags.String("installation", resources.DefaultInstallation, "installation_id the fixture reports")
	scenario := flags.String("scenario", "t3", "scenario state; only t3")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *scenario != "t3" || flags.NArg() != 0 {
		fmt.Fprintln(errOut, "haepari-fixture: --scenario t3 and no positional arguments")
		return 2
	}
	refs := map[string]string{}
	for name, path := range projects {
		ref, err := repoRef(*path)
		if err != nil {
			fmt.Fprintf(errOut, "haepari-fixture: project %s: %v\n", name, err)
			return 2
		}
		refs[name] = ref
	}
	base, err := resources.LoadDefaultState()
	if err != nil {
		fmt.Fprintln(errOut, "haepari-fixture:", err)
		return 1
	}
	state := resources.ScenarioState(base, resources.ScenarioRefs{A: refs["a"], B: refs["b"], C: refs["c"]}, reviews.LockWaitingHolder())
	fx, err := resources.Serve(resources.Options{InstallationID: *installation, State: &state})
	if err != nil {
		fmt.Fprintln(errOut, "haepari-fixture:", err)
		return 1
	}
	defer fx.Close()
	encode := json.NewEncoder(out)
	if err := encode.Encode(map[string]any{"root": fx.Root, "socket": fx.Socket, "installation_id": *installation,
		"refs": refs, "holder": reviews.LockWaitingHolder()}); err != nil {
		return 1
	}
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) == 0 {
			continue
		}
		reply, err := command(fx, state, fields)
		if err != nil {
			reply = map[string]any{"error": err.Error()}
		}
		if encode.Encode(reply) != nil || fields[0] == "quit" {
			return 0
		}
	}
	return 0
}

// repoRef reads the aq:git:repo ref from the opened directory (D12).
func repoRef(path string) (string, error) {
	if path == "" {
		return "", errors.New("path required")
	}
	dir, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	found, err := anchors.Discover(context.Background(), dir)
	if err != nil {
		return "", err
	}
	if found.Repo == "" {
		return "", errors.New("not a Git repository")
	}
	return string(found.Repo), nil
}

var operations = []string{"describe", "operations", "resources.list", "resource.inspect", "jobs.list", "inspect", "events",
	"locks.list", "changes.wait", "submit", "cancel", "lock.wait", "resource.doctor", "operator.projection"}

func command(fx *resources.Fixture, scenario resources.State, fields []string) (map[string]any, error) {
	ok := map[string]any{"ok": true}
	arity := func(n ...int) error {
		if !slices.Contains(n, len(fields)-1) {
			return fmt.Errorf("%s: wrong argument count", fields[0])
		}
		return nil
	}
	arg := func(i int) string {
		if i < len(fields) {
			return fields[i]
		}
		return ""
	}
	switch fields[0] {
	case "advance":
		fx.Advance()
	case "rotate-epoch":
		fx.RotateEpoch()
	case "fail":
		if err := arity(1, 2); err != nil {
			return nil, err
		}
		fx.Fail(fields[1], arg(2))
	case "fail-open":
		if err := arity(2); err != nil {
			return nil, err
		}
		fx.FailOpen(fields[1], fields[2])
	case "drop-stream":
		if err := arity(1); err != nil {
			return nil, err
		}
		fx.DropStream(fields[1])
	case "purge":
		if err := arity(2); err != nil {
			return nil, err
		}
		floor, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil {
			return nil, err
		}
		fx.Purge(fields[1], floor)
	case "handover":
		fx.Update(resources.Handover)
	case "empty":
		fx.Update(func(s *resources.State) {
			s.Resources, s.Jobs, s.Locks = []map[string]any{}, []map[string]any{}, []map[string]any{}
		})
	case "restore":
		fx.Set(scenario)
	case "installation":
		if err := arity(1); err != nil {
			return nil, err
		}
		fx.SetInstallation(fields[1])
	case "describe-status":
		if err := arity(2); err != nil {
			return nil, err
		}
		status, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, err
		}
		fx.DescribeStatus(status, fields[2])
	case "drop-describe":
		fx.DropDescribe()
	case "stop":
		return ok, fx.Stop()
	case "serve":
		return ok, fx.Serve()
	case "restart":
		return ok, fx.Restart()
	case "remove-root":
		return ok, fx.Close()
	case "audit-advances":
		if err := arity(1); err != nil || fields[1] != "on" && fields[1] != "off" {
			return nil, errors.New("audit-advances on|off")
		}
		fx.SetAuditAdvances(fields[1] == "on")
	case "counts":
		counts := map[string]int{}
		for _, op := range operations {
			counts[op] = fx.RequestCount(op)
		}
		return map[string]any{"ok": true, "counts": counts}, nil
	case "quit":
	default:
		return nil, fmt.Errorf("unknown command %q", fields[0])
	}
	return ok, nil
}
