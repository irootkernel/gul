package router

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

var libraryFileETag = regexp.MustCompile(`^"sha256-[0-9a-f]{64}"$`)

func (c invocation) authorize(op contracts.Operation, identity Identity, confirmed bool) *Failure {
	if op.Class == "admin_config" {
		localAllowed := c.access.Ingress == Local && c.target.Registration.ID != domain.ToolHaeryong
		if c.purpose != invoke && c.purpose != libraryPanel || c.access.Ingress != Desktop && !localAllowed {
			return denied()
		}
	}
	if (op.Class == "admin_config" || op.Class == "destructive") && (identity.StepUpAt.IsZero() || !confirmed) {
		return denied()
	}
	return nil
}

func (c invocation) execute(ctx context.Context, input Input, planned bool) (Result, *Failure) {
	op, policy, failure := c.operation(input.Operation)
	if failure != nil {
		return Result{}, failure
	}
	if c.isLibraryRead(op, policy) && op.Cost != "" {
		return Result{}, denied()
	}
	if op.Confirm != nil && !planned && !input.Recover {
		return Result{}, denied()
	}
	if input.Recover {
		if c.access.Ingress == Remote && c.target.Registration.ID == domain.ToolHaeryong && op.Cost == "provider" {
			return Result{}, denied()
		}
		if op.Idempotency != "key-replay-only" || !keyPattern.MatchString(input.Key) || policy.Replay == nil ||
			input.Stream != nil || c.purpose != invoke || op.PrincipalBound ||
			op.OutcomeLookup != "" && policy.Outcome == nil {
			return Result{}, invalid()
		}
		args, err := policy.Replay(input.Key, input.Arguments)
		if err != nil {
			return Result{}, invalid()
		}
		input.Arguments = args
		// Check the declared lookup's authorization before recovery starts.
		if op.OutcomeLookup != "" {
			lookup, _, failure := c.operation(op.OutcomeLookup)
			if failure != nil {
				return Result{}, failure
			}
			if lookup.Class != "read" || len(lookup.Effects) != 0 ||
				lookup.PrincipalBound || lookup.Confirm != nil || lookup.Cost != "" || lookup.Body == "stream" {
				return Result{}, incompatible()
			}
		}
	}
	identity, failure := c.access.identity(ctx)
	if failure != nil {
		return Result{}, failure
	}
	if failure := c.authorize(op, identity, input.Confirmed); failure != nil {
		return Result{}, failure
	}
	key, failure := keyFor(op, input.Key)
	if failure != nil {
		return Result{}, failure
	}
	if !c.inScope(ctx, policy, input.Arguments) {
		return Result{}, denied()
	}
	wire, failure := c.wire(op, policy, input, c.trusted(identity, key))
	if failure != nil {
		return Result{}, failure
	}
	haepari := c.target.Registration.ID == domain.ToolHaepari
	var pages domain.PageBinding
	if haepari {
		c.gateHaepariObserverReads(op.ID, &wire)
		pages = c.haepariPageBinding(op.ID, wire, identity)
		if failure := c.resolveHaepariCursor(op.ID, wire, pages); failure != nil {
			return Result{}, failure
		}
	}
	remote := c.access.Ingress == Remote
	response := c.target.Service.ReadRegistration(op.ID, policy.NativeOperation, policy.ResponseSchemas, policy.RemoteFields, remote)
	if op.Response != "none" && op.Response != "stream" &&
		(len(response.Schemas) == 0 || remote && !contracts.HasRemoteProjection(response)) {
		return Result{}, incompatible()
	}
	fence := c.router.startReadFence(c.target.Registration.ID, c.target.Workspace.WorkspaceID)
	result, failure := c.dispatch(ctx, op, policy, response, wire)
	if failure != nil {
		return Result{}, failure
	}
	if op.Class == "read" && len(result.native) != 0 {
		c.router.emitReadObservation(ReadObservation{
			Tool:        c.target.Registration.ID,
			Operation:   op.ID,
			WorkspaceID: c.target.Workspace.WorkspaceID,
			NativeData:  result.native,
			Fence:       fence,
		})
	}
	if haepari {
		result.ObservedAt = new(time.Now().UTC())
		if result.Page, failure = c.issueHaepariPage(op.ID, result.native, pages); failure != nil {
			return Result{}, failure
		}
	}
	if input.Recover && op.OutcomeLookup != "" {
		args, err := policy.Outcome(key, result.native)
		if err != nil {
			return Result{}, incompatible()
		}
		result, failure = c.execute(ctx, Input{Request: Request{Operation: op.OutcomeLookup, Arguments: args}}, false)
	}
	if c.isLibraryRead(op, policy) && op.ID == "library-capabilities" {
		result.Library = c.libraryCapabilities()
	}
	if c.target.Registration.ID == domain.ToolHaeryong && op.Method == http.MethodHead {
		result.Status = http.StatusNoContent
	}
	result.Key = key
	return result, failure
}

