package router

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

type ReaderRequest struct {
	Workspace string `json:"workspace"`
	Document  string `json:"document_id,omitempty"`
	Version   string `json:"version_id,omitempty"`
	Draft     string `json:"draft_id,omitempty"`
	Revision  int64  `json:"revision,omitempty"`
	Page      string `json:"page,omitempty"`
	Cursor    string `json:"cursor,omitempty"`
}

type ReaderFile struct {
	Path string `json:"path"`
	Size *int64 `json:"size_bytes,omitempty"`
}

type ReaderBootstrap struct {
	Page     string       `json:"page"`
	State    string       `json:"state"`
	Files    []ReaderFile `json:"files"`
	Cursor   string       `json:"next_cursor,omitempty"`
	Policy   string       `json:"policy_key"`
	Revision int64        `json:"revision,omitempty"`
	ETag     string       `json:"etag,omitempty"`
	Document string       `json:"document_id,omitempty"`
}

func readRegularFiles(raw json.RawMessage, out *ReaderBootstrap) bool {
	var listing struct {
		Items []struct {
			Path string          `json:"path"`
			Size json.RawMessage `json:"byte_size"`
			Kind string          `json:"kind"`
		} `json:"items"`
		Cursor string `json:"next_cursor"`
	}
	if json.Unmarshal(raw, &listing) != nil || listing.Cursor != "" && !contracts.ConsoleCursor(listing.Cursor) {
		return false
	}
	for _, file := range listing.Items {
		if file.Kind == "file" && contracts.ConsolePage(file.Path) {
			var size *int64
			if len(file.Size) > 0 && string(file.Size) != "null" {
				n, err := strconv.ParseInt(strings.Trim(string(file.Size), "\""), 10, 64)
				if err != nil || n < 0 {
					return false
				}
				size = &n
			}
			out.Files = append(out.Files, ReaderFile{Path: file.Path, Size: size})
		}
	}
	out.Cursor = listing.Cursor
	return true
}

func (c invocation) readerRead(ctx context.Context, identity Identity, id, version string, query map[string]string) (map[string]any, *Failure) {
	row := consoleRowByID(id)
	input := Input{Request: Request{Arguments: Arguments{Params: map[string]string{"id": version}, Query: query}}}
	op, wire, failure := c.consoleWire(ctx, identity, row, input)
	if failure != nil {
		return nil, failure
	}
	_, data, _, failure := c.consoleSend(ctx, identity, op, row, wire, query["cursor"] != "", nil)
	return data, failure
}

func (c invocation) readerPage(ctx context.Context, identity Identity, version, document, explicit string) (string, *Failure) {
	selected, _, failure := c.readerBootstrapPage(ctx, identity, version, document, explicit)
	return selected, failure
}

func (c invocation) readerBootstrapPage(ctx context.Context, identity Identity, version, document, explicit string) (string, bool, *Failure) {
	row, _, failure := c.consoleNativeRead(ctx, identity, "library-version", version)
	if failure != nil {
		return "", false, failure
	}
	if row["version_id"] != version || row["document_id"] != document {
		return "", false, denied()
	}
	page := explicit
	if page == "" {
		record, _, failure := c.consoleNativeRead(ctx, identity, "get-versions-id-reader-preference", version)
		if failure != nil {
			return "", false, failure
		}
		value, ok := record["value"].(map[string]any)
		if !ok || value["default_page"] != nil && !contracts.ConsolePage(consoleString(value, "default_page")) {
			return "", false, invalidToolResponse()
		}
		page = consoleString(value, "default_page")
	}
	var query map[string]string
	if page != "" {
		query = map[string]string{"page_path": page}
	}
	bootstrap, failure := c.readerRead(ctx, identity, "get-versions-id-render-bootstrap", version, query)
	if failure != nil {
		return "", false, failure
	}
	selected := consoleString(bootstrap, "selected_page")
	if bootstrap["version_id"] != version || bootstrap["selected_page"] != nil && !contracts.ConsolePage(selected) ||
		page != "" && selected == "" {
		return "", false, invalidToolResponse()
	}
	avail, ok := bootstrap["renderer_available"].(bool)
	return selected, !ok || avail, nil
}

