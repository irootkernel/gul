package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	LibraryConsolePath         = LibraryPrefix + "Console"
	LibraryConsoleIdentityPath = LibraryPrefix + "ConsoleIdentity"
	LibraryConsoleEventsPath   = LibraryPrefix + "ConsoleEvents"
	LibrarySavePositionPath    = LibraryPrefix + "SaveReadingPosition"
)

func IsLibraryConsole(path string) bool {
	switch path {
	case LibraryConsolePath, LibraryConsoleIdentityPath, LibraryConsoleEventsPath, LibrarySavePositionPath:
		return true
	default:
		return false
	}
}

// ValidLibraryViewQuery reports whether query contains only allowed Library
// view parameters with valid identifiers and mutually exclusive draft/version
// selection.
func ValidLibraryViewQuery(query url.Values) bool {
	for name, values := range query {
		if len(values) != 1 || !slices.Contains([]string{"workspace", "document_id", "version_id", "draft_id", "page", "page_query", "page_fragment"}, name) {
			return false
		}
	}
	if len(query) == 0 {
		return true
	}
	common := (query.Get("workspace") == "" || contracts.LibraryID(query.Get("workspace"))) &&
		(!query.Has("page") || contracts.ConsolePage(query.Get("page"))) &&
		contracts.ConsolePageQuery(query.Get("page_query")) && contracts.ConsoleFragment(query.Get("page_fragment"))
	if !common {
		return false
	}
	if query.Has("draft_id") {
		return contracts.ConsoleUUID(query.Get("draft_id")) && !query.Has("document_id") && !query.Has("version_id")
	}
	return contracts.ConsoleUUID(query.Get("document_id")) && contracts.ConsoleUUID(query.Get("version_id"))
}

// LibraryLogicalSelection parses a logical Library redirect route into canonical
// view query parameters.
func LibraryLogicalSelection(r *http.Request, grantWorkspace string) (url.Values, error) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, contracts.LibraryLogicalPrefix), "/")
	workspace := ""
	if len(parts) == 4 && parts[0] == "w" && contracts.LibraryID(parts[1]) {
		workspace = parts[1]
		parts = parts[2:]
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if len(parts) != 2 || !contracts.LibraryID(parts[0]) || !contracts.LibraryID(parts[1]) ||
		workspace != "" && (!contracts.ConsoleUUID(parts[0]) || !contracts.ConsoleUUID(parts[1])) ||
		r.URL.RawPath != "" || err != nil || query.Has("page") && !contracts.ConsolePage(query.Get("page")) ||
		!contracts.ConsolePageQuery(query.Get("page_query")) || !contracts.ConsoleFragment(query.Get("page_fragment")) {
		return nil, errors.New("invalid Library logical route")
	}
	for name, values := range query {
		if name != "page" && name != "page_query" && name != "page_fragment" || len(values) != 1 {
			return nil, errors.New("invalid Library logical query")
		}
	}
	query.Set("document_id", parts[0])
	query.Set("version_id", parts[1])
	if workspace == "" {
		workspace = grantWorkspace
	}
	if workspace != "" {
		query.Set("workspace", workspace)
	}
	return query, nil
}

func denyConsoleAuth(w http.ResponseWriter, r *http.Request, err error) {
	failure := consoleFailure(403, "DENIED", contracts.ActionDenied)
	switch connect.CodeOf(err) {
	case connect.CodeUnauthenticated:
		failure = consoleFailure(401, "UNAUTHENTICATED", contracts.ActionDenied)
	case connect.CodeResourceExhausted:
		failure = consoleFailure(429, "BUSY", contracts.ActionRetry)
	case connect.CodeUnavailable:
		failure = consoleFailure(503, "UNAVAILABLE", contracts.ActionRetry)
		failure.Error.Retryable = true
	}
	writeConsole(w, RequestID(r.Context()), router.Result{}, failure)
}

type consoleSelection struct {
	Workspace string `json:"workspace"`
	After     string `json:"after,omitempty"`
}

