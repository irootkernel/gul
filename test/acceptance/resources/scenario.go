package resources

import (
	"cmp"
	"slices"
	"strconv"
)

// Seeded repository refs in testdata/state.json that ScenarioState replaces.
const (
	SeededRefA = "aq:git:repo:0e3ffbf31db2e5b45f9fe42abf9ae60d024e48dc0dc1f0ab6b366739b961bf89"
	SeededRefB = "aq:git:repo:b35b011f64300b607d14660a473628144341289a4ebf13279f162cc9ccd6ac21"
)

// ScenarioRefs are the aq:git:repo refs of the three Resources campaign
// projects. A and B are attached Workspaces; C is not.
type ScenarioRefs struct{ A, B, C string }

// ScenarioState is the E26-T3 Resources state (PLAN §3.4.1), shared by the
// isolated campaign host and the host ref-equality test. It returns a copy of
// base with the seeded refs replaced by A and B everywhere, job-manual
// attributed to A and the unattached C, job-queued to B, and lock e26-lock
// carrying five requests. waiting is the holder of request 4, the Scenario 6
// row that joins a Mulgae run.
func ScenarioState(base State, refs ScenarioRefs, waiting string) State {
	state := cloneState(base)
	replace := map[string]string{SeededRefA: refs.A, SeededRefB: refs.B}
	for i := range state.Resources {
		state.Resources[i] = replaceRefs(state.Resources[i], replace).(map[string]any)
	}
	for i := range state.Jobs {
		state.Jobs[i] = replaceRefs(state.Jobs[i], replace).(map[string]any)
		receipt, _ := state.Jobs[i]["receipt"].(map[string]any)
		switch receipt["job_id"] {
		case "job-manual":
			setJobRefs(state.Jobs[i], refs.A, refs.C)
		case "job-queued":
			setJobRefs(state.Jobs[i], refs.B)
		}
	}
	var template map[string]any
	for i := range state.Locks {
		state.Locks[i] = replaceRefs(state.Locks[i], replace).(map[string]any)
		switch number(state.Locks[i]["sequence"]) {
		case 1:
			state.Locks[i]["context_refs"] = []any{refs.A}
		case 2:
			state.Locks[i]["context_refs"] = []any{refs.A, refs.B}
		case 3:
			template = state.Locks[i]
		}
	}
	// Request 5's holder is grammar-invalid, so it stays unattributed.
	for i, holder := range []string{waiting, "mulgae:s_bad:r_bad"} {
		sequence := strconv.Itoa(4 + i)
		row := deepCopy(template).(map[string]any)
		row["sequence"] = float64(4 + i)
		row["holder"] = holder
		row["request_id"] = "canary-request-id-" + sequence
		row["request_key"] = "canary-request-key-" + sequence
		delete(row, "context_refs")
		state.Locks = append(state.Locks, row)
	}
	slices.SortFunc(state.Locks, func(a, b map[string]any) int { return cmp.Compare(number(a["sequence"]), number(b["sequence"])) })
	return state
}

// setJobRefs replaces a job's refs where the row carries them: in the
// receipt for the receipt-placement row, otherwise at the top level.
func setJobRefs(job map[string]any, refs ...string) {
	list := make([]any, len(refs))
	for i, ref := range refs {
		list[i] = ref
	}
	if receipt, _ := job["receipt"].(map[string]any); receipt["context_refs"] != nil {
		receipt["context_refs"] = list
		return
	}
	job["context_refs"] = list
}

// Handover is Scenario 3 on a ScenarioState: request 1 ends and leaves the
// list, request 3 is granted, job-manual finishes and job-queued starts.
func Handover(state *State) {
	var grant map[string]any
	state.Locks = slices.DeleteFunc(state.Locks, func(row map[string]any) bool {
		if number(row["sequence"]) == 1 {
			grant = row
			return true
		}
		return false
	})
	for _, row := range state.Locks {
		if number(row["sequence"]) == 3 && grant != nil {
			for _, field := range []string{"grant_id", "generation", "granted_at", "liveness_deadline", "max_hold_deadline"} {
				row[field] = deepCopy(grant[field])
			}
			row["state"] = "granted"
			delete(row, "queue_deadline")
		}
	}
	for _, job := range state.Jobs {
		receipt, _ := job["receipt"].(map[string]any)
		switch receipt["job_id"] {
		case "job-manual":
			receipt["job_state"], receipt["verdict"] = "finished", "passed"
			receipt["job_revision"] = float64(number(receipt["job_revision"]) + 1)
			state.Events["job-manual"] = append(state.Events["job-manual"], map[string]any{"cursor": float64(8), "job_id": "job-manual",
				"kind": "finished", "payload": map[string]any{"verdict": "passed", "cleanup_outcome": "clean", "reason": "done"}})
		case "job-queued":
			receipt["job_state"] = "running"
			receipt["job_revision"] = float64(number(receipt["job_revision"]) + 1)
			delete(job, "queue_position")
			state.Events["job-queued"] = append(state.Events["job-queued"], map[string]any{"cursor": float64(9), "job_id": "job-queued",
				"kind": "started", "payload": map[string]any{"grant_id": "canary-grant-id"}})
		}
	}
}

func replaceRefs(value any, replace map[string]string) any {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			v[key] = replaceRefs(child, replace)
		}
		return v
	case []any:
		for i, child := range v {
			v[i] = replaceRefs(child, replace)
		}
		return v
	case string:
		if to, ok := replace[v]; ok {
			return to
		}
	}
	return value
}
