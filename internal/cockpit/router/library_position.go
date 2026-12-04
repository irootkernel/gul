package router

import (
	"context"
	"encoding/json"
	"math"
	"net/http"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
)

type PagePositionRequest struct {
	RenderRequest
	Query       string  `json:"page_query,omitempty"`
	Fragment    string  `json:"page_fragment,omitempty"`
	Position    *Scroll `json:"position,omitempty"`
	Key         string  `json:"key,omitempty"`
	IfMatch     string  `json:"if_match,omitempty"`
	IfNoneMatch string  `json:"if_none_match,omitempty"`
}

type Scroll struct {
	X *float64 `json:"scroll_x"`
	Y *float64 `json:"scroll_y"`
}

type PagePosition struct {
	Exists bool   `json:"exists"`
	ETag   string `json:"etag,omitempty"`
	Value  struct {
		Query    string  `json:"page_query"`
		Fragment string  `json:"page_fragment"`
		Position *Scroll `json:"position,omitempty"`
	} `json:"value"`
}

func (r *Router) LibraryPagePosition(ctx context.Context, access Access, in PagePositionRequest, write bool, reserved []string) (PagePosition, *Failure) {
	var out PagePosition
	if !contracts.ConsolePage(in.Page) || !contracts.ConsoleUUID(in.Version) || !contracts.ConsoleUUID(in.Document) || in.Origins != "" {
		return out, invalid()
	}
	input := Input{Request: Request{Arguments: Arguments{
		Params: map[string]string{"id": in.Version},
	}}}
	row := consoleRowByID("get-versions-id-page-position")
	if write {
		if !keyPattern.MatchString(in.Key) || !in.Position.valid() ||
			!contracts.ConsolePageQuery(in.Query) || !contracts.ConsoleFragment(in.Fragment) ||
			!(in.IfNoneMatch == "*" && in.IfMatch == "" || in.IfNoneMatch == "" && contracts.ConsoleETag(in.IfMatch)) {
			return out, invalid()
		}
		row = consoleRow{id: "put-versions-id-page-position", method: http.MethodPut, path: "versions/{id}/page-position",
			query: "page", fields: "page_query page_fragment position", cas: true}
		input.Key = in.Key
		input.Header = make(http.Header)
		if in.IfMatch != "" {
			input.Header.Set("If-Match", in.IfMatch)
		} else {
			input.Header.Set("If-None-Match", "*")
		}
		input.Arguments.Body, _ = json.Marshal(map[string]any{"page_query": in.Query, "page_fragment": in.Fragment, "position": in.Position})
	} else if in.Position != nil || in.Query != "" || in.Fragment != "" || in.Key != "" || in.IfMatch != "" || in.IfNoneMatch != "" {
		return out, invalid()
	}
	target, identity, failure := r.libraryTarget(ctx, access, in.RenderRequest, true)
	if failure != nil {
		return out, failure
	}
	defer target.Service.CloseIdleConnections()
	key := contextRenderKey(target.Service, identity, in.Version, in.Session)
	binding := r.renderBinding(key, access, in.Workspace)
	if binding == nil || binding.document != in.Document {
		return out, denied()
	}
	binding.mu.Lock()
	defer binding.mu.Unlock()
	if !r.renderPolicyCurrent(target, access, in.Version, key, binding, reserved) {
		return out, denied()
	}
	if failure := ownsRender(ctx, target, in.RenderRequest); failure != nil {
		return out, failure
	}
	call := invocation{router: r, access: access, target: target, purpose: invoke}
	page, failure := call.readerPage(ctx, identity, in.Version, in.Document, in.Page)
	if failure != nil {
		return out, failure
	}
	in.Page = page
	input.Arguments.Query = map[string]string{"page": page}
	if write && !binding.acceptPositionIntent(in) {
		return out, fail(http.StatusConflict, "IDEMPOTENCY_CONFLICT", contracts.ActionFixRequest)
	}
	op, wire, failure := call.consoleWire(ctx, identity, row, input)
	if failure != nil {
		return out, failure
	}
	status, data, headers, failure := call.consoleSend(ctx, identity, op, row, wire, false, nil)
	if failure != nil {
		return out, failure
	}
	raw, _ := json.Marshal(data)
	tag := headers.Get("ETag")
	if status != http.StatusOK || json.Unmarshal(raw, &out) != nil ||
		out.Exists && (!contracts.ConsoleETag(out.ETag) || (!write || tag != "") && out.ETag != tag) ||
		write && !out.Exists ||
		!contracts.ConsolePageQuery(out.Value.Query) || !contracts.ConsoleFragment(out.Value.Fragment) {
		return PagePosition{}, invalidToolResponse()
	}
	if p := out.Value.Position; p != nil && (p.X == nil || p.Y == nil) {
		out.Value.Position = nil
	}
	if write && (!out.Value.Position.valid() || *out.Value.Position.X != *in.Position.X || *out.Value.Position.Y != *in.Position.Y ||
		out.Value.Query != in.Query || out.Value.Fragment != in.Fragment) {
		return PagePosition{}, invalidToolResponse()
	}
	return out, nil
}

func (p *Scroll) valid() bool {
	return p != nil && p.X != nil && p.Y != nil && !math.IsNaN(*p.X) && !math.IsNaN(*p.Y) &&
		!math.IsInf(*p.X, 0) && !math.IsInf(*p.Y, 0)
}

func (b *renderBinding) acceptPositionIntent(in PagePositionRequest) bool {
	intent, _ := json.Marshal(in)
	if previous, ok := b.positions[in.Key]; ok {
		return previous == string(intent)
	}
	if b.positions == nil {
		b.positions = make(map[string]string)
	}
	if len(b.positions) == len(b.positionKeys) {
		delete(b.positions, b.positionKeys[b.nextPositionKey])
	}
	b.positionKeys[b.nextPositionKey] = in.Key
	b.nextPositionKey = (b.nextPositionKey + 1) % len(b.positionKeys)
	b.positions[in.Key] = string(intent)
	return true
}
