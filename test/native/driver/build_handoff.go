package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// runBuildHandoffMain selects the existing cross-build Case 4 without starting
// Gul, the history campaign or the pool campaign.
func runBuildHandoffMain(body []byte, approval string) {
	requireNativeDriverBuild()
	var input m2Request
	must(json.Unmarshal(body, &input))
	for _, name := range []string{"h3", "secondary_h3", "codex", "companion", "driver"} {
		if digestFile(input.Images[name].Path) != input.Images[name].SHA256 {
			panic("build-handoff image changed: " + name)
		}
	}
	evidence, err := os.OpenFile(filepath.Join(input.Home, "build-handoff-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	defer evidence.Close()
	r := &runner{input: input.request, evidence: evidence, lastTurn: map[string]string{}}
	m := &m2Runner{runner: r, m2Input: input, approval: approval}
	defer func() {
		failure := recover()
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"schema": "gul.native-build-handoff-result/v1", "selected_cases": []int{4},
			"functional_complete": failure == nil && len(m.evidenceNeeded) == 0,
			"evidence_needed":     m.evidenceNeeded, "failure": fmt.Sprint(failure),
			"approval_sha256": approval, "full_m2_pass": false,
			"original_native07_settled": false,
		})
		if failure != nil || len(m.evidenceNeeded) != 0 {
			os.Exit(1)
		}
	}()
	m.runSecondaryBuildHandoffCase()
}
