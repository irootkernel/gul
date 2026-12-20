package router

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

// NativeLibrary is issued only to the authenticated Desktop transfer handler.
// Its selected workspace and K2 connection remain bound for its lifetime.
type NativeLibrary struct {
	call      invocation
	identity  Identity
	workspace string
}

type NativeFile struct {
	Path, ETag, Digest string
	Size               int64
}

type NativeUpload struct {
	library                           *NativeLibrary
	ID, complete, abandon, publishKey string
}

func (r *Router) OpenNativeLibrary(ctx context.Context, access Access, workspace string, importing bool) (*NativeLibrary, *Failure) {
	if access.Ingress != Desktop {
		return nil, denied()
	}
	identity, failure := access.identity(ctx)
	if failure != nil {
		return nil, panelUnauthenticated()
	}
	call, failure := r.panelTarget(ctx, access, workspace)
	if failure != nil {
		return nil, failure
	}
	if importing && !call.nativeImportAllowed() ||
		!importing && !call.panelPermits("library-version", "library-files") {
		return nil, denied()
	}
	return &NativeLibrary{call: call, identity: identity, workspace: workspace}, nil
}

func (n *NativeLibrary) File(ctx context.Context, document, version, path string) (NativeFile, *Failure) {
	if !contracts.ConsoleUUID(document) || !contracts.ConsoleUUID(version) || !contracts.ConsolePage(path) {
		return NativeFile{}, invalid()
	}
	info, _, failure := n.call.panelRead(ctx, n.identity, "library-version", panelArgs(version, nil), "")
	if failure != nil {
		return NativeFile{}, failure
	}
	if info.data["document_id"] != document || info.data["version_id"] != version {
		return NativeFile{}, denied()
	}
	args := panelArgs(version, nil)
	seen := map[string]bool{}
	for {
		page, _, failure := n.call.panelRead(ctx, n.identity, "library-files", args, "")
		if failure != nil {
			return NativeFile{}, failure
		}
		for _, item := range page.data["items"].([]any) {
			row := item.(map[string]any)
			if row["path"] != path {
				continue
			}
			size, err := strconv.ParseInt(panelString(row, "byte_size"), 10, 64)
			etag := panelString(row, "etag")
			if row["kind"] != "file" || err != nil || size < 0 || !libraryFileETag.MatchString(etag) {
				return NativeFile{}, invalidToolResponse()
			}
			return NativeFile{Path: path, ETag: etag, Digest: panelString(row, "bytes_sha256"), Size: size}, nil
		}
		cursor := panelString(page.data, "next_cursor")
		if cursor == "" {
			return NativeFile{}, fail(404, "FILE_NOT_FOUND", contracts.ActionTargetMissing)
		}
		if !contracts.ConsoleCursor(cursor) || seen[cursor] {
			return NativeFile{}, invalidToolResponse()
		}
		seen[cursor] = true
		args.Query = map[string]string{"cursor": cursor}
	}
}

func (n *NativeLibrary) Download(ctx context.Context, version string, file NativeFile) (Result, *Failure) {
	if n.call.target.CurrentRegistration != nil && !n.call.target.CurrentRegistration() ||
		n.call.target.CurrentWorkspace != nil && !n.call.target.CurrentWorkspace(ctx, n.identity.SubjectID) ||
		n.call.target.Service.VerifyBinding() != nil {
		return Result{}, denied()
	}
	c := n.call
	c.purpose = download
	return c.execute(ctx, Input{Request: Request{Tool: domain.ToolHaeryong, Operation: "library-file", Workspace: n.workspace,
		Arguments: Arguments{Params: map[string]string{"id": version}, Query: map[string]string{"path": file.Path}}},
		Header: http.Header{"If-Match": {file.ETag}}}, false)
}

func (n *NativeLibrary) mutate(ctx context.Context, id string, args Arguments, key string) (panelNative, *Failure) {
	op, wire, failure := n.call.panelWire(id, args, key)
	if failure != nil {
		return panelNative{}, failure
	}
	if failure := n.call.panelHandoff(ctx, n.identity, op, &wire, key, false, nil); failure != nil {
		return panelNative{}, failure
	}
	return n.call.panelSend(ctx, op, wire, true)
}

