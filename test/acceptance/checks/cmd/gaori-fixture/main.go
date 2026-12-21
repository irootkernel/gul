// gaori-fixture serves non-normative, scripted I4 responses for Gul tests.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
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
	data := checkout.Responses[command]
	if command == contracts.GaoriConfigCheckID {
		switch {
		case checkout.Empty:
			return failure(config, "config_not_found", 2)
		case checkout.InvalidConfig:
			return failure(config, "config_invalid", 2)
		}
		data = json.RawMessage(`{"config_path":".gaori/tester.yaml","schema_version":2,"command_count":1}`)
	}
	reply := map[string]any{"schema": schema, "tool_version": config.Handshake.Version,
		"source": map[string]string{"revision": checkout.Revision}}
	if command == "runs list" {
		contextRef := flag(args, "--context-ref")
		if contextRef != "" {
			if !slices.Contains(config.Handshake.Capabilities, "context_refs") {
				// Simulate live OBSRV v0.2.0 rejecting unknown --context-ref flag
				// with exit 2 and empty stdout.
				return 2
			}
			if !contracts.ValidPublicContextRef(contextRef) {
				return failure(config, "invalid_arguments", 2)
			}
		}
		cursor := flag(args, "--cursor")
		var next *string
		switch {
		case cursor != "" && cursor == checkout.Cursor:
			data = checkout.NextPage
		case cursor != "":
			return failure(config, "cursor_invalid", 2)
		case checkout.Cursor != "" && flag(args, "--limit") != "50":
			next = &checkout.Cursor
		}
		if len(data) == 0 {
			data = json.RawMessage(`{"runs":[],"skipped_runs":0}`)
		}
		if contextRef != "" {
			data = filterRunsByContextRef(data, contextRef)
		}
		page := map[string]any{"next_cursor": next}
		reply["page"] = page
		encodedPage, _ := json.Marshal(page)
		reply["source"] = map[string]string{"revision": contracts.RawDigest([]byte(string(data) + "\n" + string(encodedPage)))}
	}
	if len(data) == 0 {
		return 91
	}
	if attempt := flag(args, "--attempt-id"); attempt != "" {
		var observed struct {
			AttemptID string `json:"attempt_id"`
		}
		if json.Unmarshal(data, &observed) != nil {
			return 91
		}
		if attempt != observed.AttemptID {
			return failure(config, "attempt_mismatch", 3)
		}
	}
	if checkout.Revision == "" && command != "runs list" {
		reply["source"] = map[string]string{"revision": contracts.RawDigest(data)}
	}
	reply["data"] = data
	return output(reply, 0)
}

func failure(config checks.Config, code string, status int) int {
	return output(map[string]any{"schema": "gaori.error/v1", "tool_version": config.Handshake.Version,
		"error": map[string]any{"code": code, "retryable": false}}, status)
}

func flag(args []string, name string) string {
	if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func filterRunsByContextRef(raw json.RawMessage, want string) json.RawMessage {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return raw
	}
	runs, ok := doc["runs"].([]any)
	if !ok {
		return raw
	}
	filtered := make([]any, 0, len(runs))
	for _, item := range runs {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		refs, ok := row["context_refs"].([]any)
		if !ok {
			continue
		}
		matched := false
		for _, r := range refs {
			if s, ok := r.(string); ok && s == want {
				matched = true
				break
			}
		}
		if matched {
			filtered = append(filtered, row)
		}
	}
	doc["runs"] = filtered
	out, err := json.Marshal(doc)
	if err != nil {
		return raw
	}
	return out
}

func output(value any, status int) int {
	if err := json.NewEncoder(os.Stdout).Encode(value); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 90
	}
	return status
}
