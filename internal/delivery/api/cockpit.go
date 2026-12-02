package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
)

const (
	cockpitInvokePath   = "/gul.v2.Cockpit/Invoke"
	cockpitDownloadPath = "/gul.v2.Cockpit/Download"
	// Uploads supply the same bounded JSON request in a header, leaving
	// the HTTP body available for the registered content stream.
	cockpitStreamHeader        = "X-Gul-Cockpit-Request"
	cockpitControlLimit        = 256 * 1024
	cockpitStreamMetadataLimit = 8 * 1024
)

func (b *BrowserBoundary) cockpit(c *router.Router, download bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if err := b.allowProduct(ctx, r.URL.Path); err != nil {
			_ = connect.NewErrorWriter().Write(w, r, err)
			return
		}
		release, err := b.reserveStream(ctx)
		if err != nil {
			_ = connect.NewErrorWriter().Write(w, r, err)
			return
		}
		defer release()
		state, ok := ctx.Value(authRequestKey{}).(*authRequest)
		if !ok || state.owner != b || state.origin == "" {
			_ = connect.NewErrorWriter().Write(w, r, authError(auth.ErrInvalidSession))
			return
		}
		access := router.Access{Ingress: router.Ingress(b.requestIngress(ctx)), ShellOrigin: state.origin,
			Current: func(ctx context.Context) (router.Identity, error) {
				session, err := b.Sessions.Current(ctx)
				result := router.Identity{PrincipalRef: session.PrincipalRef}
				if session.StepUpValid {
					result.StepUpAt = session.StepUpAt
				}
				return result, err
			},
		}
		input, status := cockpitInput(w, r, download)
		if status != 0 {
			writeCockpitJSON(w, status, contracts.RemoteError{Code: "invalid_request", Class: contracts.ActionFixRequest})
			return
		}
		if input.Stream != nil || download {
			defer interruptResponseOnCancel(ctx, http.NewResponseController(w), input.Stream != nil)()
		}
		dispatch := c.Invoke
		if download {
			dispatch = c.Download
		}
		result, failure := dispatch(ctx, access, input)
		if failure != nil {
			writeCockpitJSON(w, failure.Status, failure.Error)
			return
		}
		for name, values := range result.Header {
			w.Header()[name] = values
		}
		if result.Download == nil {
			writeCockpitJSON(w, http.StatusOK, result)
			return
		}
		defer result.Download.Close()
		w.WriteHeader(result.Status)
		_ = http.NewResponseController(w).Flush()
		if _, err := io.Copy(w, result.Download); err != nil {
			panic(http.ErrAbortHandler)
		}
	})
}

// interruptResponseOnCancel unblocks stream I/O on cancellation. Its returned
// cleanup must run before ServeHTTP returns and net/http recycles the writer.
func interruptResponseOnCancel(ctx context.Context, controller *http.ResponseController, readBody bool) func() {
	var mu sync.Mutex
	var done bool
	stop := context.AfterFunc(ctx, func() {
		mu.Lock()
		defer mu.Unlock()
		if done {
			return
		}
		deadline := time.Now()
		if readBody {
			_ = controller.SetReadDeadline(deadline)
		}
		_ = controller.SetWriteDeadline(deadline)
	})
	return func() {
		stop()
		// A started AfterFunc can still be using the writer when stop returns.
		mu.Lock()
		done = true
		mu.Unlock()
	}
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
	} else {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
			return input, http.StatusUnsupportedMediaType
		}
		defer r.Body.Close()
		raw, err = io.ReadAll(http.MaxBytesReader(w, r.Body, cockpitControlLimit))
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
		return input, http.StatusBadRequest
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
	return decoder.Decode(request) == nil
}

func writeCockpitJSON(w http.ResponseWriter, status int, result any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}
