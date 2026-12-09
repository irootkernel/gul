package api

import (
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
)

const cockpitListWorkspaceRefsPath = "/gul.v2.Cockpit/ListWorkspaceRefs"

// cockpitListWorkspaceRefs serves the caller's own Workspace repository refs
// for Resources and Reviews. The request body is exactly {}.
func (b *BrowserBoundary) cockpitListWorkspaceRefs(c *router.Router) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if err := b.allowProduct(ctx, cockpitListWorkspaceRefsPath); err != nil {
			_ = connect.NewErrorWriter().Write(w, r, err)
			return
		}
		var input struct{}
		if !cockpitEventRequest(w, r, &input) {
			writeCockpitJSON(w, http.StatusBadRequest, contracts.RemoteError{Code: "invalid_request", Class: contracts.ActionFixRequest})
			return
		}
		state, _ := ctx.Value(authRequestKey{}).(*authRequest)
		if state == nil || state.owner != b || state.origin == "" {
			writeCockpitJSON(w, http.StatusForbidden, contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied})
			return
		}
		refs, failure := c.ListWorkspaceRefs(ctx, b.cockpitAccess(state))
		if failure != nil {
			writeCockpitJSON(w, failure.Status, failure.Error)
			return
		}
		writeCockpitJSON(w, http.StatusOK, struct {
			router.WorkspaceRefs
			ObservedAt time.Time `json:"observed_at"`
		}{refs, b.now().UTC()})
	}
}
