package router

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"hash"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

type ContextPage struct {
	Version  string `json:"version_id"`
	Page     string `json:"page_path"`
	Instance string `json:"render_instance_id"`
}

type LibraryContextRequest struct {
	RenderRequest
	Document string `json:"document_id"`
	Page     string `json:"page_path"`
	Instance string `json:"render_instance_id"`
	Digest   string `json:"bytes_sha256"`
	Ref      string `json:"context_ref,omitempty"`
}

type contextReceipt struct {
	Ref    string `json:"context_ref"`
	Digest string `json:"bytes_sha256"`
}

type ContextUpload struct {
	Body          io.ReadCloser
	ContentLength *int64
	Abort         func()
}

type stagedContext struct {
	render  renderContextKey
	digest  string
	page    ContextPage
	expires time.Time
}

func (receipt stagedContext) matches(identity Identity, in LibraryContextRequest, now time.Time) bool {
	return receipt.render.principal == identity.PrincipalRef && receipt.render.session == in.Session &&
		receipt.digest == in.Digest && receipt.page == (ContextPage{in.Version, in.Page, in.Instance}) &&
		now.Before(receipt.expires)
}

func (r *Router) renderContextActive(key renderContextKey) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return time.Now().Before(r.renderLeases[key])
}

func (r *Router) LibraryContext(ctx context.Context, access Access, in LibraryContextRequest, upload ContextUpload) (any, int, *Failure) {
	if r == nil || access.Ingress != DesktopLibrary {
		return nil, 0, denied()
	}
	if !contracts.LibraryID(in.Document) || !contracts.LibraryID(in.Version) || !contracts.LibraryID(in.Session) ||
		!contracts.LibraryPage(in.Page) || !contracts.LibraryID(in.Instance) ||
		!chunkDigest.MatchString(in.Digest) || in.Ref != "" && !contracts.LibraryID(in.Ref) ||
		(in.Ref == "") != (upload.Body != nil) || upload.ContentLength != nil && *upload.ContentLength <= 0 {
		return nil, 0, invalid()
	}
	identity, failure := access.identity(ctx)
	if failure != nil {
		return nil, 0, failure
	}
	var previous stagedContext
	if in.Ref != "" {
		r.mu.Lock()
		previous = r.contexts[in.Ref]
		r.mu.Unlock()
		// Reject an unknown or different owner's ref before even discovery.
		if !previous.matches(identity, in, time.Now()) || !r.renderContextActive(previous.render) {
			return nil, 0, denied()
		}
	}
	target, identity, failure := r.libraryTarget(ctx, access, in.RenderRequest, true)
	if failure != nil {
		return nil, 0, failure
	}
	defer target.Service.CloseIdleConnections()
	if failure := ownsRender(ctx, target, in.RenderRequest); failure != nil {
		return nil, 0, failure
	}
	key := contextRenderKey(target.Service, identity, in.Version, in.Session)
	if !r.renderContextActive(key) {
		return nil, 0, denied()
	}
	call := invocation{target: target, access: access, purpose: invoke}
	if in.Ref == "" {
		return r.stageContext(ctx, call, identity, in, key, upload)
	}
	if previous.render != key || !previous.matches(identity, in, time.Now()) {
		return nil, 0, denied()
	}
	result, status, failure := proveContext(ctx, call, identity, in, previous.page)
	if !r.renderContextActive(key) {
		return nil, 0, denied()
	}
	return result, status, failure
}