func writeConsole(w http.ResponseWriter, id string, result router.Result, failure *router.Failure) {
	if failure != nil {
		for _, value := range failure.Header.Values("Retry-After") {
			w.Header().Set("Retry-After", value)
		}
		writeCockpitJSON(w, failure.Status, struct {
			Error     contracts.RemoteError `json:"error"`
			RequestID string                `json:"request_id"`
		}{failure.Error, id})
		return
	}
	for _, value := range result.Header.Values("ETag") {
		w.Header().Set("ETag", value)
	}
	if result.Status == 204 || result.Status == 304 {
		w.WriteHeader(result.Status)
		return
	}
	writeCockpitJSON(w, result.Status, struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}{result.Data, id})
}

func consoleFailure(status int, code string, class contracts.ActionClass) *router.Failure {
	return &router.Failure{Status: status, Error: contracts.RemoteError{Code: code, Class: class}}
}

func (b *BrowserBoundary) LibraryConsole(routes *router.Router, events *fanin.Broker) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id := RequestID(ctx)
		fail := func(status int, code string, class contracts.ActionClass) {
			failure := consoleFailure(status, code, class)
			ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), "")
			writeConsole(w, id, router.Result{}, failure)
		}
		state, ok := ctx.Value(authRequestKey{}).(*authRequest)
		if !ok || state.owner != b {
			fail(401, "UNAUTHENTICATED", contracts.ActionDenied)
			return
		}
		if routes == nil || state.ingress == ingress(router.DesktopLibrary) &&
			r.URL.Path != LibraryConsolePath && r.URL.Path != LibrarySavePositionPath {
			fail(403, "DENIED", contracts.ActionDenied)
			return
		}
		if r.Method != http.MethodPost || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery || len(r.Header.Values("Content-Encoding")) != 0 {
			fail(400, "INVALID_REQUEST", contracts.ActionFixRequest)
			return
		}
		for _, value := range r.Header.Values("Connection") {
			for name := range strings.SplitSeq(strings.ToLower(value), ",") {
				name = strings.TrimSpace(name)
				if name != "close" && name != "keep-alive" && name != "upgrade" {
					fail(400, "INVALID_REQUEST", contracts.ActionFixRequest)
					return
				}
			}
		}
		access := b.cockpitAccess(state)
		access.LibraryOrigin = b.libraryOrigin
		if r.URL.Path == LibraryConsoleEventsPath || r.URL.Path == LibraryConsoleIdentityPath {
			var input consoleSelection
			if !boundedCockpitJSON(w, r, &input, 4096, "workspace", "after") || input.Workspace != "" && !contracts.LibraryID(input.Workspace) ||
				input.After != "" && (r.URL.Path != LibraryConsoleEventsPath || len(input.After) > 128 || !cockpitSelector(input.After)) {
				fail(400, "INVALID_REQUEST", contracts.ActionFixRequest)
				return
			}
			if err := b.chargeProduct(ctx, true); err != nil {
				fail(429, "BUSY", contracts.ActionRetry)
				return
			}
			call, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if r.URL.Path == LibraryConsoleEventsPath {
				if failure := routes.ConsoleScope(call, access, input.Workspace); failure != nil {
					ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(access.Ingress))
					writeConsole(w, id, router.Result{}, failure)
					return
				}
				b.libraryConsoleEvents(w, r, events, id, input)
				return
			}
			identity, failure := routes.ConsoleIdentity(call, access, input.Workspace)
			if failure != nil {
				ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(access.Ingress))
				writeConsole(w, id, router.Result{}, failure)
				return
			}
			data, _ := json.Marshal(identity)
			writeConsole(w, id, router.Result{Status: 200, Data: data}, nil)
			return
		}
		var call router.ConsoleCall
		var failure *router.Failure
		if r.URL.Path == LibrarySavePositionPath {
			var input router.SaveReadingPosition
			if !boundedCockpitJSON(w, r, &input, 16384, "workspace", "version_id", "page_path", "page_query", "page_fragment", "key", "if_match", "if_none_match") {
				fail(400, "INVALID_REQUEST", contracts.ActionFixRequest)
				return
			}
			call, failure = router.ConsoleSave(input, access.Ingress)
		} else {
			var input router.ConsoleRequest
			if !boundedCockpitJSON(w, r, &input, 128*1024, "workspace", "method", "path", "headers", "body", "passive", "search") {
				fail(400, "INVALID_REQUEST", contracts.ActionFixRequest)
				return
			}
			call, failure = router.ParseConsole(input, access.Ingress)
		}
		if failure != nil {
			ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(access.Ingress))
			writeConsole(w, id, router.Result{}, failure)
			return
		}
		if access.Ingress == router.DesktopLibrary && call.Workspace() != state.libraryWorkspace {
			fail(403, "DENIED", contracts.ActionDenied)
			return
		}
		if err := b.chargeProduct(ctx, call.Read() || r.URL.Path == LibrarySavePositionPath); err != nil {
			fail(429, "BUSY", contracts.ActionRetry)
			return
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		result, failure := routes.Console(ctx, access, call)
		if failure != nil {
			ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(access.Ingress))
		}
		writeConsole(w, id, result, failure)
	})
}

