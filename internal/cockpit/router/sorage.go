package router

import (
	"slices"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

// SorageReadInvoke reports whether an Invoke targets one of the fourteen admitted
// read-only Sorage /api/v1 operations eligible for the browser read budget.
// read_with_effect (handoff.content) and all mutations are excluded.
func SorageReadInvoke(input Input) bool {
	return input.Tool == domain.ToolSorage &&
		slices.Contains(contracts.SorageReadIDs, input.Operation) &&
		input.Stream == nil && input.Workspace == "" && input.WorktreeRef == "" && input.CLI == nil &&
		input.Plan == nil && !input.Confirmed && input.Confirmation == "" && !input.Recover && input.Key == "" &&
		len(input.Arguments.Body) == 0 && len(input.Arguments.Headers) == 0
}

var sorageAdmittedPolicies = SoragePolicies()

func sorageAdmittedOperation(id string) bool {
	if !contracts.SorageAdmittedOperation(id) {
		return false
	}
	_, bound := sorageAdmittedPolicies[id]
	return bound
}

// SoragePolicies returns the reviewed Gul-side router policies for Sorage
// Gate K6 /api/v1. Handoff routes inject asUser=true; Memo routes keep strictly
// closed query/body schemas without asUser and support key-replay-only
// recovery; Channel reads (channel.list, channel.get, channel.messages) are
// strictly read-only, gated on the channels.read capability, and forbid wait/
// timeout/interval and all Channel writes; local_only routes and unbound
// operations (including handoff.revise.*) remain unbound.
func SoragePolicies() map[string]Policy {
	schemas := []string{string(contracts.ProfileSorage)}
	memoReplay := func(_ string, args Arguments) (Arguments, error) { return args, nil }
	return map[string]Policy{
		// Admitted reads (remote: true)
		"runtime.identity": {
			RemoteClass:     "read",
			ResponseSchemas: schemas,
		},
		"runtime.changes": {
			RemoteClass:     "read",
			ResponseSchemas: schemas,
		},
		"project.list": {
			RemoteClass:     "read",
			ResponseSchemas: schemas,
		},
		"project.get": {
			RemoteClass:     "read",
			ResponseSchemas: schemas,
		},
		"handoff.list": {
			RemoteClass:     "read",
			QueryFields:     []string{"asUser", "box", "state", "sender", "recipient", "updatedSince", "updatedUntil", "includeArchived", "includeDeleted", "limit", "cursor"},
			ResponseSchemas: schemas,
		},
		"handoff.get": {
			RemoteClass:     "read",
			QueryFields:     []string{"asUser"},
			ResponseSchemas: schemas,
		},
		"handoff.artifact": {
			RemoteClass:     "read",
			QueryFields:     []string{"asUser"},
			ResponseSchemas: schemas,
		},
		"handoff.review_note.get": {
			RemoteClass:     "read",
			QueryFields:     []string{"asUser"},
			ResponseSchemas: schemas,
		},
		"handoff.events": {
			RemoteClass:     "read",
			QueryFields:     []string{"asUser"},
			ResponseSchemas: schemas,
		},
		"memo.list": {
			RemoteClass:     "read",
			QueryFields:     []string{"projectId", "allProjects", "state", "query", "limit", "cursor"},
			ResponseSchemas: schemas,
		},
		"memo.get": {
			RemoteClass:     "read",
			QueryFields:     []string{"projectId"},
			ResponseSchemas: schemas,
		},
		"channel.list": {
			RemoteClass:     "read",
			Requires:        "channels.read",
			QueryFields:     []string{"state", "limit", "cursor"},
			ResponseSchemas: schemas,
		},
		"channel.get": {
			RemoteClass:     "read",
			Requires:        "channels.read",
			ResponseSchemas: schemas,
		},
		"channel.messages": {
			RemoteClass:     "read",
			Requires:        "channels.read",
			QueryFields:     []string{"all", "after", "from", "kind", "limit"},
			ResponseSchemas: schemas,
		},

		// read_with_effect (Cockpit/Download only)
		"handoff.content": {
			RemoteClass:  "read_with_effect",
			QueryFields:  []string{"asUser", "disposition"},
			DownloadName: "artifact",
		},

		// Handoff actions (remote: true, asUser: true injected)
		"handoff.accept": {
			RemoteClass:     "action",
			BodyFields:      []string{"asUser", "expectedRevision", "expectedRowVersion"},
			ResponseSchemas: schemas,
		},
		"handoff.decline": {
			RemoteClass:     "action",
			BodyFields:      []string{"asUser", "reason", "expectedRowVersion"},
			ResponseSchemas: schemas,
		},
		"handoff.pin": {
			RemoteClass:     "action",
			BodyFields:      []string{"asUser", "expectedRowVersion"},
			ResponseSchemas: schemas,
		},
		"handoff.unpin": {
			RemoteClass:     "action",
			BodyFields:      []string{"asUser", "expectedRowVersion"},
			ResponseSchemas: schemas,
		},
		"handoff.archive": {
			RemoteClass:     "action",
			BodyFields:      []string{"asUser", "expectedRowVersion"},
			ResponseSchemas: schemas,
		},
		"handoff.unarchive": {
			RemoteClass:     "action",
			BodyFields:      []string{"asUser", "expectedRowVersion"},
			ResponseSchemas: schemas,
		},
		"handoff.deletion_request": {
			RemoteClass:     "action",
			BodyFields:      []string{"asUser", "expectedRowVersion", "reason"},
			ResponseSchemas: schemas,
		},

		// Memo actions (remote: true, key-replay-only, strictly closed — NO asUser!)
		"memo.add": {
			RemoteClass:     "action",
			BodyFields:      []string{"projectId", "title", "body"},
			ResponseSchemas: schemas,
			Replay:          memoReplay,
		},
		"memo.update": {
			RemoteClass:     "action",
			BodyFields:      []string{"expectedRowVersion", "projectId", "title", "body"},
			ResponseSchemas: schemas,
			Replay:          memoReplay,
		},
		"memo.done": {
			RemoteClass:     "action",
			BodyFields:      []string{"expectedRowVersion", "projectId"},
			ResponseSchemas: schemas,
			Replay:          memoReplay,
		},
		"memo.dismiss": {
			RemoteClass:     "action",
			BodyFields:      []string{"expectedRowVersion", "projectId"},
			ResponseSchemas: schemas,
			Replay:          memoReplay,
		},
		"memo.reopen": {
			RemoteClass:     "action",
			BodyFields:      []string{"expectedRowVersion", "projectId"},
			ResponseSchemas: schemas,
			Replay:          memoReplay,
		},

		// Destructive Handoff mutations (remote: true, step-up + confirmation, asUser: true)
		"handoff.deletion_approve": {
			RemoteClass:     "destructive",
			BodyFields:      []string{"asUser", "expectedRowVersion", "confirm", "confirmPinned"},
			ResponseSchemas: schemas,
		},
		"handoff.deletion_reject": {
			RemoteClass:     "destructive",
			BodyFields:      []string{"asUser", "expectedRowVersion", "reason"},
			ResponseSchemas: schemas,
		},
		"handoff.review_note.remove": {
			RemoteClass:     "destructive",
			BodyFields:      []string{"asUser", "expectedRowVersion", "confirm"},
			ResponseSchemas: schemas,
		},

		// Admin config (remote: false, Mac-local + desktop + step-up + confirmation only)
		"config.update": {
			BodyFields:      []string{"key", "value", "expectedRevision"},
			ResponseSchemas: schemas,
		},
		"runtime.reload": {
			ResponseSchemas: schemas,
		},
		"runtime.restart": {
			ResponseSchemas: schemas,
		},
		"backup.enable": {
			BodyFields:      []string{"asUser", "dailyAt", "timezone"},
			ResponseSchemas: schemas,
		},
		"backup.disable": {
			BodyFields:      []string{"asUser"},
			ResponseSchemas: schemas,
		},
		"backup.enable_push": {
			BodyFields:      []string{"asUser", "remote", "branch"},
			ResponseSchemas: schemas,
		},
		"backup.disable_push": {
			BodyFields:      []string{"asUser"},
			ResponseSchemas: schemas,
		},
	}
}