func (r *Router) stageContext(ctx context.Context, call invocation, identity Identity, in LibraryContextRequest, key renderContextKey, upload ContextUpload) (any, int, *Failure) {
	client := call.target.Service
	op, ok := client.Operation("context-create")
	if !ok || op.Method != http.MethodPost || op.Path != "/api/v1/contexts" || op.Body != "stream" ||
		op.Response != "json" || op.Class != "action" || op.Idempotency != "key-required" || op.Shape == nil ||
		!client.MatchShape(op, "application/json", nil) {
		return nil, 0, incompatible()
	}
	body := &contextDigestReader{ReadCloser: upload.Body, sum: sha256.New(), length: upload.ContentLength}
	wire := serviceclient.Request{
		Query:         url.Values{"version_id": {in.Version}, "page_path": {in.Page}, "render_instance_id": {in.Instance}, "input": {"direct"}},
		TrustedHeader: call.trusted(identity, newKey()),
		Body:          body,
		ContentLength: upload.ContentLength,
		AbortUpload:   upload.Abort,
	}
	wire.TrustedHeader.Set("Content-Type", "application/json")
	resp, err := client.Do(ctx, op.ID, wire)
	if err != nil {
		return nil, 0, classify(err)
	}
	defer resp.Body.Close()
	if failure := renderRejection(client, resp); failure != nil {
		return nil, 0, failure
	}
	var receipt contextReceipt
	if resp.StatusCode != http.StatusCreated || !renderData(resp, &receipt) ||
		!contracts.LibraryID(receipt.Ref) || receipt.Digest != in.Digest || !body.matches(in.Digest) {
		return nil, 0, invalidToolResponse()
	}
	if _, failure := call.access.identity(ctx); failure != nil {
		return nil, 0, failure
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if !now.Before(r.renderLeases[key]) {
		return nil, 0, denied()
	}
	for ref, entry := range r.contexts {
		if !now.Before(entry.expires) {
			delete(r.contexts, ref)
		}
	}
	staged := stagedContext{key, in.Digest, ContextPage{in.Version, in.Page, in.Instance}, now.Add(30 * time.Minute)}
	if existing, found := r.contexts[receipt.Ref]; found && (!existing.matches(identity, in, now) || existing.render != key) {
		return nil, 0, invalidToolResponse()
	}
	if len(r.contexts) >= 4096 {
		return nil, 0, fail(http.StatusTooManyRequests, "context_capacity", contracts.ActionRetry)
	}
	r.contexts[receipt.Ref] = staged
	return receipt, http.StatusCreated, nil
}

// The HTTP writer reads the upload concurrently with its response reader.
// Publish a digest only after the entire framed request body has been read.
type contextDigestReader struct {
	io.ReadCloser
	mu       sync.Mutex
	sum      hash.Hash
	length   *int64
	read     int64
	complete bool
}

func (r *contextDigestReader) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.mu.Lock()
	defer r.mu.Unlock()
	_, _ = r.sum.Write(p[:n])
	r.read += int64(n)
	if r.length != nil {
		r.complete = (err == nil || err == io.EOF) && r.read == *r.length
	} else {
		r.complete = err == io.EOF
	}
	return n, err
}

func (r *contextDigestReader) matches(digest string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.complete && hex.EncodeToString(r.sum.Sum(nil)) == digest
}

func proveContext(ctx context.Context, call invocation, identity Identity, in LibraryContextRequest, page ContextPage) (any, int, *Failure) {
	client := call.target.Service
	op, ok := client.Operation("get-contexts-id")
	if !ok || op.Method != http.MethodGet || op.Path != "/api/v1/contexts/{id}" ||
		op.Body != "none" || op.Response != "stream" || op.Class != "read" {
		return nil, 0, incompatible()
	}
	raw, _ := json.Marshal(page)
	tag := `"sha256-` + in.Digest + `"`
	wire := serviceclient.Request{
		Params:        map[string]string{"id": in.Ref},
		TrustedHeader: call.trusted(identity, ""),
		Header:        http.Header{contextBinding: {base64.RawURLEncoding.EncodeToString(raw)}, "If-None-Match": {tag}},
	}
	resp, err := client.Do(ctx, op.ID, wire)
	if err != nil {
		return nil, 0, classify(err)
	}
	defer resp.Body.Close()
	if _, failure := call.access.identity(ctx); failure != nil {
		return nil, 0, failure
	}
	switch resp.StatusCode {
	case http.StatusNotModified:
		if slices.Equal(resp.Header.Values("ETag"), []string{tag}) &&
			slices.Equal(resp.Header.Values(contextVerified), []string{"fresh"}) {
			return nil, http.StatusNotModified, nil
		}
	case http.StatusPreconditionFailed:
		raw, err := io.ReadAll(io.LimitReader(resp.Body, serviceclient.MaxControlBytes+1))
		if rejected, ok := client.ClassifyError(resp.StatusCode, raw); err == nil && ok && rejected.Code == "PRECONDITION_FAILED" {
			return nil, http.StatusPreconditionFailed, nil
		}
	case http.StatusUnauthorized:
		return nil, 0, renderRejection(client, resp)
	}
	return nil, 0, invalidToolResponse()
}
