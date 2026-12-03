package router

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

func (c invocation) authorize(op contracts.Operation, identity Identity, confirmed bool) *Failure {
	if op.Class == "admin_config" && (c.purpose != invoke || c.access.Ingress != Local && c.access.Ingress != Desktop) {
		return denied()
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
	remote := c.access.Ingress == Remote
	response := c.target.Service.ReadRegistration(op.ID, policy.NativeOperation, policy.ResponseSchemas, policy.RemoteFields, remote)
	if op.Response != "none" && op.Response != "stream" &&
		(len(response.Schemas) == 0 || remote && !contracts.HasRemoteProjection(response)) {
		return Result{}, incompatible()
	}
	completed := false
	if c.target.Registration.ID == domain.ToolGaebokchi && op.Class == "read_with_effect" {
		release, failure := c.router.reserveRefresh(remote)
		if failure != nil {
			return Result{}, failure
		}
		defer func() { release(completed) }()
	}
	result, failure := c.dispatch(ctx, op, policy, response, wire)
	if failure != nil {
		return Result{}, failure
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
	if c.isLibraryRead(op, policy) && op.Method == http.MethodHead {
		result.Status = http.StatusNoContent
	}
	result.Key = key
	completed = failure == nil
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
	resp, err := c.target.Service.Do(ctx, op.ID, wire)
	if err != nil {
		return Result{}, classify(err)
	}
	result, _, failure := c.consume(resp, op, policy, registration, wire)
	return result, failure
}

func (c invocation) consume(resp *serviceclient.Response, op contracts.Operation, policy Policy, registration contracts.ReadRegistration, wire serviceclient.Request) (Result, json.RawMessage, *Failure) {
	status := resp.StatusCode
	if status == http.StatusUnauthorized && c.isLibraryRead(op, policy) {
		defer resp.Body.Close()
		// The rejected credential belongs to Haeryong. HTTP 401 on the
		// Gul browser route signals that the Gul session has ended.
		return Result{}, nil, fail(http.StatusServiceUnavailable, "unavailable", contracts.ActionUnavailable)
	}
	headers := resp.Header
	content := c.haeryongContent(op)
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
	if status >= 200 && status < 300 && c.purpose == download && !fileMetadata {
		if content != 0 && resp.ContentLength >= 0 {
			headers.Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
		}
		headers.Set("Content-Type", "application/octet-stream")
		headers.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": downloadFilename(policy.DownloadName)}))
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
		failure, ok := c.target.Service.ClassifyError(status, raw)
		if content == haeryongContext && wire.Header.Get(contextBinding) != "" && status == http.StatusPreconditionFailed &&
			(!ok || failure.Code != "PRECONDITION_FAILED") {
			return Result{}, nil, invalidToolResponse()
		}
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
	if c.isLibraryRead(op, policy) {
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
	}
	return Result{Data: data, native: native, Header: headers}, native, nil
}

func invalidToolResponse() *Failure {
	return fail(http.StatusBadGateway, "invalid_tool_response", contracts.ActionOperatorRepair)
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
			if strings.EqualFold(unit, "bytes") && decimalDigits(total) {
				failure.Header = http.Header{"Content-Range": {value}}
			}
			return Result{}, failure
		}
		if status == http.StatusPartialContent {
			size, ok := partialContentLength(headers.Get("Content-Range"))
			if !ok || resp.ContentLength >= 0 && size != resp.ContentLength {
				return Result{}, invalidToolResponse()
			}
		} else if status >= 200 && status < 300 && status != http.StatusOK {
			return Result{}, invalidToolResponse()
		}
	case haeryongContext:
		if etag := request.Get("If-None-Match"); etag != "" {
			if status == http.StatusNotModified {
				if headers.Get("ETag") != etag || !slices.Equal(resp.Header.Values(contextVerified), []string{"fresh"}) {
					return Result{}, invalidToolResponse()
				}
				return Result{Status: status, Header: http.Header{
					"Etag": {etag}, contextVerified: {"fresh"},
				}}, nil
			}
			if status >= 200 && status < 300 {
				return Result{}, invalidToolResponse()
			}
		} else if status >= 200 && status < 300 && status != http.StatusOK {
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
