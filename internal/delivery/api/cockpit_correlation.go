package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/correlation"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	cockpitGetCorrelationLinksPath = "/gul.v2.Cockpit/GetCorrelationLinks"
	cockpitCorrelationBodyLimit    = 16 * 1024
)

// CorrelationRequest carries public-only browser selection inputs for
// POST /gul.v2.Cockpit/GetCorrelationLinks. Mac-only scope IDs (installation_id,
// library_id, Podway workspace.uuid) are never accepted from browsers; the host
// derives tool scopes from verified workspace/worktree ownership and active
// registrations.
type CorrelationRequest struct {
	WorkspaceID string        `json:"workspace_id,omitempty"`
	WorktreeRef string        `json:"worktree_ref,omitempty"`
	ActiveTool  domain.ToolID `json:"active_tool,omitempty"`
	TargetRef   string        `json:"target_ref,omitempty"`
	Tool        domain.ToolID `json:"tool,omitempty"`
	Kind        string        `json:"kind,omitempty"`
	RecordID    string        `json:"record_id,omitempty"`
	IsAnchor    bool          `json:"is_anchor,omitempty"`
}

// CorrelationResolver resolves 1-hop browser-safe correlation links for one
// authenticated browser selection.
type CorrelationResolver func(ctx context.Context, access router.Access, req CorrelationRequest) (correlation.BrowserLinkSet, *router.Failure)

// CorrelationLinkDTO is the §11 closed allowlist link object returned
// identically on Mac-local, desktop, and remote browser ingresses.
type CorrelationLinkDTO struct {
	Ref         string                       `json:"ref,omitempty"`
	Direction   correlation.LinkDirection    `json:"direction"`
	Status      correlation.LinkStatus       `json:"status"`
	Reason      correlation.UnresolvedReason `json:"reason,omitempty"`
	Tool        domain.ToolID                `json:"tool,omitempty"`
	Kind        string                       `json:"kind,omitempty"`
	RecordID    string                       `json:"record_id,omitempty"`
	WorkspaceID string                       `json:"workspace_id,omitempty"`
	WorktreeRef string                       `json:"worktree_ref,omitempty"`
	Title       string                       `json:"title,omitempty"`
	TargetOnly  bool                         `json:"target_only,omitempty"`
}

// CorrelationLinksResponse is the §11 closed allowlist response for
// POST /gul.v2.Cockpit/GetCorrelationLinks.
type CorrelationLinksResponse struct {
	SubjectRef string               `json:"subject_ref,omitempty"`
	Links      []CorrelationLinkDTO `json:"links"`
	Truncated  bool                 `json:"truncated"`
	ObservedAt time.Time            `json:"observed_at"`
}

func (b *BrowserBoundary) cockpitGetCorrelationLinks(resolve CorrelationResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ingressClass := string(b.requestIngress(ctx))
		if err := b.allowProduct(ctx, cockpitGetCorrelationLinksPath); err != nil {
			observeConnectError(ctx, b, err)
			_ = connect.NewErrorWriter().Write(w, r, err)
			return
		}
		state, _ := ctx.Value(authRequestKey{}).(*authRequest)
		if state == nil || state.owner != b || state.origin == "" {
			ObserveRejection(ctx, "denied", "permission_denied", ingressClass)
			writeCockpitJSON(w, http.StatusForbidden, contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied})
			return
		}
		if resolve == nil {
			ObserveRejection(ctx, "unavailable", "unavailable", string(state.ingress))
			writeCockpitJSON(w, http.StatusServiceUnavailable, contracts.RemoteError{Code: "unavailable", Class: contracts.ActionUnavailable})
			return
		}
		req, status := decodeCorrelationRequest(w, r)
		if status != 0 {
			ObserveRejection(ctx, "invalid_request", "fix_request", string(state.ingress))
			writeCockpitJSON(w, status, contracts.RemoteError{Code: "invalid_request", Class: contracts.ActionFixRequest})
			return
		}
		if !validateCorrelationInput(req) {
			ObserveRejection(ctx, "invalid_request", "fix_request", string(state.ingress))
			writeCockpitJSON(w, http.StatusBadRequest, contracts.RemoteError{Code: "invalid_request", Class: contracts.ActionFixRequest})
			return
		}
		// Wire-valid public refs that do not satisfy strict canonical length
		// (e.g., Dolgorae short Git commit SHAs) are normal unresolved states
		// (HTTP 200), never HTTP 400 errors.
		if req.TargetRef != "" && !contracts.ValidPublicContextRef(req.TargetRef) {
			writeCockpitJSON(w, http.StatusOK, CorrelationLinksResponse{
				SubjectRef: req.TargetRef,
				Links: []CorrelationLinkDTO{{
					Ref:       req.TargetRef,
					Direction: correlation.DirectionOutgoing,
					Status:    correlation.StatusUnresolved,
					Reason:    correlation.ReasonNotIndexed,
				}},
				ObservedAt: b.now().UTC(),
			})
			return
		}
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		set, failure := resolve(callCtx, b.cockpitAccess(state), req)
		if failure != nil {
			ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(state.ingress))
			writeCockpitJSON(w, failure.Status, failure.Error)
			return
		}
		writeCockpitJSON(w, http.StatusOK, projectCorrelationResponse(set, b.now().UTC()))
	}
}

