package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
)

// runWorkerRecoveryMain reuses the approved native fixture and Case 3 only.
// It never starts the full M2 history or performance campaigns.
func requireNativeDriverBuild() {
	build, ok := debug.ReadBuildInfo()
	nativeBuild := false
	if ok {
		for _, setting := range build.Settings {
			if setting.Key == "-tags" {
				for _, tag := range strings.Split(setting.Value, ",") {
					nativeBuild = nativeBuild || tag == "native_gate_b"
				}
			}
		}
	}
	if !nativeBuild {
		panic("focused native checks require a native_gate_b driver build before any runtime effect")
	}
}

func runWorkerRecoveryMain(body []byte, approval string) {
	requireNativeDriverBuild()
	var input request
	must(json.Unmarshal(body, &input))
	for _, name := range []string{"gul", "h3", "codex", "companion", "driver"} {
		if digestFile(input.Images[name].Path) != input.Images[name].SHA256 {
			panic("worker-recovery image changed: " + name)
		}
	}
	evidence, err := os.OpenFile(filepath.Join(input.Home, "worker-recovery-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	defer evidence.Close()
	r := &runner{input: input, evidence: evidence, lastTurn: map[string]string{},
		preexistingNative: nativeCandidates(string(nativeProcessTable()), input.Images["codex"].Path, os.Getuid(), nil)}
	m := &m2Runner{runner: r, approval: approval}
	defer func() {
		failure := recover()
		logical := true
		if r.http != nil {
			for _, id := range r.sessions {
				if err := r.close(id, "worker-recovery-cleanup-"+id); err != nil {
					logical = false
					_ = json.NewEncoder(evidence).Encode(map[string]any{"kind": "worker-recovery-close-failure", "session_id": id, "error": err.Error()})
				}
			}
		}
		if err := r.stop(); err != nil {
			logical = false
			_ = json.NewEncoder(evidence).Encode(map[string]any{"kind": "worker-recovery-stop-failure", "error": err.Error()})
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"schema": "gul.native-worker-recovery-result/v1", "selected_cases": []int{3},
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
	m.runCase3WorkerLossOrphanedAdmission(workspaceID)
}
