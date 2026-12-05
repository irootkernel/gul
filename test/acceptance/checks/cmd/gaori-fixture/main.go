// gaori-fixture serves non-normative, scripted I4 responses for Gul tests.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rootkernel/gul/test/acceptance/checks"
)

func main() { os.Exit(run()) }

func run() int {
	binary, err := os.Executable()
	if err != nil {
		return 90
	}
	raw, err := os.ReadFile(binary + ".json")
	var config checks.Config
	if err != nil || json.Unmarshal(raw, &config) != nil {
		return 90
	}
	dir, err := os.Getwd()
	if err != nil {
		return 90
	}
	args := os.Args[1:]
	record, err := json.Marshal(checks.Call{Dir: dir, Argv: args})
	if err != nil {
		return 90
	}
	trace, err := os.OpenFile(binary+".calls", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return 90
	}
	_, err = trace.Write(append(record, '\n'))
	closeErr := trace.Close()
	if err != nil || closeErr != nil {
		return 90
	}
	if slices.Equal(args, []string{"version", "--json"}) || slices.Equal(args, []string{"version", "--contract", "--json"}) {
		if dir != "/" {
			return 91
		}
		return output(config.Handshake, 0)
	}
	if !slices.Contains(args, "--json") {
		return 91
	}
	for _, entry := range config.Handshake.ReadSchemas {
		command := strings.Fields(entry.Command)
		if !slices.Equal(args[:min(len(args), len(command))], command) {
			continue
		}
		if entry.Remote == nil || !*entry.Remote {
			return 91
		}
		return read(config, entry.Command, entry.Schema, entry.Target, dir, args[len(command):])
	}
	return 91
}

func read(config checks.Config, command, schema string, target *string, dir string, args []string) int {
	var root string
	if target != nil && *target == "none" {
		if dir != "/" || slices.Contains(args, "--repo") {
			return 91
		}
	} else {
		root = flag(args, "--repo")
		physical, err := filepath.EvalSymlinks(root)
		if err != nil || !filepath.IsAbs(root) || physical != root {
			return 91
		}
	}
	checkout, found := config.Targets[root]
	if !found {
		return 91
	}
	marker := command == "runs list" && flag(args, "--limit") == "1" && slices.Contains(args, "--include-running")
	if checkout.Empty || checkout.ProbeOnly && !marker {
		return output(map[string]any{"schema": "gaori.error/v1", "tool_version": config.Handshake.Version,
			"error": map[string]any{"code": "config_not_found", "retryable": false}}, 2)
	}
	data := checkout.Responses[command]
	reply := map[string]any{"schema": schema, "tool_version": config.Handshake.Version,
		"source": map[string]string{"revision": checkout.Revision}}
	if command == "runs list" {
		cursor := flag(args, "--cursor")
		switch {
		case marker:
			data = json.RawMessage(`{"runs":[]}`)
		case cursor != "" && cursor == checkout.Cursor:
			data = checkout.NextPage
			reply["page"] = map[string]any{"next_cursor": nil}
		case cursor != "":
			return 91
		case checkout.Cursor != "":
			reply["page"] = map[string]string{"next_cursor": checkout.Cursor}
		}
	}
	if len(data) == 0 {
		return 91
	}
	reply["data"] = data
	return output(reply, 0)
}

func flag(args []string, name string) string {
	if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func output(value any, status int) int {
	if err := json.NewEncoder(os.Stdout).Encode(value); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 90
	}
	return status
}