func (c invocation) dispatch(ctx context.Context, op contracts.Operation, policy Policy, registration contracts.ReadRegistration, wire serviceclient.Request) (Result, *Failure) {
	if op.PrincipalBound {
		if c.target.OpenPrincipal == nil || policy.PrincipalHandle == nil || op.Response == "none" ||
			op.Body == "stream" || op.Class == "admin_config" || op.Class == "destructive" {
			return Result{}, incompatible()
		}
		var result Result
		var rejected *Failure
		err := c.target.OpenPrincipal(ctx, op.ID, wire, func(resp *serviceclient.Response) (string, error) {
			var native json.RawMessage
			result, native, rejected = c.consume(resp, op, policy, registration, wire)
			if rejected != nil {
				return "", contracts.ErrIncompatible
			}
			return policy.PrincipalHandle(native)
		}, func(string) error { return nil })
		if rejected != nil {
			return Result{}, rejected
		}
		if err != nil {
			return Result{}, classify(err)
		}
		return result, nil
	}
	if c.access.Ingress == Remote && c.target.Registration.ID == domain.ToolHaeryong && op.Cost == "provider" &&
		(c.target.RemoteAIEnabled == nil || !c.target.RemoteAIEnabled()) {
		return Result{}, denied()
	}
	resp, err := c.target.Service.Do(ctx, op.ID, wire)
	if err != nil {
		return Result{}, classify(err)
	}
	result, _, failure := c.consume(resp, op, policy, registration, wire)
	return result, failure
}