func (r *Router) LibraryDocumentPolicy(ctx context.Context, access Access, in ReaderRequest, reserved []string) (contracts.LibraryPolicy, *Failure) {
	isDraft := in.Draft != ""
	renderReq := RenderRequest{Workspace: in.Workspace, Version: in.Version, Draft: in.Draft}
	if isDraft {
		if in.Version != "" || in.Document != "" || !contracts.ConsoleUUID(in.Draft) {
			return contracts.LibraryPolicy{}, invalid()
		}
	} else if !contracts.ConsoleUUID(in.Version) || !contracts.ConsoleUUID(in.Document) {
		return contracts.LibraryPolicy{}, invalid()
	}
	target, identity, failure := r.libraryTarget(ctx, access, renderReq, false)
	if failure != nil {
		return contracts.LibraryPolicy{}, failure
	}
	defer target.Service.CloseIdleConnections()
	call := invocation{router: r, access: access, target: target, purpose: invoke}
	if isDraft {
		draft, _, failure := call.consoleNativeRead(ctx, identity, "get-drafts-id", in.Draft)
		if failure != nil {
			return contracts.LibraryPolicy{}, failure
		}
		if draft["draft_id"] != in.Draft {
			return contracts.LibraryPolicy{}, denied()
		}
		return readerPolicy(target.Service, access, reserved)
	}
	version, _, failure := call.consoleNativeRead(ctx, identity, "library-version", in.Version)
	if failure != nil {
		return contracts.LibraryPolicy{}, failure
	}
	if version["version_id"] != in.Version || version["document_id"] != in.Document {
		return contracts.LibraryPolicy{}, denied()
	}
	return readerPolicy(target.Service, access, reserved)
}

func readerPolicy(service *serviceclient.Client, access Access, reserved []string) (contracts.LibraryPolicy, *Failure) {
	policy, err := service.LibraryPolicy(access.ShellOrigin, reserved)
	if err != nil {
		return policy, fail(http.StatusBadGateway, "renderer_policy_invalid", contracts.ActionOperatorRepair)
	}
	return policy, nil
}

func isHTMLPagePath(p string) bool {
	lower := strings.ToLower(p)
	return strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm")
}

func (r *Router) ReadBootstrap(ctx context.Context, access Access, in ReaderRequest, reserved []string) (ReaderBootstrap, *Failure) {
	out := ReaderBootstrap{Files: []ReaderFile{}}
	isDraft := in.Draft != ""
	if isDraft {
		if in.Version != "" || in.Document != "" || !contracts.ConsoleUUID(in.Draft) || in.Revision < 0 ||
			in.Page != "" && !contracts.ConsolePage(in.Page) || in.Cursor != "" && !contracts.ConsoleCursor(in.Cursor) {
			return out, invalid()
		}
	} else if in.Revision != 0 || !contracts.ConsoleUUID(in.Version) || !contracts.ConsoleUUID(in.Document) ||
		in.Page != "" && !contracts.ConsolePage(in.Page) || in.Cursor != "" && !contracts.ConsoleCursor(in.Cursor) {
		return out, invalid()
	}
	if access.Ingress == Desktop {
		// The native console uses the same prospective Library listener policy.
		access.Ingress, access.ShellOrigin = DesktopLibrary, access.LibraryOrigin
	}
	target, identity, failure := r.libraryTarget(ctx, access, RenderRequest{Workspace: in.Workspace, Version: in.Version, Draft: in.Draft}, false)
	if failure != nil {
		return out, failure
	}
	defer target.Service.CloseIdleConnections()
	policy, failure := readerPolicy(target.Service, access, reserved)
	if failure != nil {
		return out, failure
	}
	c := invocation{router: r, access: access, target: target, purpose: invoke}
	if isDraft {
		return c.readDraftBootstrap(ctx, identity, in, policy)
	}
	page, renderable, failure := c.readerBootstrapPage(ctx, identity, in.Version, in.Document, in.Page)
	if failure != nil {
		return out, failure
	}
	out.Page, out.Policy = page, policy.Key
	if page != "" && renderable && policy.Upstream != "" {
		out.State = "ready"
	} else {
		out.State = "files"
	}
	query := map[string]string{}
	if in.Cursor != "" {
		query["cursor"] = in.Cursor
	}
	if out.State == "ready" && in.Cursor == "" {
		return out, nil
	}
	data, failure := c.readerRead(ctx, identity, "library-files", in.Version, query)
	if failure != nil {
		return out, failure
	}
	raw, err := contracts.ConsoleProject("library-files", in.Version, "", data)
	if err != nil {
		return out, invalidToolResponse()
	}
	if !readRegularFiles(raw, &out) {
		return out, invalidToolResponse()
	}
	return out, nil
}

