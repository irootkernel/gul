package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// runLegacyMixedMain selects existing Case 5 and the real Gul path in fresh
// roots. Legacy records come from the pinned published v0.1.3 seed.
func runLegacyMixedMain(body []byte, approval string) {
	requireNativeDriverBuild()
	var input m2Request
	must(json.Unmarshal(body, &input))
	for _, name := range []string{"gul", "h3", "legacy_v013", "codex", "companion", "driver"} {
		if digestFile(input.Images[name].Path) != input.Images[name].SHA256 {
			panic("legacy-mixed image changed: " + name)
		}
	}
	evidence, err := os.OpenFile(filepath.Join(input.Home, "legacy-mixed-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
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
				if err := r.close(id, "legacy-mixed-cleanup-"+id); err != nil {
					logical = false
					_ = json.NewEncoder(evidence).Encode(map[string]any{"kind": "legacy-mixed-close-failure", "session_id": id, "error": err.Error()})
				}
			}
		}
		if err := r.stop(); err != nil {
			logical = false
			_ = json.NewEncoder(evidence).Encode(map[string]any{"kind": "legacy-mixed-stop-failure", "error": err.Error()})
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"schema": "gul.native-legacy-mixed-result/v1", "selected_cases": []int{5},
			"functional_complete": failure == nil && len(m.evidenceNeeded) == 0,
			"logical_cleanup":     logical, "evidence_needed": m.evidenceNeeded,
			"failure": fmt.Sprint(failure), "approval_sha256": approval,
			"full_m2_pass": false, "original_native07_settled": false,
		})
		if failure != nil || len(m.evidenceNeeded) != 0 || !logical {
			os.Exit(1)
		}
	}()
	provisioning, err := os.ReadFile(input.ProvisioningFile)
	must(err)
	target, err := os.OpenFile(filepath.Join(input.Data, "provisioning-input.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	_, err = target.Write(provisioning)
	must(err)
	must(target.Close())
	must(r.start())
	workspaceID := r.readyWorkspace()
	m.runCase5LegacyV013MixedWorkspace(workspaceID)
}