func (n *NativeLibrary) CreateUpload(ctx context.Context, project string) (*NativeUpload, *Failure) {
	if !contracts.ConsoleUUID(project) {
		return nil, invalid()
	}
	body := map[string]any{"purpose": "result", "input_mode": "directory",
		"target": map[string]any{"project_id": project, "document_id": nil}}
	key := newKey()
	args := panelArgs("", body)
	receipt, failure := n.mutate(ctx, "post-uploads", args, key)
	if failure != nil && failure.Error.Code == "OUTCOME_UNKNOWN" && ctx.Err() == nil {
		receipt, failure = n.nativeOutcome(ctx, key)
	}
	if failure != nil {
		return nil, failure
	}
	id := panelString(receipt.data, "upload_id")
	if !contracts.ConsoleUUID(id) || receipt.data["state"] != "open" ||
		!contracts.ValidateHaeryongDefinition("checkpoint", receipt.data["checkpoint"]) {
		return nil, invalidToolResponse()
	}
	return &NativeUpload{library: n, ID: id, complete: newKey(), abandon: newKey(), publishKey: newKey()}, nil
}

func (u *NativeUpload) Put(ctx context.Context, relative string, offset, length int64, chunk []byte) *Failure {
	if !contracts.ConsolePage(relative) || offset < 0 || length < offset || int64(len(chunk)) > length-offset {
		return invalid()
	}
	digest := strings.TrimPrefix(contracts.RawDigest(chunk), "sha256:")
	end := offset + int64(len(chunk))
	header := http.Header{
		"Content-Type": {"application/octet-stream"},
		uploadOffset:   {strconv.FormatInt(offset, 10)},
		uploadDigest:   {digest},
		uploadLength:   {strconv.FormatInt(length, 10)},
	}
	if end == length {
		header.Set(uploadFinal, "true")
	}
	n := u.library
	op, policy, failure := n.call.panelOperation("upload-entry-put")
	if failure != nil {
		return failure
	}
	send := func() (panelNative, *Failure) {
		args := panelArgs(u.ID, nil)
		args.Query = map[string]string{"path": relative, "kind": "file"}
		wire, failure := n.call.wire(op, policy, Input{Request: Request{Arguments: args}, Header: header,
			Stream: io.NopCloser(bytes.NewReader(chunk)), ContentLength: new(int64(len(chunk)))}, make(http.Header))
		if failure != nil {
			return panelNative{}, failure
		}
		if failure := n.call.panelHandoff(ctx, n.identity, op, &wire, "", false, nil); failure != nil {
			return panelNative{}, failure
		}
		return n.call.panelSend(ctx, op, wire, true)
	}
	receipt, failure := send()
	if failure != nil && failure.Error.Code == "OUTCOME_UNKNOWN" && ctx.Err() == nil {
		matched, clear := u.chunkRange(ctx, relative, offset, end, digest)
		if matched {
			return nil
		}
		if !clear {
			return failure
		}
		receipt, failure = send()
	}
	if failure != nil {
		return failure
	}
	value, ok := panelDecimal(receipt.data["accepted_offset"])
	if !ok || value != end || !contracts.ValidateHaeryongDefinition("checkpoint", receipt.data["checkpoint"]) {
		return invalidToolResponse()
	}
	return nil
}

const maxNativeRangePages = 64

func (u *NativeUpload) chunkRange(ctx context.Context, relative string, offset, end int64, digest string) (matched, clear bool) {
	n := u.library
	args := panelArgs(u.ID, nil)
	args.Query = map[string]string{"path": relative}
	seen := make(map[string]bool)
	for range maxNativeRangePages {
		page, _, failure := n.call.panelRead(ctx, n.identity, "get-uploads-id-ranges", args, "")
		if failure != nil {
			return false, false
		}
		items, ok := page.data["items"].([]any)
		if !ok || !validPanelCursor(page.data["next_cursor"]) {
			return false, false
		}
		for _, item := range items {
			row, _ := item.(map[string]any)
			start, startOK := panelDecimal(row["offset"])
			length, lengthOK := panelDecimal(row["byte_size"])
			hash := panelString(row, "bytes_sha256")
			if value, present := row["path"]; present && value != relative ||
				!startOK || !lengthOK || length > (1<<63-1)-start || !chunkDigest.MatchString(hash) {
				return false, false
			}
			if start == offset && length == end-offset {
				if matched || hash != digest {
					return false, false
				}
				matched = true
			} else if start < end && offset < start+length {
				return false, false
			}
		}
		cursor := panelString(page.data, "next_cursor")
		if cursor == "" {
			return matched, !matched
		}
		if seen[cursor] {
			return false, false
		}
		seen[cursor] = true
		args.Query["cursor"] = cursor
	}
	return false, false
}

