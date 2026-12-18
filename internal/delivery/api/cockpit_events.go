package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/workspace"
)

const (
	cockpitWatchPath = "/gul.v2.Cockpit/Watch"
	cockpitFocusPath = "/gul.v2.Cockpit/Focus"
)

type cockpitWatchRequest struct {
	Tool         domain.ToolID `json:"tool,omitempty"`
	Workspace    string        `json:"workspace"`
	Review       string        `json:"review"`
	After        string        `json:"after"`
	Focus        fanin.Focus   `json:"focus"`
	WorktreeRef  anchors.Ref   `json:"worktree_ref"`
	WorktreeRefs []anchors.Ref `json:"worktree_refs"`
	Job          string        `json:"job"`
}

// watchTool lists the tools a Watch may name explicitly.
func watchTool(tool domain.ToolID) bool {
	return tool == "" || tool == domain.ToolSorage || tool == domain.ToolHaeryong || tool == domain.ToolHaepari || tool == domain.ToolMulgae || router.WorktreeTools(tool)
}

// valid applies the selector rules. Haepari observations are
// installation-wide, and only a Haepari Watch may select one job. A Mulgae
// Watch reads one Workspace project; only it may select a review run.
func (input cockpitWatchRequest) valid() bool {
	if !cockpitSelector(input.Workspace) || !cockpitSelector(input.Review) || len(input.After) > 128 || !watchTool(input.Tool) {
		return false
	}
	if input.Review != "" && (input.Tool != domain.ToolMulgae || !domain.MulgaeRunID(input.Review)) ||
		input.Tool == domain.ToolMulgae && (input.Workspace == "" || input.WorktreeRef != "" || len(input.WorktreeRefs) != 0) {
		return false
	}
	if input.Job != "" && (input.Tool != domain.ToolHaepari || !cockpitSelector(input.Job) || !domain.HaepariID.MatchString(input.Job)) {
		return false
	}
	if input.Tool == domain.ToolSorage && (input.Review != "" || input.Job != "" || input.WorktreeRef != "" || len(input.WorktreeRefs) != 0) {
		return false
	}
	return input.Tool != domain.ToolHaepari ||
		input.Workspace == "" && input.Review == "" && input.WorktreeRef == "" && len(input.WorktreeRefs) == 0
}

type cockpitFocusRequest struct {
	Subscription string      `json:"subscription"`
	Focus        fanin.Focus `json:"focus"`
	Visible      *bool       `json:"visible"`
}

func (b *BrowserBoundary) cockpitViewer(ctx context.Context) (fanin.Viewer, error) {
	session, err := b.Sessions.Current(ctx)
	if err != nil {
		return fanin.Viewer{}, authError(err)
	}
	return fanin.Viewer{PrincipalRef: session.PrincipalRef, Origin: fanin.Origin(b.requestIngress(ctx))}, nil
}

