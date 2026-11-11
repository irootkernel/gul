package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	v1 "github.com/rootkernel/gul/api/generated/go/gul/v1"
	"github.com/rootkernel/gul/api/generated/go/gul/v1/gulv1connect"
)

// validateM2IndependentRequest permits a fresh Gul database and rebuilt Gul
// and driver images with a recycled, already-settled secondary HOME.
// Borrowed provider images, workspaces and workload remain the parent ones.
func validateM2IndependentRequest(body, parentBody []byte) (m2Request, error) {
	var input m2Request
	var current, parent map[string]json.RawMessage
	if err := json.Unmarshal(body, &input); err != nil {
		return input, err
	}
	if err := json.Unmarshal(body, &current); err != nil {
		return input, err
	}
	if err := json.Unmarshal(parentBody, &parent); err != nil {
		return input, err
	}
	if len(current) != len(parent) {
		return input, errors.New("independent request changed the parent field set")
	}
	derived := map[string]bool{"data": true, "images": true, "home": true, "tmpdir": true, "codex_home": true, "observer_codex_home": true, "operator_file": true, "provisioning_file": true, "qualified_profile_server_key": true, "isolated_profile_server_keys": true, "browser_runtime": true}
	for key, original := range parent {
		value, exists := current[key]
		if !exists {
			return input, fmt.Errorf("independent request omitted %s", key)
		}
		if derived[key] {
			continue
		}
		var a, b any
		if json.Unmarshal(original, &a) != nil || json.Unmarshal(value, &b) != nil {
			return input, fmt.Errorf("invalid parent field %s", key)
		}
		aa, _ := json.Marshal(a)
		bb, _ := json.Marshal(b)
		if !bytes.Equal(aa, bb) {
			return input, fmt.Errorf("independent request changed parent field %s", key)
		}
	}
	var originalData, root string
	var secondary m2SecondaryHandoff
	if json.Unmarshal(parent["secondary_handoff"], &secondary) != nil || input.Home != secondary.Home || len(input.PoolWorkspaces) != 10 {
		return input, errors.New("independent campaign must reuse the approved secondary HOME and ten pool roots")
	}
	for key, want := range map[string]string{
		"tmpdir": filepath.Join(input.Home, "tmp"), "codex_home": filepath.Join(input.Home, "codex"),
		"observer_codex_home": filepath.Join(input.Home, "observer-codex"), "operator_file": filepath.Join(input.Home, "operator"),
	} {
		var actual string
		if json.Unmarshal(current[key], &actual) != nil || actual != want {
			return input, fmt.Errorf("independent request changed derived field %s", key)
		}
	}
	if json.Unmarshal(parent["data"], &originalData) != nil || json.Unmarshal(parent["run_root"], &root) != nil ||
		input.Data == originalData || filepath.Dir(input.Data) != root ||
		!strings.HasPrefix(filepath.Base(input.Data), "data-independent-") {
		return input, errors.New("independent request requires a new data-independent-* sibling")
	}
	var images, originalImages map[string]image
	if json.Unmarshal(current["images"], &images) != nil || json.Unmarshal(parent["images"], &originalImages) != nil ||
		len(images) != len(originalImages) {
		return input, errors.New("independent request changed the image set")
	}
	for name, original := range originalImages {
		actual, exists := images[name]
		if !exists {
			return input, fmt.Errorf("independent request omitted image %s", name)
		}
		if name == "gul" && actual != original {
			imageDir := filepath.Dir(actual.Path)
			if filepath.Dir(imageDir) != root || !strings.HasPrefix(filepath.Base(imageDir), "images-") ||
				filepath.Base(actual.Path) != "gul" || len(actual.SHA256) != 64 {
				return input, errors.New("corrected Gul image must be bound under the approved run root")
			}
		} else if name != "driver" && actual != original {
			return input, fmt.Errorf("independent request changed provider image %s", name)
		}
	}
	var originalRuntime m2BrowserRuntime
	if json.Unmarshal(parent["browser_runtime"], &originalRuntime) != nil ||
		input.BrowserRuntime.Python != originalRuntime.Python || input.BrowserRuntime.Node != originalRuntime.Node ||
		input.BrowserRuntime.PlaywrightCLI != originalRuntime.PlaywrightCLI || input.BrowserRuntime.Chrome.Path != originalRuntime.Chrome.Path ||
		len(input.BrowserRuntime.Chrome.SHA256) != 64 || input.BrowserRuntime.Chrome.Version == "" {
		return input, errors.New("independent browser refresh may only rebind the existing Chrome executable")
	}
	return input, nil
}

