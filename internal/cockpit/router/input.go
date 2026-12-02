package router

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

var (
	principalRef = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}:[A-Za-z0-9_-]{16,128}$`)
	shellOrigin  = regexp.MustCompile(`^https://[A-Za-z0-9.-]{1,253}(:[0-9]{1,5})?$`)
	keyPattern   = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
	contextETag  = regexp.MustCompile(`^"sha256-[0-9a-fA-F]{64}"$`)
	chunkDigest  = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

const (
	uploadOffset    = "Haeryong-Upload-Offset"
	uploadDigest    = "Haeryong-Upload-Chunk-Sha256"
	uploadLength    = "Haeryong-Upload-Length"
	uploadFinal     = "Haeryong-Upload-Final"
	contextBinding  = "Haeryong-Context-Binding"
	contextVerified = "Haeryong-Context-Verified"
)

func (a Access) identity(ctx context.Context) (Identity, *Failure) {
	if ctx.Err() != nil || a.Current == nil || !(shellOrigin.MatchString(a.ShellOrigin) && a.Ingress != DesktopLibrary ||
		a.Ingress == DesktopLibrary && a.ShellOrigin == a.LibraryOrigin && contracts.DesktopLibraryOrigin(a.LibraryOrigin)) {
		return Identity{}, denied()
	}
	identity, err := a.Current(ctx)
	if err != nil || !principalRef.MatchString(identity.PrincipalRef) {
		return Identity{}, denied()
	}
	return identity, nil
}

