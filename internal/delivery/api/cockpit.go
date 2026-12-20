package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	cockpitInvokePath   = "/gul.v2.Cockpit/Invoke"
	cockpitDownloadPath = "/gul.v2.Cockpit/Download"
	// Uploads supply the same bounded JSON request in a header, leaving
	// the HTTP body available for the registered content stream.
	cockpitStreamHeader        = "X-Gul-Cockpit-Request"
	cockpitControlLimit        = 256 * 1024
	cockpitMemoControlLimit    = 576 * 1024
	cockpitStreamMetadataLimit = 8 * 1024
)

func (b *BrowserBoundary) cockpit(c *router.Router, download bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		state, ok := ctx.Value(authRequestKey{}).(*authRequest)
		if !ok || state.owner != b || state.origin == "" {
			ObserveRejection(ctx, "unauthenticated", "session_unauthenticated", "")
			_ = connect.NewErrorWriter().Write(w, r, authError(auth.ErrInvalidSession))
			return
		}
		access := b.cockpitAccess(state)
		input, status := cockpitInput(w, r, download)
		libraryDownload := download && input.Tool == domain.ToolHaeryong && (input.Operation == "library-file" || input.Operation == "get-drafts-id-file")
		if input.Operation == "library-file" && libraryDownload && access.Ingress != router.Remote {
			ObserveRejection(ctx, "denied", "permission_denied", string(state.ingress))
			writeCockpitJSON(w, http.StatusForbidden, contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied})
			return
		}
		if input.Operation == "get-drafts-id-file" && libraryDownload && access.Ingress != router.Remote && access.Ingress != router.Local && access.Ingress != router.Desktop {
			ObserveRejection(ctx, "denied", "permission_denied", string(state.ingress))
			writeCockpitJSON(w, http.StatusForbidden, contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied})
			return
		}
		if input.Operation == "library-file" && libraryDownload && (!contracts.ConsoleUUID(input.Arguments.Params["id"]) ||
			len(input.Arguments.Params) != 1 || len(input.Arguments.Query) != 1 || !contracts.ConsolePage(input.Arguments.Query["path"])) {
			status = http.StatusBadRequest
		}
		if input.Operation == "get-drafts-id-file" && libraryDownload {
			rev, err := strconv.ParseInt(input.Arguments.Query["revision"], 10, 64)
			if !contracts.ConsoleUUID(input.Arguments.Params["id"]) || len(input.Arguments.Params) != 1 ||
				len(input.Arguments.Query) != 2 || !contracts.ConsolePage(input.Arguments.Query["path"]) ||
				err != nil || rev < 1 || strconv.FormatInt(rev, 10) != input.Arguments.Query["revision"] {
				status = http.StatusBadRequest
			}
		}
		// Usage uses the read budget and its own registered runner deadline.
		// Admitted Haepari and Mulgae reads use the read budget and an
		// observer-read reservation instead of a stream slot.
		libraryRead := !download && status == 0 && c.LibraryInvoke(input)
		usageRead := !download && status == 0 && router.UsageInvoke(input)
		observerRead := !download && status == 0 && (router.ObserverReadInvoke(input) || router.SorageReadInvoke(input))
		var err error
		if libraryRead || usageRead || observerRead {
			err = b.chargeProduct(ctx, true)
		} else {
			err = b.allowProduct(ctx, r.URL.Path)
		}
		if err != nil {
			observeConnectError(ctx, b, err)
			_ = connect.NewErrorWriter().Write(w, r, err)
			return
		}
		libraryObserverDownload := libraryDownload && status == 0
		if observerRead || libraryObserverDownload {
			release, err := b.reserveObserverRead(ctx, input.Tool)
			if err != nil {
				observeConnectError(ctx, b, err)
				_ = connect.NewErrorWriter().Write(w, r, err)
				return
			}
			defer release()
		}
		if libraryRead || observerRead && (input.Tool == domain.ToolHaepari || input.Tool == domain.ToolSorage) {
			// Mulgae reads keep their registered runner deadline, as Usage does.
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
		} else if !usageRead && !observerRead && !libraryObserverDownload {
			release, err := b.reserveStream(ctx)
			if err != nil {
				observeConnectError(ctx, b, err)
				_ = connect.NewErrorWriter().Write(w, r, err)
				return
			}
			defer release()
		}
		if status != 0 {
			ObserveRejection(ctx, "invalid_request", "fix_request", string(state.ingress))
			writeCockpitJSON(w, status, contracts.RemoteError{Code: "invalid_request", Class: contracts.ActionFixRequest})
			return
		}
		controller := http.NewResponseController(w)
		var idle *time.Timer
		if libraryDownload {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			defer cancel()
			idle = time.AfterFunc(30*time.Second, cancel)
			defer idle.Stop()
		}
		var uploadAborted func() bool
		if input.Stream != nil {
			_ = controller.EnableFullDuplex()
			var cleanup func()
			input.AbortUpload, uploadAborted, cleanup = watchCockpitStream(ctx, controller, true, state.uploadSession)
			defer cleanup()
		} else if download {
			defer interruptResponseOnCancel(ctx, controller, false)()
		}
		dispatch := c.Invoke
		if download {
			dispatch = c.Download
		}
		result, failure := dispatch(ctx, access, input)
		if r.ProtoMajor == 1 && uploadAborted != nil && uploadAborted() {
			w.Header().Set("Connection", "close")
		}
		if failure != nil {
			ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(state.ingress))
			for name, values := range failure.Header {
				w.Header()[name] = values
			}
			writeCockpitJSON(w, failure.Status, failure.Error)
			return
		}
		for name, values := range result.Header {
			w.Header()[name] = values
		}
		if result.Download == nil {
			if result.Status == http.StatusNotModified || result.Status == http.StatusNoContent {
				w.WriteHeader(result.Status)
			} else {
				// Keep the typed page on Invoke, including an explicit null cursor.
				writeCockpitJSON(w, http.StatusOK, result)
			}
			return
		}
		defer result.Download.Close()
		w.WriteHeader(result.Status)
		if err := controller.Flush(); err != nil {
			panic(http.ErrAbortHandler)
		}
		var output io.Writer = w
		if idle != nil {
			output = downloadProgress{output, idle}
		}
		if _, err := io.Copy(output, result.Download); err != nil || ctx.Err() != nil {
			panic(http.ErrAbortHandler)
		}
	})
}