func runM2IndependentMain(body []byte, approval, mode string) {
	selected := []int{6, 7}
	switch mode {
	case "":
	case "-history", "-history-fault":
		selected = []int{6}
	case "-pool":
		selected = []int{7}
	default:
		panic("unknown independent campaign mode")
	}
	parentBody, err := os.ReadFile(os.Getenv("GUL_M2_PARENT_REQUEST"))
	must(err)
	must(verifyApprovedRequest(parentBody, os.Getenv("GUL_M2_PARENT_REQUEST_SHA256")))
	input, err := validateM2IndependentRequest(body, parentBody)
	must(err)
	info, err := os.Lstat(input.Data)
	must(err)
	resolved, err := filepath.EvalSymlinks(input.Data)
	must(err)
	if !info.IsDir() || info.Mode().Perm() != 0o700 || resolved != input.Data {
		panic("independent data directory must be physical and private")
	}
	entries, err := os.ReadDir(input.Data)
	must(err)
	if len(entries) != 0 {
		panic("independent data directory must be empty")
	}
	for name, image := range input.Images {
		if digestFile(image.Path) != image.SHA256 {
			panic("independent image changed: " + name)
		}
	}
	for _, pattern := range []string{"m2-timeline-*", "m2-d4-*", "m2-actor-read-*", "m2-closed-seed-*", "m2-warm-profile-*"} {
		matches, err := filepath.Glob(filepath.Join(input.Home, pattern))
		must(err)
		if len(matches) != 0 {
			panic("independent campaign would replace retained evidence: " + pattern)
		}
	}
	evidence, err := os.OpenFile(filepath.Join(input.Data, "m2-independent-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	must(err)
	defer evidence.Close()
	r := &runner{input: input.request, evidence: evidence, lastTurn: map[string]string{},
		preexistingNative: nativeCandidates(string(nativeProcessTable()), input.Images["codex"].Path, os.Getuid(), nil)}
	m := &m2Runner{runner: r, m2Input: input, approval: approval}
	defer func() {
		failure := recover()
		logical := true
		if r.http != nil {
			for _, id := range r.sessions {
				if err := r.close(id, "m2-independent-cleanup-"+id); err != nil {
					logical = false
					_ = json.NewEncoder(evidence).Encode(map[string]any{"kind": "m2-independent-close-failure", "session_id": id, "error": err.Error()})
				}
			}
		}
		if err := r.stop(); err != nil {
			logical = false
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"schema": "gul.native-m2-independent-result/v1", "selected_cases": selected,
			"functional_complete": failure == nil && len(m.evidenceNeeded) == 0,
			"evidence_needed":     m.evidenceNeeded, "failure": fmt.Sprint(failure),
			"logical_cleanup": logical, "full_m2_pass": false,
			"original_native07_settled": false, "approval_sha256": approval,
		})
		if failure != nil || len(m.evidenceNeeded) != 0 || !logical {
			os.Exit(1)
		}
	}()

	provisioning, err := os.ReadFile(input.ProvisioningFile)
	must(err)
	must(os.WriteFile(filepath.Join(input.Data, "provisioning-input.json"), provisioning, 0o600))
	must(r.start())
	client := gulv1connect.NewWorkspacePresentationServiceClient(r.http, r.origin)
	deadline := time.Now().Add(120 * time.Second)
	var workspaceID string
	for workspaceID == "" {
		response, err := client.RegisterFromAllowlistPath(context.Background(), auth(r, &v1.RegisterFromAllowlistPathRequest{RootId: "root-2", RelativePath: "."}, true))
		if err == nil && response.Msg.GetWorkspace() != nil {
			workspaceID = response.Msg.GetWorkspace().GetWorkspaceId()
		}
		if time.Now().After(deadline) {
			panic("independent pool workspace readiness exceeded 120s")
		}
		if workspaceID == "" {
			time.Sleep(200 * time.Millisecond)
		}
	}
	if mode == "-history-fault" {
		m.runCase6PartialHistoryFaultOnly(workspaceID, input.PoolWorkspaces[0])
	} else if mode != "-pool" {
		m.runCase6LargeTimelineAndPartialHistoryFault(workspaceID, input.PoolWorkspaces[0])
	}
	if mode != "-history" && mode != "-history-fault" {
		m.runCase7SaturatedPoolAndActorReads()
	}
}
