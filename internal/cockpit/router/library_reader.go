package router

import (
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
	Document  string `json:"document_id"`
	Version   string `json:"version_id"`
	Page      string `json:"page,omitempty"`
	Cursor    string `json:"cursor,omitempty"`
}

type ReaderFile struct {
	Path string `json:"path"`
	Size *int64 `json:"size_bytes,omitempty"`
}

type ReaderBootstrap struct {
	Page      string       `json:"page"`
	State     string       `json:"state"`
	Files     []ReaderFile `json:"files"`
	Cursor    string       `json:"next_cursor,omitempty"`
	Policy    string       `json:"policy_key"`
	OtherHost bool         `json:"other_host,omitempty"`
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
	row, _, failure := c.consoleNativeRead(ctx, identity, "library-version", version)
	if failure != nil {
		return "", failure
	}
	if row["version_id"] != version || row["document_id"] != document {
		return "", denied()
	}
	page := explicit
	if page == "" {
		record, _, failure := c.consoleNativeRead(ctx, identity, "get-versions-id-reader-preference", version)
		if failure != nil {
			return "", failure
		}
		value, ok := record["value"].(map[string]any)
		if !ok || value["default_page"] != nil && !contracts.ConsolePage(consoleString(value, "default_page")) {
			return "", invalidToolResponse()
		}
		page = consoleString(value, "default_page")
	}
	var query map[string]string
	if page != "" {
		query = map[string]string{"page_path": page}
	}
	bootstrap, failure := c.readerRead(ctx, identity, "get-versions-id-render-bootstrap", version, query)
	if failure != nil {
		return "", failure
	}
	selected := consoleString(bootstrap, "selected_page")
	if bootstrap["version_id"] != version || bootstrap["selected_page"] != nil && !contracts.ConsolePage(selected) ||
		page != "" && selected == "" {
		return "", invalidToolResponse()
	}
	return selected, nil
}

func (r *Router) LibraryDocumentPolicy(ctx context.Context, access Access, in ReaderRequest, reserved []string) (contracts.LibraryPolicy, *Failure) {
	target, identity, failure := r.libraryTarget(ctx, access, RenderRequest{Workspace: in.Workspace, Version: in.Version}, false)
	if failure != nil {
		return contracts.LibraryPolicy{}, failure
	}
	defer target.Service.CloseIdleConnections()
	call := invocation{router: r, access: access, target: target, purpose: invoke}
	version, _, failure := call.consoleNativeRead(ctx, identity, "library-version", in.Version)
	if failure != nil {
		return contracts.LibraryPolicy{}, failure
	}
	if version["version_id"] != in.Version || version["document_id"] != in.Document {
		return contracts.LibraryPolicy{}, denied()
	}
	return readerPolicy(target.Service, access, in.Version, reserved)
}

func readerPolicy(service *serviceclient.Client, access Access, version string, reserved []string) (contracts.LibraryPolicy, *Failure) {
	policy, err := service.LibraryPolicy(access.ShellOrigin, version, reserved, access.Ingress == DesktopLibrary)
	if err != nil {
		return policy, fail(http.StatusBadGateway, "renderer_policy_invalid", contracts.ActionOperatorRepair)
	}
	return policy, nil
}

func (r *Router) ReadBootstrap(ctx context.Context, access Access, in ReaderRequest, reserved []string) (ReaderBootstrap, *Failure) {
	out := ReaderBootstrap{Files: []ReaderFile{}}
	if !contracts.ConsoleUUID(in.Version) || !contracts.ConsoleUUID(in.Document) ||
		in.Page != "" && !contracts.ConsolePage(in.Page) || in.Cursor != "" && !contracts.ConsoleCursor(in.Cursor) {
		return out, invalid()
	}
	if access.Ingress == Desktop {
		// The native console uses the same prospective Library listener policy.
		access.Ingress, access.ShellOrigin = DesktopLibrary, access.LibraryOrigin
	}
	target, identity, failure := r.libraryTarget(ctx, access, RenderRequest{Workspace: in.Workspace, Version: in.Version}, false)
	if failure != nil {
		return out, failure
	}
	defer target.Service.CloseIdleConnections()
	policy, failure := readerPolicy(target.Service, access, in.Version, reserved)
	if failure != nil {
		return out, failure
	}
	c := invocation{router: r, access: access, target: target, purpose: invoke}
	page, failure := c.readerPage(ctx, identity, in.Version, in.Document, in.Page)
	if failure != nil {
		return out, failure
	}
	out.Page, out.State, out.Policy, out.OtherHost = page, policy.Block, policy.Key, policy.OtherHost
	if out.State == "" {
		if page != "" && len(policy.Origins) != 0 {
			out.State = "ready"
		} else {
			out.State = "files"
		}
	}
	query := map[string]string{}
	if in.Cursor != "" {
		query["cursor"] = in.Cursor
	}
	if out.State == contracts.RendererTailnetFirst || out.State == "ready" && in.Cursor == "" {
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
