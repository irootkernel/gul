// mulgae-fixture serves scripted EPIC-021/EPIC-022 Mulgae observation
// responses for Gul tests. It never writes into the project.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rootkernel/gul/test/acceptance/reviews"
)

func main() { os.Exit(run()) }

func run() int {
	binary, err := os.Executable()
	if err != nil {
		return 90
	}
	raw, err := os.ReadFile(binary + ".json")
	var config reviews.Config
	if err != nil || json.Unmarshal(raw, &config) != nil {
		return 90
	}
	dir, err := os.Getwd()
	if err != nil {
		return 90
	}
	args := os.Args[1:]
	var names []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		names = append(names, name)
	}
	slices.Sort(names)
	record, err := json.Marshal(reviews.Call{Argv: args, Dir: dir, Env: names})
	if err != nil {
		return 90
	}
	trace, err := os.OpenFile(binary+".calls", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return 90
	}
	_, err = trace.Write(append(record, '\n'))
	if closeErr := trace.Close(); err != nil || closeErr != nil {
		return 90
	}
	if slices.Equal(args, []string{"version", "--json"}) {
		handshake, err := json.Marshal(config.Handshake)
		if err != nil {
			return 90
		}
		os.Stdout.Write(append(handshake, '\n'))
		return 0
	}
	rest, root, ok := strip(args)
	if !ok {
		return reply(reviews.ErrorResponse("invalid_command_usage"))
	}
	physical, err := filepath.EvalSymlinks(root)
	project, found := config.Projects[root]
	if err != nil || physical != root || !found {
		return reply(reviews.ErrorResponse("invalid_command_usage"))
	}
	response, known := project.Responses[strings.Join(rest, "\x00")]
	if !known {
		return reply(reviews.ErrorResponse("artifact_unavailable"))
	}
	return reply(response)
}

// strip removes the --output aquarium-json and --project-root pairs, which
// the canonical key excludes.
func strip(args []string) ([]string, string, bool) {
	var rest []string
	var root string
	output := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--output":
			if i+1 == len(args) || args[i+1] != "aquarium-json" || output {
				return nil, "", false
			}
			output = true
			i++
		case "--project-root":
			if i+1 == len(args) || root != "" || !filepath.IsAbs(args[i+1]) {
				return nil, "", false
			}
			root = args[i+1]
			i++
		default:
			rest = append(rest, args[i])
		}
	}
	return rest, root, output && root != ""
}

func reply(response reviews.Response) int {
	if response.Stdout != "" {
		os.Stdout.WriteString(response.Stdout + "\n")
	}
	return response.Exit
}