func newKey() string {
	var random [16]byte
	_, _ = rand.Read(random[:])
	random[6] = random[6]&0x0f | 0x40
	random[8] = random[8]&0x3f | 0x80
	h := hex.EncodeToString(random[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func (c invocation) trusted(identity Identity, key string) http.Header {
	origin := "local"
	if c.access.Ingress == Remote {
		origin = "remote"
	}
	h := make(http.Header)
	h.Set("Aquarium-Origin", origin)
	h.Set("Aquarium-Shell-Origin", c.access.ShellOrigin)
	h.Set("Aquarium-Principal-Ref", identity.PrincipalRef)
	h.Set("Aquarium-Auth-Strength", "session")
	if !identity.StepUpAt.IsZero() {
		h.Set("Aquarium-Auth-Strength", "step-up")
		h.Set("Aquarium-Step-Up-At", identity.StepUpAt.UTC().Format(time.RFC3339))
	}
	h.Set("Aquarium-Actor", "user")
	h.Set("Aquarium-Request-Id", newKey())
	h.Set("Aquarium-Client", "gul/0.2.0")
	h.Set("Aquarium-Actor-Via", "gul")
	if c.purpose == background {
		h.Set("Aquarium-Passive-Read", "1")
	}
	if key != "" {
		h.Set("Idempotency-Key", key)
	}
	return h
}

func (a Arguments) empty() bool {
	return len(a.Params) == 0 && len(a.Query) == 0 && len(a.Headers) == 0 && len(a.Body) == 0
}

func keyFor(op contracts.Operation, key string) (string, *Failure) {
	if op.Idempotency == "key-optional" && key == "" {
		return newKey(), nil
	}
	switch op.Idempotency {
	case "key-optional", "key-required", "key-replay-only":
		if keyPattern.MatchString(key) {
			return key, nil
		}
	default:
		if key == "" {
			return "", nil
		}
	}
	return "", invalid()
}

func actorValue(name string) (string, bool) {
	switch strings.ToLower(name) {
	case "actor", "as":
		return "user", true
	case "asuser":
		return "true", true
	}
	return "", false
}

func actorArguments(values map[string]string) map[string]string {
	result := maps.Clone(values)
	for name := range result {
		if value, pin := actorValue(name); pin {
			result[name] = value
		}
	}
	return result
}

func requestHeaders(args Arguments, incoming http.Header) (http.Header, bool) {
	headers := make(http.Header)
	for name, values := range incoming {
		canonical := http.CanonicalHeaderKey(name)
		headers[canonical] = append(headers[canonical], values...)
	}
	seen := make(map[string]bool)
	for name, value := range args.Headers {
		name = http.CanonicalHeaderKey(name)
		if seen[name] || len(headers[name]) != 0 {
			return nil, false
		}
		seen[name] = true
		headers.Set(name, value)
	}
	return headers, true
}

func contentTypeNominated(headers http.Header) bool {
	for _, line := range headers.Values("Connection") {
		for name := range strings.SplitSeq(line, ",") {
			if strings.EqualFold(strings.TrimSpace(name), "Content-Type") {
				return true
			}
		}
	}
	return false
}

func (c invocation) wire(op contracts.Operation, policy Policy, input Input, trusted http.Header) (serviceclient.Request, *Failure) {
	args := input.Arguments
	content := c.haeryongContent(op)
	if content != 0 && (args.Headers != nil || len(args.Body) != 0) {
		return serviceclient.Request{}, invalid()
	}
	originalHeaders, ok := requestHeaders(args, input.Header)
	if !ok {
		return serviceclient.Request{}, invalid()
	}
	headers := originalHeaders.Clone()
	for name := range headers {
		if value, pin := actorValue(name); pin {
			headers.Set(name, value)
		}
	}
	query := make(url.Values)
	for name, value := range actorArguments(args.Query) {
		if !slices.Contains(policy.QueryFields, name) {
			return serviceclient.Request{}, invalid()
		}
		query.Set(name, value)
	}
	for _, name := range policy.QueryFields {
		if value, pin := actorValue(name); pin {
			query.Set(name, value)
		}
	}
	if content != 0 {
		if !content.validQuery(query) {
			return serviceclient.Request{}, invalid()
		}
		headers, ok = content.requestHeaders(originalHeaders, op)
		if !ok {
			return serviceclient.Request{}, invalid()
		}
	} else if c.target.Registration.ID == domain.ToolHaeryong && op.Method == http.MethodPost &&
		op.Path == "/api/v1/contexts" && query.Get("input") != "upload" {
		return serviceclient.Request{}, invalid()
	}
	var original, body map[string]any
	wireBody := args.Body
	wireType := ""
	var reader io.ReadCloser
	switch op.Body {
	case "stream":
		if input.Stream == nil || len(args.Body) != 0 || len(originalHeaders.Values("Content-Type")) != 1 {
			return serviceclient.Request{}, invalid()
		}
		wireType, reader = originalHeaders.Get("Content-Type"), input.Stream
		if content != 0 && !validHeaderValue(wireType) {
			return serviceclient.Request{}, invalid()
		}
	case "json", "":
		if input.Stream != nil || op.Body == "json" && len(args.Body) == 0 {
			return serviceclient.Request{}, invalid()
		}
		if len(args.Body) != 0 {
			var err error
			original, err = contracts.RequestObject(args.Body)
			if err != nil {
				return serviceclient.Request{}, invalid()
			}
			body = maps.Clone(original)
			for name := range body {
				if !slices.Contains(policy.BodyFields, name) {
					return serviceclient.Request{}, invalid()
				}
			}
			for _, name := range policy.BodyFields {
				if value, pin := actorValue(name); pin {
					if strings.EqualFold(name, "asUser") {
						body[name] = true
					} else {
						body[name] = value
					}
				}
			}
			if policy.ValidateBody != nil && !policy.ValidateBody(body) {
				return serviceclient.Request{}, invalid()
			}
			if !reflect.DeepEqual(original, body) {
				wireBody, err = json.Marshal(body)
				if err != nil {
					return serviceclient.Request{}, invalid()
				}
			}
			wireType = "application/json"
			if op.Shape != nil {
				media, _, err := mime.ParseMediaType(op.Shape.ContentType)
				if err != nil || media != "application/json" && !strings.HasSuffix(media, "+json") {
					return serviceclient.Request{}, incompatible()
				}
				wireType = op.Shape.ContentType
			}
			reader = io.NopCloser(bytes.NewReader(wireBody))
		}
	case "none":
		if input.Stream != nil || len(args.Body) != 0 {
			return serviceclient.Request{}, invalid()
		}
	}
	if !c.target.Service.MatchShape(op, wireType, wireBody) {
		return serviceclient.Request{}, invalid()
	}
	if wireType != "" {
		if contentTypeNominated(originalHeaders) {
			return serviceclient.Request{}, invalid()
		}
		trusted.Set("Content-Type", wireType)
	}
	wire := serviceclient.Request{Params: actorArguments(args.Params), Query: query, Header: headers, TrustedHeader: trusted, Body: reader}
	if op.Body == "stream" {
		wire.ContentLength, wire.AbortUpload = input.ContentLength, input.AbortUpload
	}
	effective := c.target.Service.EffectiveHeaders(op, wire)
	filtered := serviceclient.FilterRequestHeaders(headers, op.RequestHeaders)
	if wireType != "" && !slices.Equal(effective.Values("Content-Type"), []string{wireType}) {
		return serviceclient.Request{}, incompatible()
	}
	if content != 0 {
		// Registered protocol defaults must not add or replace content fields.
		for _, name := range []string{"Range", "If-Range", "ETag", "If-Match", "If-None-Match",
			uploadOffset, uploadDigest, uploadLength, uploadFinal, contextBinding} {
			if !slices.Equal(headers.Values(name), effective.Values(name)) {
				return serviceclient.Request{}, incompatible()
			}
		}
	}
	for _, pre := range op.Preconditions {
		switch pre.In {
		case "body":
			value := original[pre.Name]
			if value == nil || value == "" || !reflect.DeepEqual(value, body[pre.Name]) {
				return serviceclient.Request{}, invalid()
			}
		case "header":
			before := originalHeaders.Values(pre.Name)
			if len(before) != 1 || before[0] == "" || strings.TrimSpace(before[0]) != before[0] ||
				!slices.Equal(before, filtered.Values(pre.Name)) || !slices.Equal(before, effective.Values(pre.Name)) {
				return serviceclient.Request{}, invalid()
			}
		case "query":
			before := args.Query[pre.Name]
			if before == "" || before != query.Get(pre.Name) {
				return serviceclient.Request{}, invalid()
			}
		}
	}
	return wire, nil
}

func (kind haeryongContent) validQuery(query url.Values) bool {
	switch kind {
	case haeryongFile:
		return validQueryValue(query.Get("path"))
	case haeryongChunk:
		return validQueryValue(query.Get("path")) && query.Get("kind") == "file"
	case haeryongDirectContext:
		return (!query.Has("input") || query.Get("input") == "direct") &&
			validQueryValue(query.Get("version_id")) &&
			(!query.Has("page_path") || validQueryValue(query.Get("page_path"))) &&
			(!query.Has("render_instance_id") || validQueryValue(query.Get("render_instance_id")))
	}
	return true
}

func (kind haeryongContent) requestHeaders(original http.Header, op contracts.Operation) (http.Header, bool) {
	if kind == haeryongChunk || kind == haeryongDirectContext {
		if values := original.Values("Content-Encoding"); len(values) != 0 &&
			(len(values) != 1 || !strings.EqualFold(values[0], "identity")) {
			return nil, false
		}
	}
	var allow []string
	switch kind {
	case haeryongFile:
		allow = []string{"Range", "If-Range", "ETag"}
	case haeryongChunk:
		allow = []string{uploadOffset, uploadDigest, uploadLength, uploadFinal}
	case haeryongContext:
		allow = []string{contextBinding, "If-None-Match"}
	}
	if slices.ContainsFunc(op.Preconditions, func(pre contracts.Precondition) bool {
		return pre.In == "header" && strings.EqualFold(pre.Name, "If-Match")
	}) {
		allow = append(allow, "If-Match")
	}
	headers := serviceclient.FilterRequestHeaders(serviceclient.FilterRequestHeaders(original, op.RequestHeaders), allow)
	for _, values := range headers {
		if len(values) != 1 || !validHeaderValue(values[0]) {
			return nil, false
		}
	}
	switch kind {
	case haeryongFile:
		rangeValue, ifRange := headers.Get("Range"), headers.Get("If-Range")
		if rangeValue != "" && len(original.Values("If-Range")) != 0 && ifRange == "" {
			// Filtering must not turn a conditional range into an unconditional one.
			return nil, false
		}
		if rangeValue != "" && !validByteRange(rangeValue) || ifRange != "" && (rangeValue == "" || !validIfRange(ifRange)) ||
			headers.Get("ETag") != "" && !validETag(headers.Get("ETag")) {
			return nil, false
		}
	case haeryongChunk:
		if !decimalDigits(headers.Get(uploadOffset)) || !chunkDigest.MatchString(headers.Get(uploadDigest)) ||
			headers.Get(uploadLength) != "" && !decimalDigits(headers.Get(uploadLength)) ||
			headers.Get(uploadFinal) != "" && headers.Get(uploadFinal) != "true" {
			return nil, false
		}
	case haeryongContext:
		if len(original.Values(contextBinding)) == 0 {
			headers.Del("If-None-Match")
		} else if len(original.Values("Range")) != 0 ||
			!validContextBinding(headers.Get(contextBinding)) || !contextETag.MatchString(headers.Get("If-None-Match")) {
			return nil, false
		}
	}
	return headers, true
}

func validHeaderValue(value string) bool {
	return strings.TrimSpace(value) == value && validQueryValue(value)
}

func validQueryValue(value string) bool {
	return strings.TrimSpace(value) != "" &&
		!strings.ContainsFunc(value, func(r rune) bool { return r < ' ' || r == 0x7f })
}

func decimalDigits(value string) bool {
	return value != "" && !strings.ContainsFunc(value, func(r rune) bool { return r < '0' || r > '9' })
}

func byteNumber(value string) (int64, bool) {
	if !decimalDigits(value) {
		return 0, false
	}
	n, err := strconv.ParseInt(value, 10, 64)
	return n, err == nil
}

func validByteRange(value string) bool {
	unit, pair, ok := strings.Cut(value, "=")
	first, last, split := strings.Cut(pair, "-")
	start, startOK := byteNumber(first)
	end, endOK := byteNumber(last)
	return ok && split && strings.EqualFold(unit, "bytes") &&
		(first == "" && endOK || startOK && (last == "" || endOK && end >= start))
}

func validIfRange(value string) bool {
	_, err := http.ParseTime(value)
	return err == nil || validETag(value)
}

func validETag(value string) bool {
	value = strings.TrimPrefix(value, "W/")
	if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return false
	}
	for _, b := range []byte(value[1 : len(value)-1]) {
		if b <= ' ' || b == '"' || b == 0x7f {
			return false
		}
	}
	return true
}

func validContextBinding(value string) bool {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != value {
		return false
	}
	doc, err := contracts.RequestObject(raw)
	if err != nil || len(doc) != 3 {
		return false
	}
	if _, ok := doc["version_id"].(string); !ok {
		return false
	}
	for _, name := range []string{"page_path", "render_instance_id"} {
		value, present := doc[name]
		if _, text := value.(string); !present || value != nil && !text {
			return false
		}
	}
	return true
}