func decodeCorrelationRequest(w http.ResponseWriter, r *http.Request) (CorrelationRequest, int) {
	if r.Method != http.MethodPost {
		return CorrelationRequest{}, http.StatusMethodNotAllowed
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
		return CorrelationRequest{}, http.StatusUnsupportedMediaType
	}
	defer r.Body.Close()
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cockpitCorrelationBodyLimit))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return CorrelationRequest{}, http.StatusRequestEntityTooLarge
		}
		return CorrelationRequest{}, http.StatusBadRequest
	}
	if _, err := contracts.RequestObject(raw); err != nil {
		return CorrelationRequest{}, http.StatusBadRequest
	}
	var req CorrelationRequest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return CorrelationRequest{}, http.StatusBadRequest
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return CorrelationRequest{}, http.StatusBadRequest
	}
	return req, 0
}

func validateCorrelationInput(req CorrelationRequest) bool {
	if req.TargetRef == "" && req.RecordID == "" {
		return false
	}
	if req.WorkspaceID != "" && (!cockpitSelector(req.WorkspaceID) || isUnsafeCorrelationText(req.WorkspaceID)) {
		return false
	}
	if req.WorktreeRef != "" {
		if req.WorkspaceID == "" || !strings.HasPrefix(req.WorktreeRef, "aq:git:worktree:") || !contracts.ValidPublicContextRef(req.WorktreeRef) {
			return false
		}
	}
	if req.ActiveTool != "" && !validCorrelationTool(req.ActiveTool) {
		return false
	}
	if req.Tool != "" && !validCorrelationTool(req.Tool) {
		return false
	}
	if req.Tool == domain.ToolGaebokchi {
		return false
	}
	if req.RecordID != "" && (len(req.RecordID) > 4096 || req.Tool == "" || isUnsafeCorrelationText(req.RecordID)) {
		return false
	}
	if req.Kind != "" && (len(req.Kind) > 64 || strings.EqualFold(req.Kind, "lock_request") || strings.EqualFold(req.Kind, "lock-request") || isUnsafeCorrelationText(req.Kind)) {
		return false
	}
	if req.TargetRef != "" && !contracts.ValidPublicWireContextRef(req.TargetRef) {
		return false
	}
	return true
}

func validCorrelationTool(tool domain.ToolID) bool {
	for _, known := range domain.ToolIDs() {
		if tool == known {
			return true
		}
	}
	return false
}

func isUnsafeCorrelationText(value string) bool {
	return contracts.IsPrivateRef(value) || contracts.ContainsAbsolutePath(value) || strings.ContainsAny(value, "\x00\r\n")
}

// projectCorrelationResponse projects correlation.BrowserLinkSet onto the §11
// closed allowlist DTO identically for Mac-local, desktop, and remote browsers.
func projectCorrelationResponse(set correlation.BrowserLinkSet, observedAt time.Time) CorrelationLinksResponse {
	resp := CorrelationLinksResponse{
		Links:      make([]CorrelationLinkDTO, 0, len(set.Links)),
		Truncated:  set.Truncated,
		ObservedAt: observedAt,
	}
	if set.SubjectRef != "" && contracts.ValidPublicContextRef(set.SubjectRef) {
		resp.SubjectRef = set.SubjectRef
	}
	for _, link := range set.Links {
		if link.Ref != "" && !contracts.ValidPublicContextRef(link.Ref) {
			continue
		}
		if link.WorktreeRef != "" && !contracts.ValidPublicContextRef(link.WorktreeRef) {
			continue
		}
		if strings.EqualFold(link.Kind, "lock_request") || strings.EqualFold(link.Kind, "lock-request") {
			continue
		}
		if link.RecordID != "" && isUnsafeCorrelationText(link.RecordID) {
			continue
		}
		if link.WorkspaceID != "" && isUnsafeCorrelationText(link.WorkspaceID) {
			continue
		}
		title := ""
		if link.Title != "" && !contracts.IsPrivateRef(link.Title) {
			title = contracts.RedactHostPaths(link.Title)
			if contracts.ContainsAbsolutePath(title) {
				title = ""
			}
		}
		resp.Links = append(resp.Links, CorrelationLinkDTO{
			Ref:         link.Ref,
			Direction:   link.Direction,
			Status:      link.Status,
			Reason:      link.Reason,
			Tool:        link.Tool,
			Kind:        link.Kind,
			RecordID:    link.RecordID,
			WorkspaceID: link.WorkspaceID,
			WorktreeRef: link.WorktreeRef,
			Title:       title,
			TargetOnly:  link.TargetOnly,
		})
	}
	return resp
}