func panelDecimal(value any) (int64, bool) {
	switch v := value.(type) {
	case string:
		value = v
	case interface{ String() string }:
		value = v.String()
	default:
		return 0, false
	}
	text := value.(string)
	n, err := strconv.ParseInt(text, 10, 64)
	return n, err == nil && n >= 0 && strconv.FormatInt(n, 10) == text
}

func (u *NativeUpload) state(ctx context.Context) (panelNative, *Failure) {
	native, _, failure := u.library.call.panelRead(ctx, u.library.identity, "get-uploads-id", panelArgs(u.ID, nil), "")
	if failure == nil && (native.data["upload_id"] != u.ID || !contracts.ValidateHaeryongPanelResponse("get-uploads-id", native.data)) {
		return panelNative{}, invalidToolResponse()
	}
	return native, failure
}

func (u *NativeUpload) Complete(ctx context.Context, accepted int64) *Failure {
	detail, failure := u.state(ctx)
	if failure != nil {
		return failure
	}
	checkpoint := detail.data["checkpoint"].(map[string]any)
	generation, genOK := panelDecimal(checkpoint["generation"])
	byteCount, bytesOK := panelDecimal(checkpoint["accepted_bytes"])
	if !genOK || generation == 1<<63-1 || !bytesOK || byteCount != accepted {
		return invalidToolResponse()
	}
	checkpoint["generation"], checkpoint["complete_input"] = generation+1, true
	args := panelArgs(u.ID, map[string]any{"checkpoint": checkpoint})
	receipt, failure := u.library.mutate(ctx, "post-uploads-id-complete", args, u.complete)
	if failure != nil && failure.Error.Code == "OUTCOME_UNKNOWN" && ctx.Err() == nil {
		receipt, failure = u.library.nativeOutcome(ctx, u.complete)
	}
	if failure == nil && receipt.data["upload_id"] != u.ID {
		return invalidToolResponse()
	}
	return failure
}

func (u *NativeUpload) Sealed(ctx context.Context) (bool, *Failure) {
	detail, failure := u.state(ctx)
	if failure != nil {
		return false, failure
	}
	switch detail.data["state"] {
	case "sealed":
		return true, nil
	case "open", "sealing":
		return false, nil
	default:
		return false, fail(409, "UPLOAD_NOT_SEALED", contracts.ActionRefresh)
	}
}

func (u *NativeUpload) Abandon(ctx context.Context) *Failure {
	receipt, failure := u.library.mutate(ctx, "post-uploads-id-abandon", panelArgs(u.ID, map[string]any{}), u.abandon)
	if failure != nil && failure.Error.Code == "OUTCOME_UNKNOWN" && ctx.Err() == nil {
		receipt, failure = u.library.nativeOutcome(ctx, u.abandon)
	}
	if failure == nil && (receipt.data["upload_id"] != u.ID || receipt.data["state"] != "abandoned") {
		return invalidToolResponse()
	}
	if failure == nil {
		detail, bad := u.state(ctx)
		if bad != nil {
			return bad
		}
		if detail.data["state"] != "abandoned" {
			return invalidToolResponse()
		}
	}
	return failure
}

func (u *NativeUpload) Publish(ctx context.Context, project, title string) (string, *Failure) {
	sealed, failure := u.Sealed(ctx)
	if failure != nil {
		return "", failure
	}
	if !sealed || !contracts.ConsoleUUID(project) || title == "" || len(title) > 256 || !contracts.ConsoleText(title) {
		return "", invalid()
	}
	args := panelArgs("", map[string]any{"upload_id": u.ID, "document_id": nil, "project_id": project,
		"metadata": map[string]any{"document": map[string]string{"title": title}}})
	receipt, failure := u.library.mutate(ctx, "post-imports", args, u.publishKey)
	if failure != nil && failure.Error.Code == "OUTCOME_UNKNOWN" {
		if ctx.Err() == nil {
			return u.PublishOutcome(ctx)
		}
	}
	if failure != nil {
		return "", failure
	}
	return panelString(receipt.data, "job_id"), nil
}

