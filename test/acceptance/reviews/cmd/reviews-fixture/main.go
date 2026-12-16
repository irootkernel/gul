// reviews-fixture drives a built mulgae-fixture outside go test, for the
// E26-T4 browser campaign against an isolated Gul Candidate (PLAN §3.4.2).
// It is test-only: it writes only the fixture's <binary>.json and reads its
// <binary>.calls, and it never touches a Mulgae home or a project.
//
// It installs the t4 scenario for Workspaces A and B, prints one JSON line
// {binary, projects, runs, receipts, holder}, then reads one command per
// line from stdin and answers each with {"ok":true}, a result object or
// {"error":"..."}. Every state change is one atomic WriteConfig.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/test/acceptance/reviews"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

type host struct {
	binary   string
	projects map[string]string // "a", "b" -> physical root
	config   reviews.Config
}

func run(args []string, in io.Reader, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("reviews-fixture", flag.ContinueOnError)
	flags.SetOutput(errOut)
	binary := flags.String("binary", "", "a built mulgae-fixture executable")
	paths := map[string]*string{
		"a": flags.String("project-a", "", "Git root attached as Workspace A"),
		"b": flags.String("project-b", "", "Git root attached as Workspace B"),
	}
	scenario := flags.String("scenario", "t4", "scenario state; only t4")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *scenario != "t4" || flags.NArg() != 0 || *binary == "" {
		fmt.Fprintln(errOut, "reviews-fixture: --binary, --scenario t4 and no positional arguments")
		return 2
	}
	h := &host{binary: *binary, projects: map[string]string{}}
	for name, path := range paths {
		physical, err := physicalRoot(*path)
		if err != nil {
			fmt.Fprintf(errOut, "reviews-fixture: project %s: %v\n", name, err)
			return 2
		}
		h.projects[name] = physical
	}
	if h.projects["a"] == h.projects["b"] {
		fmt.Fprintln(errOut, "reviews-fixture: projects A and B must differ")
		return 2
	}
	if err := h.restore(); err != nil {
		fmt.Fprintln(errOut, "reviews-fixture:", err)
		return 1
	}
	encode := json.NewEncoder(out)
	if err := encode.Encode(map[string]any{"binary": h.binary, "projects": h.projects,
		"runs":     map[string]string{"a": reviews.RunA, "b": reviews.RunB, "c": reviews.RunC},
		"receipts": map[string]string{"a": reviews.ReceiptA, "b": reviews.ReceiptB}, "holder": reviews.LockWaitingHolder()}); err != nil {
		return 1
	}
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) == 0 {
			continue
		}
		reply, err := h.command(fields)
		if err != nil {
			reply = map[string]any{"error": err.Error()}
		}
		if encode.Encode(reply) != nil || fields[0] == "quit" {
			return 0
		}
	}
	return 0
}

// physicalRoot is the EvalSymlinks form of an existing Git root: the
// fixture answers only the exact --project-root Gul sends.
func physicalRoot(path string) (string, error) {
	if path == "" || !filepath.IsAbs(path) {
		return "", errors.New("absolute path required")
	}
	physical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(physical, ".git")); err != nil {
		return "", errors.New("not a Git root")
	}
	return physical, nil
}

var page1 = reviews.Key("runs list", clirunner.ReadParams{})

// scenario is reviews.Scenario plus the two t4 transforms: advisory
// decisions on row (b) (TE-F8) and the REQ-1 requirement report (TE-F6).
func scenario(root string) (reviews.Project, error) {
	project := reviews.Scenario(root)
	var doc map[string]any
	if err := json.Unmarshal([]byte(project.Responses[page1].Stdout), &doc); err != nil {
		return project, err
	}
	data, _ := doc["data"].(map[string]any)
	runs, _ := data["runs"].([]any)
	if len(runs) != 3 {
		return project, errors.New("scenario runs page changed")
	}
	rowB, _ := runs[1].(map[string]any)
	if rowB["run_id"] != reviews.RunB {
		return project, errors.New("scenario row (b) moved")
	}
	rowB["ci_decision"], rowB["content_verdict"] = "pass", "pass"
	raw, err := json.Marshal(doc)
	if err != nil {
		return project, err
	}
	project.Responses[page1] = reviews.Response{Stdout: string(raw)}
	requirement := clirunner.ReadParams{RunID: reviews.RunB, Requirement: "REQ-1", PublicationReceipt: reviews.ReceiptB}
	project.Responses[reviews.Key("read-report", requirement)] = reviews.Response{Stdout: reviews.Envelope("mulgae.report-content/v1",
		reviews.ReceiptB, map[string]any{"run_id": reviews.RunB, "publication_receipt": reviews.ReceiptB, "requirement_id": "REQ-1",
			"media_type": "application/json", "encoding": "utf8", "offset": 0, "total_bytes": len(reviews.ContentText),
			"returned_bytes": len(reviews.ContentText), "next_offset": nil, "content_sha256": reviews.ContentF001,
			"content": reviews.ContentText, "reasons": []any{}})}
	return project, nil
}

func (h *host) restore() error {
	h.config = reviews.Config{Handshake: reviews.Handshake(), Projects: map[string]reviews.Project{}}
	for _, root := range h.projects {
		project, err := scenario(root)
		if err != nil {
			return err
		}
		h.config.Projects[root] = project
	}
	return reviews.WriteConfig(h.binary, h.config)
}

func (h *host) project(name string) (reviews.Project, error) {
	root, ok := h.projects[name]
	if !ok {
		return reviews.Project{}, fmt.Errorf("project %q is not a or b", name)
	}
	return h.config.Projects[root], nil
}