func (b *BrowserBoundary) libraryConsoleEvents(w http.ResponseWriter, r *http.Request, events *fanin.Broker, id string, input consoleSelection) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	viewer, err := b.cockpitViewer(ctx)
	if err != nil || events == nil {
		failure := consoleFailure(503, "UNAVAILABLE", contracts.ActionUnavailable)
		ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), "")
		writeConsole(w, id, router.Result{}, failure)
		return
	}
	release, err := b.reserveStream(ctx)
	if err != nil {
		failure := consoleFailure(429, "BUSY", contracts.ActionRetry)
		ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), "")
		writeConsole(w, id, router.Result{}, failure)
		return
	}
	defer release()
	viewer.Tool, viewer.Workspace = domain.ToolHaeryong, input.Workspace
	sub, err := events.Subscribe(ctx, viewer, fanin.Visible, input.After)
	if err != nil {
		failure := consoleFailure(503, "UNAVAILABLE", contracts.ActionUnavailable)
		ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), "")
		writeConsole(w, id, router.Result{}, failure)
		return
	}
	defer sub.Close()
	frames := make(chan fanin.Frame)
	go func() {
		defer close(frames)
		for {
			frame, err := sub.Next()
			if err != nil {
				return
			}
			select {
			case frames <- frame:
			case <-ctx.Done():
				return
			}
		}
	}()
	controller := http.NewResponseController(w)
	defer interruptResponseOnCancel(ctx, controller, true)()
	w.Header().Set("Content-Type", "text/event-stream")
	if _, err := fmt.Fprint(w, ": ready\n\n"); err != nil || controller.Flush() != nil {
		return
	}
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
		case frame, open := <-frames:
			if !open || frame.Type == "incompatible" {
				return
			}
			if frame.Tool != domain.ToolHaeryong || frame.Source != "library" {
				continue
			}
			if err := writeLibrarySSE(w, frame); err != nil {
				return
			}
		}
		if controller.Flush() != nil {
			return
		}
	}
}

func writeLibrarySSE(w http.ResponseWriter, frame fanin.Frame) error {
	if frame.Type != "event" && frame.Type != "snapshot" && frame.Type != "resync" {
		return nil
	}
	cursor := frame.Cursor
	if cursor != "" && (len(cursor) > 128 || !cockpitSelector(cursor)) {
		cursor = ""
	}
	if cursor != "" {
		if _, err := fmt.Fprintf(w, "id: %s\n", cursor); err != nil {
			return err
		}
	}
	switch frame.Type {
	case "resync":
		_, err := fmt.Fprintf(w, "event: resync.required\ndata: {\"reason\":\"resync.required\",\"stream_epoch\":\"\",\"head\":\"\",\"resume_cursor\":%q}\n\n", cursor)
		return err
	case "event", "snapshot":
		_, err := fmt.Fprint(w, "event: library.invalidated\ndata: {}\n\n")
		return err
	}
	return nil
}
