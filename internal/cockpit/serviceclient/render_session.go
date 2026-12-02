package serviceclient

import (
	"net/http"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
)

const RenderOpenPath = "/api/v1/versions/{id}/render-sessions"
const RenderRenewPath = RenderOpenPath + "/{session_id}/renew"
const RenderClosePath = RenderOpenPath + "/{session_id}/close"

func RenderHandle(version, session string) string { return version + "/" + session }

func renderCleanupParams(op contracts.Operation, handleParam, handle string) (map[string]string, bool) {
	if op.Method != http.MethodPost || op.Path != RenderClosePath || handleParam != "session_id" {
		return nil, false
	}
	version, session, ok := strings.Cut(handle, "/")
	if !ok || !contracts.LibraryID(version) || !contracts.LibraryID(session) {
		return nil, false
	}
	return map[string]string{"id": version, "session_id": session}, true
}
