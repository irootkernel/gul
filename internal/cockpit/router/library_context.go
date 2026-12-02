package router

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

// These fixture-only operations seal and verify a temporary object. Production
// context upload, durable resume and adoption have separate owners.
const FixtureContextPath = serviceclient.RenderOpenPath + "/{session_id}/fixture-contexts"
const FixtureContextProofPath = FixtureContextPath + "/{context_id}"
const MaxFixtureContext = 8 * 1024 * 1024

type ContextPage struct {
	Version  string `json:"version_id"`
	Page     string `json:"page_path"`
	Instance string `json:"render_instance_id"`
}

type FixtureContextRequest struct {
	RenderRequest
	Document string `json:"document_id"`
	Page     string `json:"page_path"`
	Instance string `json:"render_instance_id"`
	Media    string `json:"media_type,omitempty"`
	Bytes    []byte `json:"bytes,omitempty"`
	Digest   string `json:"bytes_sha256"`
	Ref      string `json:"context_ref,omitempty"`
}

type contextReceipt struct {
	Ref    string `json:"context_ref"`
	Digest string `json:"bytes_sha256"`
}

func (r *Router) FixtureContext(ctx context.Context, access Access, in FixtureContextRequest) (any, *Failure) {
	if !contracts.LibraryID(in.Document) || !contracts.LibraryPage(in.Page) || !contracts.LibraryID(in.Instance) ||
		len(in.Digest) != 64 || !chunkDigest.MatchString(in.Digest) ||
		in.Ref != "" && (!contracts.LibraryID(in.Ref) || in.Bytes != nil || in.Media != "") {
		return nil, invalid()
	}
	target, identity, failure := r.libraryTarget(ctx, access, in.RenderRequest, true)
	if failure != nil {
		return nil, failure
	}
	defer target.Service.CloseIdleConnections()
	call := invocation{target: target, access: access, purpose: invoke}
	wire := serviceclient.Request{
		Params:        map[string]string{"id": in.Version, "session_id": in.Session},
		Query:         url.Values{"document_id": {in.Document}},
		TrustedHeader: call.trusted(identity, ""),
	}
	if in.Ref == "" {
		digest := sha256.Sum256(in.Bytes)
		if len(in.Bytes) > MaxFixtureContext || hex.EncodeToString(digest[:]) != in.Digest || !utf8.Valid(in.Bytes) ||
			in.Media != "application/json" && in.Media != "text/plain" ||
			in.Media == "application/json" && !json.Valid(in.Bytes) {
			return nil, invalid()
		}
		op, ok := target.Service.OperationAt(http.MethodPost, FixtureContextPath)
		if !ok || op.Body != "stream" || !fixtureContextOperation(op, access.Ingress, "action") {
			return nil, denied()
		}
		wire.Query.Set("page_path", in.Page)
		wire.Query.Set("render_instance_id", in.Instance)
		wire.Header = http.Header{"Content-Type": {"application/octet-stream"}}
		if !target.Service.MatchShape(op, wire.Header.Get("Content-Type"), nil) {
			return nil, incompatible()
		}
		wire.Body = io.NopCloser(bytes.NewReader(in.Bytes))
		size := int64(len(in.Bytes))
		wire.ContentLength = &size
		resp, err := target.Service.Do(ctx, op.ID, wire)
		if err != nil {
			return nil, classify(err)
		}
		var receipt contextReceipt
		valid := resp.StatusCode == http.StatusCreated && renderJSON(resp, &receipt)
		resp.Body.Close()
		if !valid || !contracts.LibraryID(receipt.Ref) || receipt.Digest != in.Digest {
			return nil, invalidToolResponse()
		}
		in.Ref = receipt.Ref
	}
	op, ok := target.Service.OperationAt(http.MethodGet, FixtureContextProofPath)
	if !ok || !fixtureContextOperation(op, access.Ingress, "read") {
		return nil, denied()
	}
	wire.Params["context_id"] = in.Ref
	wire.Query.Del("page_path")
	wire.Query.Del("render_instance_id")
	wire.Body, wire.ContentLength = nil, nil
	page, _ := json.Marshal(ContextPage{in.Version, in.Page, in.Instance})
	etag := `"sha256-` + in.Digest + `"`
	wire.Header = http.Header{
		"Haeryong-Context-Binding": {base64.RawURLEncoding.EncodeToString(page)},
		"If-None-Match":            {etag},
	}
	resp, err := target.Service.Do(ctx, op.ID, wire)
	if err != nil {
		return nil, classify(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotModified || !slices.Equal(resp.Header.Values("ETag"), []string{etag}) ||
		!slices.Equal(resp.Header.Values(contextVerified), []string{"fresh"}) {
		return nil, fail(http.StatusPreconditionFailed, "context_binding_changed", contracts.ActionRefresh)
	}
	if _, failure := access.identity(ctx); failure != nil {
		return nil, failure
	}
	return contextReceipt{in.Ref, in.Digest}, nil
}

func fixtureContextOperation(op contracts.Operation, ingress Ingress, class string) bool {
	return op.Class == class && !op.PrincipalBound && !op.PrincipalEnd && !op.Blocking && op.Cost == "" &&
		op.Confirm == nil && op.Requires == "" && op.Actor != "project" && op.Idempotency != "key-replay-only" &&
		(ingress != Remote || remotePermitted(domain.ToolHaeryong, op, Policy{RemoteClass: class}))
}
