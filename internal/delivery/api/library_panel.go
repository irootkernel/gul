package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
)

const LibraryPanelPrefix = "/gul.v2.LibraryPanel/"

type libraryPanelRoute struct {
	fields  string
	read    bool
	desktop bool
	stream  bool
}

var libraryPanelRoutes = map[string]libraryPanelRoute{
	"GetBootstrap":            {"workspace", true, false, false},
	"GetTrash":                {"workspace cursor", true, false, false},
	"LifecyclePlan":           {"workspace document_id operation", false, false, false},
	"GetLifecycleImpactPage":  {"workspace reference cursor", true, false, false},
	"LifecycleCommit":         {"workspace reference confirmed", false, false, false},
	"NoteDeletePreview":       {"workspace annotation_id", false, false, false},
	"DeleteNote":              {"workspace reference confirmed", false, false, false},
	"GetMutationOutcome":      {"workspace reference", true, false, false},
	"GetConfiguration":        {"workspace", true, true, false},
	"ConfigurationPlan":       {"workspace config_revision retention confirmed", false, true, false},
	"ConfigurationCommit":     {"workspace reference confirmed", false, true, false},
	"GetConfigurationOutcome": {"workspace reference", true, true, false},
	"NativeImport":            {"workspace project_id title", false, true, true},
	"NativeReplaceDraft":      {"workspace project_id draft_id if_match title default_page", false, true, true},
	"NativeSave":              {"workspace document_id version_id path", true, true, true},
	"CancelNativeTransfer":    {"workspace reference", false, true, false},
}

func panelStream(path string) bool {
	route, ok := libraryPanelRoutes[strings.TrimPrefix(path, LibraryPanelPrefix)]
	return ok && strings.HasPrefix(path, LibraryPanelPrefix) && route.stream
}

func writePanelFailure(w http.ResponseWriter, r *http.Request, failure *router.Failure) {
	ObserveRejection(r.Context(), failure.Error.Code, safeCockpitReason(failure.Error), "")
	writeCockpitJSON(w, failure.Status, failure.Error)
}

func denyPanelAuth(w http.ResponseWriter, err error) {
	switch connect.CodeOf(err) {
	case connect.CodeUnauthenticated:
		writeCockpitJSON(w, 401, consoleFailure(401, "UNAUTHENTICATED", contracts.ActionDenied).Error)
	case connect.CodeResourceExhausted:
		failure := consoleFailure(429, "BUSY", contracts.ActionRetry)
		failure.Error.Retryable = true
		writeCockpitJSON(w, 429, failure.Error)
	case connect.CodeUnavailable:
		failure := consoleFailure(503, "UNAVAILABLE", contracts.ActionRetry)
		failure.Error.Retryable = true
		writeCockpitJSON(w, 503, failure.Error)
	default:
		writeCockpitJSON(w, 403, consoleFailure(403, "DENIED", contracts.ActionDenied).Error)
	}
}

func (b *BrowserBoundary) libraryPanel(method string, route libraryPanelRoute, routes *router.Router, native *libraryNative) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		state, ok := ctx.Value(authRequestKey{}).(*authRequest)
		if !ok || state.owner != b {
			writePanelFailure(w, r, consoleFailure(401, "UNAUTHENTICATED", contracts.ActionDenied))
			return
		}
		if routes == nil || state.ingress != desktopIngress && state.ingress != remoteIngress || route.desktop && !b.DesktopAllowed(ctx) {
			writePanelFailure(w, r, consoleFailure(403, "DENIED", contracts.ActionDenied))
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != LibraryPanelPrefix+method || r.URL.RawPath != "" ||
			r.URL.RawQuery != "" || r.URL.ForceQuery || r.TLS == nil || len(r.Header.Values("Content-Encoding")) != 0 {
			writePanelFailure(w, r, consoleFailure(400, "INVALID_REQUEST", contracts.ActionFixRequest))
			return
		}
		access := b.cockpitAccess(state)
		fields := strings.Fields(route.fields)
		if route.stream || method == "CancelNativeTransfer" {
			var input libraryNativeRequest
			if !boundedCockpitJSON(w, r, &input, 8192, fields...) || !input.valid(method) {
				writePanelFailure(w, r, consoleFailure(400, "INVALID_REQUEST", contracts.ActionFixRequest))
				return
			}
			if err := b.chargeProduct(ctx, route.read); err != nil {
				observeConnectError(ctx, b, err)
				denyPanelAuth(w, err)
				return
			}
			if route.stream {
				release, err := b.reserveStream(ctx)
				if err != nil {
					observeConnectError(ctx, b, err)
					denyPanelAuth(w, err)
					return
				}
				defer release()
				native.serve(w, r, access, method, input)
			} else {
				native.cancel(w, r, access, input)
			}
			return
		}
		var input router.LibraryPanelRequest
		if !boundedCockpitJSON(w, r, &input, 8192, fields...) || input.Workspace != "" && !contracts.ConsoleUUID(input.Workspace) {
			writePanelFailure(w, r, consoleFailure(400, "INVALID_REQUEST", contracts.ActionFixRequest))
			return
		}
		if err := b.chargeProduct(ctx, route.read); err != nil {
			observeConnectError(ctx, b, err)
			denyPanelAuth(w, err)
			return
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		result, failure := routes.LibraryPanel(ctx, access, method, input, native.importPicker != nil, native.savePicker != nil)
		if failure != nil {
			writePanelFailure(w, r, failure)
			return
		}
		writeCockpitJSON(w, result.Status, result.Data)
	})
}