func (u *NativeUpload) PublishOutcome(ctx context.Context) (string, *Failure) {
	receipt, failure := u.library.nativeOutcome(ctx, u.publishKey)
	if failure != nil {
		return "", failure
	}
	if !contracts.ValidateHaeryongPanelResponse("post-imports", receipt.data) {
		return "", outcomeUnknown()
	}
	return panelString(receipt.data, "job_id"), nil
}

func (u *NativeUpload) ReplaceDraft(ctx context.Context, draftID, ifMatch, title, defaultPage string) (string, *Failure) {
	sealed, failure := u.Sealed(ctx)
	if failure != nil {
		return "", failure
	}
	if !sealed || !contracts.ConsoleUUID(draftID) || !contracts.ConsoleETag(ifMatch) {
		return "", invalid()
	}
	payload := map[string]any{"upload_id": u.ID}
	if strings.TrimSpace(title) != "" {
		if len(title) > 256 || !contracts.ConsoleText(title) {
			return "", invalid()
		}
		payload["title"] = strings.TrimSpace(title)
	}
	if strings.TrimSpace(defaultPage) != "" {
		if !contracts.ConsolePage(strings.TrimSpace(defaultPage)) {
			return "", invalid()
		}
		payload["default_page"] = strings.TrimSpace(defaultPage)
	}
	c := u.library.call
	c.target.Policies = map[string]Policy{
		"patch-drafts-id": {BodyFields: []string{"title", "default_page", "upload_id", "document_purpose"}},
	}
	op, policy, failure := c.operation("patch-drafts-id")
	if failure != nil {
		return "", failure
	}
	wire, failure := c.wire(op, policy, Input{
		Request: Request{Arguments: panelArgs(draftID, payload)},
		Header:  http.Header{"If-Match": {ifMatch}},
	}, make(http.Header))
	if failure != nil {
		return "", failure
	}
	if failure := c.panelHandoff(ctx, u.library.identity, op, &wire, u.publishKey, false, nil); failure != nil {
		return "", failure
	}
	receipt, failure := c.panelSend(ctx, op, wire, true)
	if failure != nil && failure.Error.Code == "OUTCOME_UNKNOWN" && ctx.Err() == nil {
		return u.ReplaceDraftOutcome(ctx)
	}
	if failure != nil {
		return "", failure
	}
	if receipt.status == http.StatusAccepted {
		return panelString(receipt.data, "job_id"), nil
	}
	return "", nil
}

func (u *NativeUpload) ReplaceDraftOutcome(ctx context.Context) (string, *Failure) {
	receipt, failure := u.library.nativeOutcome(ctx, u.publishKey)
	if failure != nil {
		return "", failure
	}
	return panelString(receipt.data, "job_id"), nil
}

func (n *NativeLibrary) nativeOutcome(ctx context.Context, key string) (panelNative, *Failure) {
	outcome, _, failure := n.call.panelRead(ctx, n.identity, "operation-outcome",
		Arguments{Params: map[string]string{"operation_id": key}}, "")
	if failure != nil || outcome.data["operation_id"] != key || outcome.data["state"] != "completed" {
		return panelNative{}, outcomeUnknown()
	}
	data, ok := outcome.data["result_metadata"].(map[string]any)
	if !ok {
		return panelNative{}, outcomeUnknown()
	}
	return panelNative{data: data}, nil
}

func (n *NativeLibrary) Job(ctx context.Context, id string) (string, *Failure) {
	reply, _, failure := n.call.panelRead(ctx, n.identity, "get-jobs-id", panelArgs(id, nil), "")
	if failure != nil {
		return "", failure
	}
	job := panelJob(reply.data, id)
	if job == nil {
		return "", invalidToolResponse()
	}
	return panelString(job, "state"), nil
}

func (n *NativeLibrary) CancelJob(ctx context.Context, id, key string) *Failure {
	if !contracts.ConsoleUUID(id) {
		return invalid()
	}
	state, failure := n.Job(ctx, id)
	if failure != nil {
		return failure
	}
	switch state {
	case "completed", "failed", "cancelled":
		return nil
	}
	_, failure = n.mutate(ctx, "post-jobs-id-cancel", panelArgs(id, map[string]any{}), key)
	return failure
}