// runID accepts a, b or c, or a full run ID.
func runID(value string) string {
	switch value {
	case "a":
		return reviews.RunA
	case "b":
		return reviews.RunB
	case "c":
		return reviews.RunC
	}
	return value
}

// readKey parses "runs list" or "status <run>" from fields.
func readKey(fields []string) (string, []string, error) {
	switch {
	case len(fields) >= 2 && fields[0] == "runs" && fields[1] == "list":
		return page1, fields[2:], nil
	case len(fields) >= 2 && fields[0] == "status":
		key, err := clirunner.MulgaeKeyArgs("status", clirunner.ReadParams{RunID: runID(fields[1])})
		return key, fields[2:], err
	}
	return "", nil, errors.New("read must be \"runs list\" or \"status <run>\"")
}

func (h *host) command(fields []string) (map[string]any, error) {
	ok := map[string]any{"ok": true}
	write := func() (map[string]any, error) { return ok, reviews.WriteConfig(h.binary, h.config) }
	switch fields[0] {
	case "running-a", "complete-a":
		if len(fields) != 1 {
			return nil, errors.New(fields[0] + ": no arguments")
		}
		state := "running"
		if fields[0] == "complete-a" {
			state = "completed"
		}
		key := reviews.Key("status", clirunner.ReadParams{RunID: reviews.RunA})
		for _, project := range h.config.Projects {
			project.Responses[key] = reviews.StatusA(state)
		}
		return write()
	case "fail":
		if len(fields) < 2 {
			return nil, errors.New("fail <a|b> <runs list|status <run>> <code>")
		}
		project, err := h.project(fields[1])
		if err != nil {
			return nil, err
		}
		key, rest, err := readKey(fields[2:])
		if err != nil {
			return nil, err
		}
		if len(rest) != 1 {
			return nil, errors.New("fail: one error code")
		}
		project.Responses[key] = reviews.ErrorResponse(rest[0])
		return write()
	case "empty":
		if len(fields) != 2 {
			return nil, errors.New("empty <a|b>")
		}
		project, err := h.project(fields[1])
		if err != nil {
			return nil, err
		}
		emptyRev := "sha256:" + strings.Repeat("3", 64)
		project.Responses[page1] = reviews.Response{Stdout: reviews.Envelope("mulgae.runs-list/v1", emptyRev,
			map[string]any{"revision": emptyRev, "next_cursor": nil, "omitted_count": 0, "runs": []any{}, "reasons": []any{}}, nil)}
		return write()
	case "negative":
		if len(fields) != 3 {
			return nil, errors.New("negative <a|b> <kind>")
		}
		project, err := h.project(fields[1])
		if err != nil {
			return nil, err
		}
		response, err := negative(fields[2])
		if err != nil {
			return nil, err
		}
		project.Responses[page1] = response
		return write()
	case "restore":
		return ok, h.restore()
	case "handshake":
		if len(fields) != 2 || fields[1] != "draft" && fields[1] != "legacy" {
			return nil, errors.New("handshake draft|legacy")
		}
		h.config.Handshake = reviews.Handshake()
		if fields[1] == "legacy" {
			h.config.Handshake.ReadSchemas = nil
		}
		return write()
	case "calls":
		return h.calls()
	case "commands":
		calls, err := readCalls(h.binary)
		if err != nil {
			return nil, err
		}
		set := map[string]bool{}
		for _, call := range calls {
			set[commandName(call.Argv)] = true
		}
		names := make([]string, 0, len(set))
		for name := range set {
			names = append(names, name)
		}
		sort.Strings(names)
		return map[string]any{"commands": names}, nil
	case "quit":
		return ok, nil
	}
	return nil, fmt.Errorf("unknown command %q", fields[0])
}

func negative(kind string) (response reviews.Response, err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("unknown negative %q", kind)
		}
	}()
	return reviews.Negative(kind), nil
}

// readCalls parses <binary>.calls without a testing.TB.
func readCalls(binary string) ([]reviews.Call, error) {
	raw, err := os.ReadFile(binary + ".calls")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var calls []reviews.Call
	decode := json.NewDecoder(strings.NewReader(string(raw)))
	for decode.More() {
		var call reviews.Call
		if err := decode.Decode(&call); err != nil {
			return nil, err
		}
		calls = append(calls, call)
	}
	return calls, nil
}

// commandName is the read ID of one argv: "version --json", "runs list" or
// the first word.
func commandName(argv []string) string {
	switch {
	case slices.Equal(argv, []string{"version", "--json"}):
		return "version --json"
	case len(argv) >= 2 && argv[0] == "runs" && argv[1] == "list":
		return "runs list"
	case len(argv) == 0:
		return ""
	}
	return argv[0]
}

func flagValue(argv []string, name string) string {
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == name {
			return argv[i+1]
		}
	}
	return ""
}

// calls counts <binary>.calls per project, command, read ID and receipt.
// The handshake is included; it carries no project.
func (h *host) calls() (map[string]any, error) {
	calls, err := readCalls(h.binary)
	if err != nil {
		return nil, err
	}
	projects, commands, reads, receipts := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	names := map[string]string{h.projects["a"]: "a", h.projects["b"]: "b"}
	for _, call := range calls {
		command := commandName(call.Argv)
		commands[command]++
		if command == "version --json" {
			continue
		}
		project := names[flagValue(call.Argv, "--project-root")]
		if project == "" {
			project = "other"
		}
		projects[project]++
		read := command
		if run := flagValue(call.Argv, "--run"); run != "" {
			read += " " + run
		}
		reads[read]++
		if receipt := flagValue(call.Argv, "--expected-publication-receipt"); receipt != "" {
			receipts[receipt]++
		}
	}
	return map[string]any{"total": len(calls), "projects": projects, "commands": commands, "reads": reads, "receipts": receipts}, nil
}
