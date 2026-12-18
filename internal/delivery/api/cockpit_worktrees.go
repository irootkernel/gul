package api

import (
	"net/http"

	"connectrpc.com/connect"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
)

const cockpitListWorktreesPath = "/gul.v2.Cockpit/ListWorktrees"

func (b *BrowserBoundary) cockpitListWorktrees(c *router.Router) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ingressClass := string(b.requestIngress(ctx))
		if err := b.allowProduct(ctx, cockpitListWorktreesPath); err != nil {
			observeConnectError(ctx, b, err)
			_ = connect.NewErrorWriter().Write(w, r, err)
			return
		}
		var input struct {
			Tool      domain.ToolID `json:"tool"`
			Workspace string        `json:"workspace"`
		}
		if !cockpitEventRequest(w, r, &input) || !cockpitSelector(input.Workspace) {
			ObserveRejection(ctx, "invalid_request", "fix_request", ingressClass)
			writeCockpitJSON(w, http.StatusBadRequest, contracts.RemoteError{Code: "invalid_request", Class: contracts.ActionFixRequest})
			return
		}
		state, _ := ctx.Value(authRequestKey{}).(*authRequest)
		if state == nil || state.owner != b || state.origin == "" {
			ObserveRejection(ctx, "denied", "permission_denied", ingressClass)
			writeCockpitJSON(w, http.StatusForbidden, contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied})
			return
		}
		rows, failure := c.ListWorktrees(ctx, b.cockpitAccess(state), input.Tool, input.Workspace)
		if failure != nil {
			ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(state.ingress))
			writeCockpitJSON(w, failure.Status, failure.Error)
			return
		}
		writeCockpitJSON(w, http.StatusOK, struct {
			router.Worktrees
			LocalIngress bool `json:"local_ingress"`
		}{rows, b.localRequest(ctx)})
	}
}