func (b *BrowserBoundary) cockpitWatch(events *fanin.Broker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ingressClass := string(b.requestIngress(ctx))
		if err := b.allowProduct(ctx, cockpitWatchPath); err != nil {
			observeConnectError(ctx, b, err)
			_ = connect.NewErrorWriter().Write(w, r, err)
			return
		}
		release, err := b.reserveStream(ctx)
		if err != nil {
			observeConnectError(ctx, b, err)
			_ = connect.NewErrorWriter().Write(w, r, err)
			return
		}
		defer release()
		controller := http.NewResponseController(w)
		defer interruptResponseOnCancel(ctx, controller, true)()

		var input cockpitWatchRequest
		if !cockpitEventRequest(w, r, &input) || !input.valid() {
			ObserveRejection(ctx, "invalid_request", "fix_request", ingressClass)
			http.Error(w, "invalid cockpit watch request", http.StatusBadRequest)
			return
		}
		if input.Focus == "" {
			input.Focus = fanin.Visible
		}
		viewer, err := b.cockpitViewer(ctx)
		if err != nil {
			observeConnectError(ctx, b, err)
			_ = connect.NewErrorWriter().Write(w, r, err)
			return
		}
		if events == nil {
			ObserveRejection(ctx, "unavailable", "unavailable", ingressClass)
			http.Error(w, "cockpit events unavailable", http.StatusServiceUnavailable)
			return
		}
		viewer.Workspace, viewer.Review, viewer.Tool = input.Workspace, input.Review, input.Tool
		viewer.WorktreeRef, viewer.WorktreeRefs, viewer.Job = input.WorktreeRef, input.WorktreeRefs, input.Job
		sub, err := events.Subscribe(ctx, viewer, input.Focus, input.After)
		if err != nil {
			switch {
			case errors.Is(err, workspace.ErrReattachRequired):
				ObserveRejection(ctx, "reattach_required", "target_missing", ingressClass)
				writeCockpitJSON(w, http.StatusConflict, contracts.RemoteError{Code: "reattach_required", Class: contracts.ActionTargetMissing})
			case errors.Is(err, contracts.ErrIncompatible):
				ObserveRejection(ctx, string(domain.ToolIncompatible), "incompatible", ingressClass)
				writeCockpitJSON(w, http.StatusConflict, contracts.RemoteError{Code: string(domain.ToolIncompatible), Class: contracts.ActionIncompatible})
			case errors.Is(err, fanin.ErrSelection):
				ObserveRejection(ctx, "invalid_request", "fix_request", ingressClass)
				http.Error(w, "cockpit watch unavailable", http.StatusBadRequest)
			default:
				ObserveRejection(ctx, "unavailable", "unavailable", ingressClass)
				http.Error(w, "cockpit watch unavailable", http.StatusServiceUnavailable)
			}
			return
		}
		defer sub.Close()
		w.Header().Set("Content-Type", "application/x-ndjson")
		encoder := json.NewEncoder(w)
		if encoder.Encode(fanin.Frame{Type: "ready", Subscription: sub.ID}) != nil || controller.Flush() != nil {
			return
		}
		for {
			frame, err := sub.Next()
			if err != nil || ctx.Err() != nil || encoder.Encode(frame) != nil || controller.Flush() != nil {
				return
			}
		}
	}
}

func (b *BrowserBoundary) cockpitFocus(events *fanin.Broker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ingressClass := string(b.requestIngress(ctx))
		if err := b.allowProduct(ctx, cockpitFocusPath); err != nil {
			observeConnectError(ctx, b, err)
			_ = connect.NewErrorWriter().Write(w, r, err)
			return
		}
		var input cockpitFocusRequest
		if !cockpitEventRequest(w, r, &input) || input.Subscription == "" ||
			!cockpitSelector(input.Subscription) || input.Visible != nil && input.Focus != "" {
			ObserveRejection(ctx, "invalid_request", "fix_request", ingressClass)
			http.Error(w, "invalid cockpit focus request", http.StatusBadRequest)
			return
		}
		if input.Visible != nil {
			input.Focus = fanin.Hidden
			if *input.Visible {
				input.Focus = fanin.Visible
			}
		}
		if input.Focus != fanin.Focused && input.Focus != fanin.Visible && input.Focus != fanin.Hidden {
			ObserveRejection(ctx, "invalid_request", "fix_request", ingressClass)
			http.Error(w, "invalid cockpit focus request", http.StatusBadRequest)
			return
		}
		viewer, err := b.cockpitViewer(ctx)
		if err != nil {
			observeConnectError(ctx, b, err)
			_ = connect.NewErrorWriter().Write(w, r, err)
			return
		}
		if !events.Focus(input.Subscription, viewer, input.Focus) {
			ObserveRejection(ctx, "not_found", "target_missing", ingressClass)
			http.Error(w, "cockpit subscription unavailable", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func cockpitSelector(value string) bool {
	return len(value) <= 128 && strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.')
	}) < 0
}

func cockpitEventRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	return boundedCockpitJSON(w, r, dst, 4096)
}

func boundedCockpitJSON(w http.ResponseWriter, r *http.Request, dst any, limit int64, fields ...string) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
		return false
	}
	defer r.Body.Close()
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return false
	}
	if !utf8.Valid(raw) {
		return false
	}
	object, err := contracts.RequestObject(raw)
	if err != nil {
		return false
	}
	if len(fields) > 0 {
		for key := range object {
			if !slices.Contains(fields, key) {
				return false
			}
		}
		if search, ok := object["search"].(map[string]any); ok {
			if len(search) != 3 {
				return false
			}
			for key := range search {
				if key != "q" && key != "filters" && key != "cursor" {
					return false
				}
			}
		}
		if position, present := object["position"]; present {
			point, ok := position.(map[string]any)
			if !ok || len(point) != 2 || point["scroll_x"] == nil || point["scroll_y"] == nil {
				return false
			}
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst) == nil
}
