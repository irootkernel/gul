package main

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestM2IndependentRequestPreservesProviderInputsAndOriginalState(t *testing.T) {
	root := "/private/tmp/gul-independent-test"
	parent := map[string]any{
		"schema": "gul.native-m2-request/v1", "run_root": root,
		"data": root + "/data", "home": root + "/home", "tmpdir": root + "/tmp",
		"codex_home": root + "/codex", "observer_codex_home": root + "/observer-codex",
		"operator_file": root + "/operator", "provisioning_file": root + "/provisioning.json",
		"qualified_profile_server_key": "old-key", "workspace": root + "/workspace",
		"secondary_handoff": map[string]string{"home": root + "/secondary-home"},
		"browser_runtime":   m2BrowserRuntime{Chrome: m2RuntimeTool{Path: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", Version: "original", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		"workload":          map[string]int{"measured_duration_seconds": 600},
		"images":            map[string]image{"h3": {Path: "fixed-h3", SHA256: "fixed"}, "gul": {Path: root + "/images-c2/gul", SHA256: "original"}, "driver": {Path: "old-driver", SHA256: "old"}},
	}
	pool := make([]string, 10)
	for i := range pool {
		pool[i] = fmt.Sprintf("%s/pool-%d", root, i)
	}
	parent["pool_workspaces"] = pool
	parentBody, err := json.Marshal(parent)
	if err != nil {
		t.Fatal(err)
	}
	valid := func() map[string]any {
		var current map[string]any
		if err := json.Unmarshal(parentBody, &current); err != nil {
			t.Fatal(err)
		}
		current["data"] = root + "/data-independent-01"
		current["home"] = root + "/secondary-home"
		current["tmpdir"] = root + "/secondary-home/tmp"
		current["codex_home"] = root + "/secondary-home/codex"
		current["observer_codex_home"] = root + "/secondary-home/observer-codex"
		current["operator_file"] = root + "/secondary-home/operator"
		current["provisioning_file"] = root + "/independent-01/provisioning.json"
		current["images"].(map[string]any)["driver"] = map[string]any{"Path": "new-driver", "SHA256": "new"}
		return current
	}
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		ok     bool
	}{
		{"approved subset", func(map[string]any) {}, true},
		{"corrected owned Gul", func(r map[string]any) {
			r["images"].(map[string]any)["gul"] = map[string]any{"Path": root + "/images-ready.corrected/gul", "SHA256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
		}, true},
		{"outside Gul image", func(r map[string]any) {
			r["images"].(map[string]any)["gul"] = map[string]any{"Path": "/private/tmp/other/images-ready/gul", "SHA256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
		}, false},
		{"unbound Gul digest", func(r map[string]any) {
			r["images"].(map[string]any)["gul"] = map[string]any{"Path": root + "/images-ready.corrected/gul", "SHA256": "short"}
		}, false},
		{"refreshed existing Chrome", func(r map[string]any) {
			r["browser_runtime"].(map[string]any)["chrome"].(map[string]any)["version"] = "refreshed"
		}, true},
		{"replaced Node", func(r map[string]any) {
			r["browser_runtime"].(map[string]any)["node"].(map[string]any)["path"] = "other-node"
		}, false},
		{"original database", func(r map[string]any) { r["data"] = root + "/data" }, false},
		{"outside data root", func(r map[string]any) { r["data"] = "/private/tmp/data-independent-other" }, false},
		{"new provider home", func(r map[string]any) { r["home"] = root + "/fourth-home" }, false},
		{"provider repin", func(r map[string]any) {
			r["images"].(map[string]any)["h3"] = map[string]any{"Path": "new-h3", "SHA256": "new"}
		}, false},
		{"shortened measurement", func(r map[string]any) { r["workload"] = map[string]int{"measured_duration_seconds": 1} }, false},
		{"replaced pool", func(r map[string]any) { r["pool_workspaces"] = []string{"unapproved"} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := valid()
			tc.change(current)
			body, err := json.Marshal(current)
			if err != nil {
				t.Fatal(err)
			}
			_, err = validateM2IndependentRequest(body, parentBody)
			if (err == nil) != tc.ok {
				t.Fatalf("allowed=%v, error=%v", tc.ok, err)
			}
		})
	}
}