type downloadProgress struct {
	io.Writer
	idle *time.Timer
}

func (d downloadProgress) Write(p []byte) (int, error) {
	n, err := d.Writer.Write(p)
	if n > 0 {
		d.idle.Reset(30 * time.Second)
	}
	return n, err
}

// interruptResponseOnCancel unblocks stream I/O on cancellation. Its returned
// cleanup must run before ServeHTTP returns and net/http recycles the writer.
func interruptResponseOnCancel(ctx context.Context, controller *http.ResponseController, readBody bool) func() {
	_, _, cleanup := watchCockpitStream(ctx, controller, readBody, nil)
	return cleanup
}

func watchCockpitStream(ctx context.Context, controller *http.ResponseController, readBody bool, http1Session context.Context) (abort func(), aborted func() bool, cleanup func()) {
	var mu sync.Mutex
	var done, readAborted, interrupted bool
	abort = func() {
		mu.Lock()
		defer mu.Unlock()
		if !done && !readAborted && ctx.Err() == nil {
			readAborted = controller.SetReadDeadline(time.Now()) == nil
		}
	}
	aborted = func() bool {
		mu.Lock()
		defer mu.Unlock()
		return readAborted
	}
	interrupt := func(sessionEnded bool) {
		mu.Lock()
		defer mu.Unlock()
		if done || interrupted || readAborted && http1Session != nil && !sessionEnded {
			return
		}
		interrupted = true
		deadline := time.Now()
		if readBody && !readAborted {
			_ = controller.SetReadDeadline(deadline)
		}
		_ = controller.SetWriteDeadline(deadline)
	}
	stop := context.AfterFunc(ctx, func() { interrupt(false) })
	var stopSession func() bool
	if http1Session != nil {
		stopSession = context.AfterFunc(http1Session, func() { interrupt(true) })
	}
	cleanup = func() {
		stop()
		if stopSession != nil {
			stopSession()
		}
		// A started AfterFunc can still be using the writer when stop returns.
		mu.Lock()
		done = true
		mu.Unlock()
	}
	return abort, aborted, cleanup
}

func cockpitInput(w http.ResponseWriter, r *http.Request, download bool) (router.Input, int) {
	var input router.Input
	input.Header = r.Header
	var raw []byte
	if metadata := r.Header.Values(cockpitStreamHeader); len(metadata) != 0 {
		if download || len(metadata) != 1 || len(metadata[0]) > cockpitStreamMetadataLimit {
			return input, http.StatusBadRequest
		}
		input.Stream, raw = r.Body, []byte(metadata[0])
		if r.ContentLength >= 0 {
			input.ContentLength = &r.ContentLength
		}
	} else {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
			return input, http.StatusUnsupportedMediaType
		}
		defer r.Body.Close()
		raw, err = io.ReadAll(http.MaxBytesReader(w, r.Body, cockpitMemoControlLimit))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return input, http.StatusRequestEntityTooLarge
			}
			return input, http.StatusBadRequest
		}
		input.Header = r.Header.Clone()
		input.Header.Del("Content-Type")
	}
	if !decodeCockpitRequest(raw, &input.Request) {
		if len(raw) > cockpitControlLimit {
			return input, http.StatusRequestEntityTooLarge
		}
		return input, http.StatusBadRequest
	}
	memoWrite := !download && input.Tool == domain.ToolSorage && (input.Operation == "memo.add" || input.Operation == "memo.update")
	if len(raw) > cockpitControlLimit && !memoWrite {
		return input, http.StatusRequestEntityTooLarge
	}
	return input, 0
}

func decodeCockpitRequest(raw []byte, request *router.Request) bool {
	object, err := contracts.RequestObject(raw)
	if err != nil {
		return false
	}
	for name := range object {
		switch name {
		case "worktree_ref":
			if value, ok := object[name].(string); !ok || value == "" {
				return false
			}
		case "tool", "operation", "workspace", "arguments", "cli", "key", "recover", "confirmed", "confirmation", "plan":
		default:
			return false
		}
	}
	for _, name := range []string{"arguments", "plan"} {
		if args, ok := object[name].(map[string]any); ok {
			for field := range args {
				switch field {
				case "params", "query", "headers", "body":
				default:
					return false
				}
			}
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(request) != nil {
		return false
	}
	if args, ok := object["arguments"].(map[string]any); ok {
		if _, present := args["headers"]; present && request.Arguments.Headers == nil {
			request.Arguments.Headers = map[string]string{}
		}
	}
	return true
}

func writeCockpitJSON(w http.ResponseWriter, status int, result any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}