func (c invocation) consume(resp *serviceclient.Response, op contracts.Operation, policy Policy, registration contracts.ReadRegistration, wire serviceclient.Request) (Result, json.RawMessage, *Failure) {
	status := resp.StatusCode
	headers := resp.Header
	content := c.haeryongContent(op)
	if c.target.Registration.ID == domain.ToolHaeryong {
		headers = haeryongResponseHeaders(headers)
		if content == haeryongFile && !libraryFileETag.MatchString(headers.Get("ETag")) {
			headers.Del("ETag")
		}
		if status == http.StatusUnauthorized {
			defer resp.Body.Close()
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, serviceclient.MaxControlBytes))
			_, _ = c.target.Service.ClassifyError(status, raw)
			return Result{}, nil, fail(http.StatusServiceUnavailable, "unavailable", contracts.ActionUnavailable)
		}
		if status == http.StatusNotModified && op.Class == "read" && (content == haeryongFile || headers.Get("ETag") != "") {
			defer resp.Body.Close()
			if headers.Get("ETag") == "" {
				return Result{}, nil, invalidToolResponse()
			}
			if content == haeryongFile && (!sameValidator(wire.Header.Get("If-None-Match"), headers.Get("ETag")) || resp.ContentLength > 0) {
				return Result{}, nil, invalidToolResponse()
			}
			if content == haeryongFile {
				var first [1]byte
				if _, err := io.ReadFull(resp.Body, first[:]); err != io.EOF {
					return Result{}, nil, invalidToolResponse()
				}
			}
			return Result{Status: status, Header: headers}, nil, nil
		}
		if status == http.StatusNoContent && op.Response == "none" {
			resp.Body.Close()
			return Result{Status: status, Header: headers}, nil, nil
		}
	}
	if content != 0 || c.purpose == download {
		headers = downloadHeaders(headers)
	}
	result, failure := content.contentResponse(resp, headers, wire.Header)
	if result.Status != 0 || failure != nil {
		defer resp.Body.Close()
		return result, nil, failure
	}
	var fileMetadata bool
	if content == haeryongFile && (status == http.StatusOK || status == http.StatusPartialContent) && len(resp.ContentType) != 0 {
		if len(resp.ContentType) != 1 {
			defer resp.Body.Close()
			return Result{}, nil, invalidToolResponse()
		}
		media, _, err := mime.ParseMediaType(resp.ContentType[0])
		if err != nil || media == "application/json" && status == http.StatusPartialContent {
			defer resp.Body.Close()
			return Result{}, nil, invalidToolResponse()
		}
		fileMetadata = media == "application/json"
	}
	if status == http.StatusRequestedRangeNotSatisfiable && c.purpose == download && content == 0 {
		defer resp.Body.Close()
		failure := fail(status, "range_not_satisfiable", contracts.ActionFixRequest)
		value := headers.Get("Content-Range")
		unit, total, _ := strings.Cut(value, " */")
		if _, ok := byteNumber(total); strings.EqualFold(unit, "bytes") && ok {
			failure.Header = http.Header{"Content-Range": {value}}
		}
		return Result{}, nil, failure
	}
	if status >= 200 && status < 300 && c.purpose == download && !fileMetadata {
		if content != 0 && resp.ContentLength >= 0 {
			headers.Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
		}
		headers.Set("Content-Type", "application/octet-stream")
		headers.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": downloadFilename(policy.DownloadName)}))
		if content == haeryongFile {
			headers.Set("Content-Disposition", libraryDisposition(wire.Query.Get("path")))
		}
		headers.Set("X-Content-Type-Options", "nosniff")
		headers.Set("Cache-Control", "no-store")
		headers.Set("Content-Security-Policy", "default-src 'none'; sandbox; frame-ancestors 'none'")
		return Result{Status: status, Header: headers, Download: resp.Body}, nil, nil
	}
	defer resp.Body.Close()
	if status >= 300 && status < 400 {
		return Result{}, nil, fail(http.StatusBadGateway, "tool_redirect", contracts.ActionOperatorRepair)
	}
	if status >= 200 && status < 300 && op.Response == "none" {
		return Result{Header: headers}, nil, nil
	}
	maxBytes := int64(serviceclient.MaxControlBytes)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || int64(len(raw)) > maxBytes {
		return Result{}, nil, invalidToolResponse()
	}
	if status < 200 || status >= 300 {
		failure, ok := c.target.Service.ClassifyOperationError(op.ID, status, raw)
		if ok {
			return Result{}, nil, &Failure{Status: status, Error: failure}
		}
		return Result{}, nil, fail(http.StatusBadGateway, "unknown_tool_error", contracts.ActionOperatorRepair)
	}
	decoded, err := contracts.DecodeRead(registration, contracts.ReadInput{HTTPStatus: status, Body: raw})
	if err != nil {
		if fileMetadata {
			return Result{}, nil, invalidToolResponse()
		}
		return Result{}, nil, classify(err)
	}
	if failure, ok := decoded.Failure(); ok {
		if fileMetadata {
			return Result{}, nil, invalidToolResponse()
		}
		return Result{}, nil, &Failure{Status: http.StatusBadGateway, Error: failure}
	}
	native := decoded.LocalData()
	if fileMetadata {
		metadata, err := contracts.RequestObject(native)
		path, _ := metadata["path"].(string)
		kind, _ := metadata["kind"].(string)
		if err != nil || strings.TrimSpace(path) == "" || kind != "directory" && kind != "symlink" {
			return Result{}, nil, invalidToolResponse()
		}
	}
	data := native
	if c.isLibraryRead(op, policy) || (c.target.Registration.ID == domain.ToolHaeryong && slices.Contains(policy.ResponseSchemas, contracts.HaeryongLibrarySchema)) {
		data, err = contracts.ProjectHaeryongLibrary(decoded)
		if err != nil {
			if fileMetadata {
				return Result{}, nil, invalidToolResponse()
			}
			return Result{}, nil, classify(err)
		}
	} else if registration.Remote {
		data, err = contracts.ProjectRemote(decoded)
		if err != nil {
			return Result{}, nil, classify(err)
		}
	} else if registration.Tool == domain.ToolHaepari || registration.Tool == domain.ToolSorage {
		// Haepari and Sorage DTOs are closed on every ingress, including the Mac.
		data, err = contracts.ProjectLocal(decoded)
		if err != nil {
			return Result{}, nil, classify(err)
		}
	}
	result = Result{Data: data, native: native, Header: headers}
	if registration.Tool == domain.ToolSorage && (op.ID == "handoff.list" || op.ID == "memo.list" || op.ID == "channel.list") {
		if cursor := projectedSorageNextCursor(data); len(cursor) != 0 {
			result.Page = &ReadPage{NextCursor: cursor}
		}
	}
	return result, native, nil
}

