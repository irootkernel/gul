package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPublicationDriverAcceptsNativeWireReceiptAndRejectsChangedIdentity(t *testing.T) {
	for _, change := range []string{"valid", "task", "approval", "outputs", "hash"} {
		t.Run(change, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("GUL_NATIVE_APPROVED_REQUEST_SHA256", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
			sum := sha256.Sum256([]byte(publicationFinal))
			wire := map[string]any{"schema": "gul.native-publication/v1", "case": publicationCase,
				"approval_sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				"request_sha256":  os.Getenv("GUL_NATIVE_APPROVED_REQUEST_SHA256"), "outcome": "complete",
				"operation_id":  "00000000-0000-7000-8000-000000000001",
				"member_run_id": "00000000-0000-7000-8000-000000000002",
				"task_id":       "00000000-0000-7000-8000-000000000003", "specialist_turns": 1,
				"native_tool_calls": 5, "responses_requests": 7, "final_byte_length": len(publicationFinal),
				"final_sha256": hex.EncodeToString(sum[:]), "full_task_pass": false,
				"original_outputs": []map[string]any{{"operation": "metadata", "result": []string{"dolgorae_orchestration"}}}}
			switch change {
			case "task":
				wire["task_id"] = "not-uuid"
			case "approval":
				wire["approval_sha256"] = "changed"
			case "outputs":
				delete(wire, "original_outputs")
			case "hash":
				wire["final_sha256"] = "changed"
			}
			body, err := json.Marshal(wire)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, "publication-native-receipt.json"), body, 0600); err != nil {
				t.Fatal(err)
			}
			r := &runner{input: request{Home: home}}
			panicked := false
			func() {
				defer func() { panicked = recover() != nil }()
				r.publicationProof("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
			}()
			if panicked != (change != "valid") {
				t.Fatal("native publication wire readiness differs", change, panicked)
			}
		})
	}
}
