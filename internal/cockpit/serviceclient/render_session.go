package serviceclient

import (
	"net/http"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
)

const RenderOpenPath = "/api/v1/versions/{id}/render-sessions"
const RenderRenewPath = RenderOpenPath + "/{session_id}/renew"
const RenderClosePath = RenderOpenPath + "/{session_id}/close"

const DraftRenderOpenPath = "/api/v1/drafts/{id}/render-sessions"
const DraftRenderRenewPath = DraftRenderOpenPath + "/{session_id}/renew"
const DraftRenderClosePath = DraftRenderOpenPath + "/{session_id}"

func RenderHandle(version, session string) string    { return version + "/" + session }
func DraftRenderHandle(draft, session string) string { return "draft:" + draft + "/" + session }

func isRenderCloseOp(op contracts.Operation) bool {
	return op.Method == http.MethodPost && op.Path == RenderClosePath ||
		op.Method == http.MethodDelete && op.Path == DraftRenderClosePath
}

func renderCleanupParams(op contracts.Operation, handleParam, handle string) (map[string]string, bool) {
	if handleParam != "session_id" {
		return nil, false
	}
	if op.Method == http.MethodDelete && op.Path == DraftRenderClosePath {
		rest, ok := strings.CutPrefix(handle, "draft:")
		if !ok {
			return nil, false
		}
		draft, session, ok := strings.Cut(rest, "/")
		if !ok || !contracts.LibraryID(draft) || !contracts.LibraryID(session) {
			return nil, false
		}
		return map[string]string{"id": draft, "session_id": session}, true
	}
	if op.Method == http.MethodPost && op.Path == RenderClosePath {
		version, session, ok := strings.Cut(handle, "/")
		if !ok || !contracts.LibraryID(version) || !contracts.LibraryID(session) {
			return nil, false
		}
		return map[string]string{"id": version, "session_id": session}, true
	}
	return nil, false
}
