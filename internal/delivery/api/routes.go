package api

import (
	"errors"
	"net/http"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/settings"
)

// FeatureHandlers are completed components supplied by the host. Missing
// services remain absent. Construction copies handlers and replaces every
// resolver with the shared boundary; no injected browser identity survives.
type fileHandlers struct {
	*ReadHandler
	*FileHandler
}

var _ gulv2connect.FileServiceHandler = (*fileHandlers)(nil)

type FeatureHandlers struct {
	Workspace           *WorkspaceHandler
	Files               *FileHandler
	Diagnostics         *DiagnosticsHandler
	Reads               *ReadHandler
	Settings            *SettingsHandler
	Push                *PushHandler
	Cockpit             *router.Router
	CockpitEvents       *fanin.Broker
	Correlation         CorrelationResolver
	Library             *router.Router
	LibraryImportPicker LibraryImportPicker
	LibrarySavePicker   LibrarySavePicker
	LibraryPrivatePaths []string
}

func NewAuthenticatedRoutes(boundary *BrowserBoundary, features FeatureHandlers) (http.Handler, error) {
	if boundary == nil || boundary.Accounts == nil || boundary.Sessions == nil {
		return nil, errors.New("authentication boundary unavailable")
	}
	mux := http.NewServeMux()
	observe := connect.WithInterceptors(requestObservationInterceptor{boundary: boundary})
	path, handler := gulv2connect.NewAuthServiceHandler(&AuthHandler{Boundary: boundary}, connect.WithReadMaxBytes(4096), observe)
	mux.Handle(path, handler)
	mux.HandleFunc(libraryGrantPath, func(w http.ResponseWriter, r *http.Request) { boundary.issueScopedLibraryGrant(w, r, features.Cockpit) })
	for _, path := range []string{LibraryConsolePath, LibraryConsoleIdentityPath, LibraryConsoleEventsPath, LibrarySavePositionPath} {
		mux.Handle(path, boundary.LibraryConsole(features.Cockpit, features.CockpitEvents))
	}
	native := newLibraryNative(features.Cockpit, boundary.Sessions, features.LibraryImportPicker, features.LibrarySavePicker, features.LibraryPrivatePaths)
	for method, route := range libraryPanelRoutes {
		mux.Handle(LibraryPanelPrefix+method, boundary.libraryPanel(method, route, features.Cockpit, native))
	}
	for method, route := range libraryManagerRoutes {
		mux.Handle(LibraryManagerPrefix+method, boundary.libraryManager(method, route, features.Cockpit))
	}
	mux.Handle(LibraryPrefix, boundary.LibraryRoutes(features.Library))
	mux.Handle(cockpitInvokePath, boundary.cockpit(features.Cockpit, false))
	mux.Handle(cockpitDownloadPath, boundary.cockpit(features.Cockpit, true))
	mux.HandleFunc(cockpitListWorktreesPath, boundary.cockpitListWorktrees(features.Cockpit))
	mux.HandleFunc(cockpitListWorkspaceRefsPath, boundary.cockpitListWorkspaceRefs(features.Cockpit))
	mux.HandleFunc(cockpitGetCorrelationLinksPath, boundary.cockpitGetCorrelationLinks(features.Correlation))
	mux.HandleFunc(cockpitWatchPath, boundary.cockpitWatch(features.CockpitEvents))
	mux.HandleFunc(cockpitFocusPath, boundary.cockpitFocus(features.CockpitEvents))
	budget := connect.WithInterceptors(requestObservationInterceptor{boundary: boundary}, productBudget{boundary: boundary})
	opts := []connect.HandlerOption{connect.WithReadMaxBytes(256 * 1024), budget}
	if features.Push != nil {
		h := *features.Push
		h.Principal, h.Boundary = boundary.Principal, boundary
		path, handler = gulv2connect.NewPushServiceHandler(&h, connect.WithReadMaxBytes(8192), budget)
		mux.Handle(path, handler)
	}
	if features.Settings != nil {
		h := *features.Settings
		h.Principal, h.Boundary = boundary.Principal, boundary
		if features.Workspace != nil {
			h.Workspaces = features.Workspace.Workspaces
		}
		path, handler = gulv2connect.NewSettingsServiceHandler(&h, opts...)
		mux.Handle(path, handler)
	}
	if features.Reads != nil {
		h := *features.Reads
		h.Principal = boundary.Principal
		h.Boundary = boundary
		if features.Settings != nil {
			h.Settings = features.Settings.Service
		}
		path, handler = gulv2connect.NewSessionServiceHandler(&h, connect.WithReadMaxBytes(6*gulv2.MaximumSubmitTextBytes+4096), budget)
		mux.Handle(path, handler)
		path, handler = gulv2connect.NewOperatorServiceHandler(&h, connect.WithReadMaxBytes(6*65536+4096), budget)
		mux.Handle(path, handler)
		path, handler = gulv2connect.NewConversationServiceHandler(&h, opts...)
		mux.Handle(path, handler)
		path, handler = gulv2connect.NewEventsServiceHandler(&h, opts...)
		mux.Handle(path, handler)
	}
	if features.Workspace != nil {
		h := *features.Workspace
		h.Principal = boundary.Principal
		h.Boundary = boundary
		var setup *settings.Service
		if features.Settings != nil {
			setup = features.Settings.Service
		}
		path, handler = gulv2connect.NewWorkspaceServiceHandler(&WorkspaceV2Handler{Local: &h, Settings: setup}, opts...)
		mux.Handle(path, handler)
	}
	if features.Reads != nil || features.Files != nil {
		reads := &ReadHandler{}
		if features.Reads != nil {
			h := *features.Reads
			h.Principal, h.Boundary = boundary.Principal, boundary
			reads = &h
		}
		local := &FileHandler{}
		if features.Files != nil {
			h := *features.Files
			h.Principal = boundary.Principal
			local = &h
		}
		// One v2 file namespace combines contained reads and bounded attachments.
		path, handler = gulv2connect.NewFileServiceHandler(&fileHandlers{ReadHandler: reads, FileHandler: local}, connect.WithConditionalHandlerOptions(func(spec connect.Spec) []connect.HandlerOption {
			limit := 256 * 1024
			if spec.Procedure == gulv2connect.FileServiceStageAttachmentProcedure {
				limit = 6 * 1024 * 1024
			}
			return []connect.HandlerOption{connect.WithReadMaxBytes(limit)}
		}), budget)
		mux.Handle(path, handler)
	}
	if features.Diagnostics != nil {
		h := *features.Diagnostics
		h.Principal = boundary.Principal
		path, handler = gulv2connect.NewDiagnosticsServiceHandler(&h, opts...)
		mux.Handle(path, handler)
	}
	return ObserveHTTP(nil, boundary.Protect(mux)), nil
}
