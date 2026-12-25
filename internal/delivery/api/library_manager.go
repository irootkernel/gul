package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
)

const LibraryManagerPrefix = "/gul.v2.LibraryManager/"

type libraryManagerRoute struct {
	fields string
	read   bool
}

var libraryManagerRoutes = map[string]libraryManagerRoute{
	"GetProviders":        {"workspace", true},
	"GetPersonas":         {"workspace", true},
	"ListRuns":            {"workspace cursor limit", true},
	"GetAttemptAudit":     {"workspace attempt_id", true},
	"ListProposals":       {"workspace project_id kind status attempt_id cursor limit", true},
	"GetProposal":         {"workspace proposal_id", true},
	"ListNotes":           {"workspace scope_kind project_id topic include_expired cursor limit", true},
	"GetNote":             {"workspace note_id", true},
	"AdmitRun":            {"workspace project_ids include_library persona_id web_search key confirmed", false},
	"ApproveProposal":     {"workspace proposal_id if_match expected_revision impact_digest key confirmed", false},
	"DeleteNote":          {"workspace note_id confirmed", false},
	"GetOperationOutcome": {"workspace operation_id", true},
}

func (b *BrowserBoundary) libraryManager(method string, route libraryManagerRoute, routes *router.Router) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		state, ok := ctx.Value(authRequestKey{}).(*authRequest)
		if !ok || state.owner != b {
			writePanelFailure(w, r, consoleFailure(401, "UNAUTHENTICATED", contracts.ActionDenied))
			return
		}
		// All 20 Haeryong EPIC-012 operations are remote: false (Mac-local only).
		// Fail closed with HTTP 403 on remote ingress with zero upstream UDS calls.
		if routes == nil || (state.ingress != localIngress && state.ingress != desktopIngress) {
			writePanelFailure(w, r, consoleFailure(403, "DENIED", contracts.ActionDenied))
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != LibraryManagerPrefix+method || r.URL.RawPath != "" ||
			r.URL.RawQuery != "" || r.URL.ForceQuery || r.TLS == nil || len(r.Header.Values("Content-Encoding")) != 0 {
			writePanelFailure(w, r, consoleFailure(400, "INVALID_REQUEST", contracts.ActionFixRequest))
			return
		}
		var input router.LibraryManagerRequest
		if !boundedCockpitJSON(w, r, &input, 16384, strings.Fields(route.fields)...) ||
			(input.Workspace != "" && !contracts.LibraryID(input.Workspace)) {
			writePanelFailure(w, r, consoleFailure(400, "INVALID_REQUEST", contracts.ActionFixRequest))
			return
		}
		if err := b.chargeProduct(ctx, route.read); err != nil {
			observeConnectError(ctx, b, err)
			denyPanelAuth(w, err)
			return
		}
		access := b.cockpitAccess(state)
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		result, failure := routes.LibraryManager(callCtx, access, method, input)
		if failure != nil {
			writePanelFailure(w, r, failure)
			return
		}
		for _, value := range result.Header.Values("ETag") {
			w.Header().Set("ETag", value)
		}
		writeCockpitJSON(w, result.Status, result.Data)
	})
}