func draftRevisionInt(raw any) (int64, bool) {
	switch v := raw.(type) {
	case json.Number:
		n, err := v.Int64()
		return n, err == nil && n >= 1
	case float64:
		n := int64(v)
		return n, float64(n) == v && n >= 1
	case int64:
		return v, v >= 1
	default:
		return 0, false
	}
}

func (c invocation) readDraftBootstrap(ctx context.Context, identity Identity, in ReaderRequest, policy contracts.LibraryPolicy) (ReaderBootstrap, *Failure) {
	out := ReaderBootstrap{Files: []ReaderFile{}, Policy: policy.Key}
	rawDraft, _, failure := c.consoleNativeRead(ctx, identity, "get-drafts-id", in.Draft)
	if failure != nil {
		return out, failure
	}
	projectedBytes, err := contracts.ConsoleProject("get-drafts-id", in.Draft, "", rawDraft)
	if err != nil {
		return out, invalidToolResponse()
	}
	dec := json.NewDecoder(bytes.NewReader(projectedBytes))
	dec.UseNumber()
	var draft map[string]any
	if err := dec.Decode(&draft); err != nil {
		return out, invalidToolResponse()
	}
	rev, revOK := draftRevisionInt(draft["revision"])
	state := consoleString(draft, "state")
	etag := consoleString(draft, "etag")
	if draft["draft_id"] != in.Draft || !revOK || state == "" || etag == "" && state == "ready" {
		return out, invalidToolResponse()
	}
	out.Revision = rev
	out.ETag = etag
	if in.Revision > 0 && rev != in.Revision {
		return out, fail(http.StatusConflict, "revision_mismatch", contracts.ActionRefresh)
	}
	if docID := consoleString(draft, "document_id"); contracts.ConsoleUUID(docID) {
		out.Document = docID
	}
	if state != "ready" {
		out.State = state
		return out, nil
	}
	page := in.Page
	if page == "" {
		if dp := consoleString(draft, "default_page"); dp != "" && contracts.ConsolePage(dp) {
			page = dp
		}
	}
	query := map[string]string{"revision": strconv.FormatInt(rev, 10)}
	if in.Cursor != "" {
		query["cursor"] = in.Cursor
	}
	data, failure := c.readerRead(ctx, identity, "get-drafts-id-files", in.Draft, query)
	if failure != nil {
		return out, failure
	}
	raw, err := contracts.ConsoleProject("get-drafts-id-files", in.Draft, "", data)
	if err != nil {
		return out, invalidToolResponse()
	}
	if !readRegularFiles(raw, &out) {
		return out, invalidToolResponse()
	}
	if page == "" {
		for _, f := range out.Files {
			if f.Path == "index.html" {
				page = f.Path
				break
			}
		}
		if page == "" {
			for _, f := range out.Files {
				if isHTMLPagePath(f.Path) {
					page = f.Path
					break
				}
			}
		}
	}
	out.Page = page
	if page != "" && isHTMLPagePath(page) && policy.Upstream != "" {
		out.State = "ready"
	} else {
		out.State = "files"
	}
	return out, nil
}