func projectedSorageNextCursor(data json.RawMessage) json.RawMessage {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil
	}
	raw, present := doc["nextCursor"]
	if !present {
		return nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "null" {
		return json.RawMessage("null")
	}
	var cursor string
	if err := json.Unmarshal(raw, &cursor); err != nil {
		return nil
	}
	return json.RawMessage(trimmed)
}

func invalidToolResponse() *Failure {
	return fail(http.StatusBadGateway, "invalid_tool_response", contracts.ActionOperatorRepair)
}

func haeryongResponseHeaders(source http.Header) http.Header {
	headers := downloadHeaders(source)
	if tag := headers.Get("ETag"); !validETag(tag) || strings.ContainsAny(tag, "/\\") {
		headers.Del("ETag")
	}
	if value := headers.Get("Content-Range"); value != "" {
		unit, total, _ := strings.Cut(value, " */")
		if _, valid := partialContentLength(value); !valid && !(unit == "bytes" && decimalDigits(total)) {
			headers.Del("Content-Range")
		}
	}
	if value := headers.Get("Accept-Ranges"); value != "bytes" && value != "none" {
		headers.Del("Accept-Ranges")
	}
	if _, err := http.ParseTime(headers.Get("Last-Modified")); err != nil {
		headers.Del("Last-Modified")
	}
	return headers
}

func downloadHeaders(source http.Header) http.Header {
	headers := make(http.Header)
	for _, name := range []string{"ETag", "Content-Range", "Accept-Ranges", "Last-Modified"} {
		if values := source.Values(name); len(values) == 1 && validHeaderValue(values[0]) {
			headers.Set(name, values[0])
		}
	}
	return headers
}

// contentResponse handles the Haeryong status exceptions and checks byte
// framing before the caller can commit attachment headers.
func (kind haeryongContent) contentResponse(resp *serviceclient.Response, headers, request http.Header) (Result, *Failure) {
	status := resp.StatusCode
	switch kind {
	case haeryongFile:
		if status == http.StatusRequestedRangeNotSatisfiable {
			failure := fail(status, "range_not_satisfiable", contracts.ActionFixRequest)
			value := headers.Get("Content-Range")
			unit, total, _ := strings.Cut(value, " */")
			if _, ok := byteNumber(total); strings.EqualFold(unit, "bytes") && ok {
				failure.Header = http.Header{"Content-Range": {value}}
			}
			return Result{}, failure
		}
		if status == http.StatusPartialContent {
			size, ok := partialContentLength(headers.Get("Content-Range"))
			if !ok || size != resp.ContentLength || !matchesByteRange(request.Get("Range"), headers.Get("Content-Range")) ||
				!validRangeETag(request.Get("If-Range"), headers.Get("ETag")) {
				return Result{}, invalidToolResponse()
			}
		} else if status >= 200 && status < 300 && (status != http.StatusOK || headers.Get("Content-Range") != "") {
			return Result{}, invalidToolResponse()
		}
	default:
		return Result{}, nil
	}
	if status >= 200 && status < 300 && len(resp.ContentEncoding) != 0 &&
		(len(resp.ContentEncoding) != 1 || !strings.EqualFold(resp.ContentEncoding[0], "identity")) {
		return Result{}, invalidToolResponse()
	}
	return Result{}, nil
}

func partialContentLength(value string) (int64, bool) {
	unit, rest, unitOK := strings.Cut(value, " ")
	pair, total, totalOK := strings.Cut(rest, "/")
	first, last, rangeOK := strings.Cut(pair, "-")
	start, startOK := byteNumber(first)
	end, endOK := byteNumber(last)
	size, sizeOK := byteNumber(total)
	if !unitOK || !rangeOK || !totalOK || !strings.EqualFold(unit, "bytes") ||
		!startOK || !endOK || start > end || total != "*" && (!sizeOK || end >= size) {
		return 0, false
	}
	length := end - start + 1
	return length, length > 0
}

func downloadFilename(name string) string {
	if index := strings.LastIndexAny(name, "/\\"); index >= 0 {
		name = name[index+1:]
	}
	var safe strings.Builder
	for _, ch := range name {
		if safe.Len() >= 120 {
			break
		}
		if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.ContainsRune(" ._-", ch) {
			safe.WriteRune(ch)
		} else {
			safe.WriteByte('_')
		}
	}
	if name = strings.Trim(safe.String(), ". "); name != "" {
		return name
	}
	return "download"
}
