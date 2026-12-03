// Package fixturerenderer implements the Gul-owned viewer protocol fixture.
// It uses no Haeryong binary, private state, or real owner credentials.
package fixturerenderer

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

const DocumentID = "fixture-doc"
const VersionID = "fixture-v1"
const Lease = 20 * time.Second

const unmappedVersionID = "fixture-unmapped"
const unmappedFile = "notes/unmapped.txt"
const unmappedText = "fixture unmapped version\n"

const manifestPath = "/aquarium/v1/operations"
const closeOperation = "render-close"
const principalEndPath = "/api/v1/principal-end"

type Counts struct {
	Opens, Renews, Closes, Ends, Handoffs, Proofs, Watches, Active int
	SharedCookie                                                   bool
}

type delivery struct {
	principal, origin, shell, secret string
	cookie                           string
	handoffExpires, lease            time.Time
	active, closed                   bool
	contexts                         map[string]sealed
}

type sealed struct {
	page   router.ContextPage
	bytes  []byte
	digest string
}

type Fixture struct {
	mu          sync.Mutex
	sessions    map[string]*delivery
	subscribers map[chan string]bool
	counts      Counts
	hidden      bool
	current     int
	shells      map[string][2]string
	origins     [2][2]string
	manifest    []byte
	describe    contracts.Describe
	producer    *http.Server

	// BeforeOpenReply allows the native integration tests to stop a confirmed
	// producer reply behind the end barrier or simulate a lost response.
	BeforeOpenReply func(context.Context) bool
}

func StartProducer(root string, principalEnd bool) (*Fixture, serviceclient.Registration, error) {
	f, reg, err := fixtureRegistration(root, principalEnd)
	if err != nil {
		return nil, serviceclient.Registration{}, err
	}
	listener, err := net.Listen("unix", reg.Endpoint.SocketPath)
	if err != nil {
		return nil, serviceclient.Registration{}, err
	}
	f.producer = &http.Server{Handler: http.HandlerFunc(f.control), ReadHeaderTimeout: 3 * time.Second}
	go func() { _ = f.producer.Serve(listener) }()
	return f, reg, nil
}

func fixtureRegistration(root string, principalEnd bool) (*Fixture, serviceclient.Registration, error) {
	f := &Fixture{sessions: make(map[string]*delivery), subscribers: make(map[chan string]bool)}
	tool := domain.ToolHaeryong
	const api = "/api/v1"
	const kind = "json-schema-2020-12"
	contract := []byte(`{"$schema":"https://json-schema.org/draft/2020-12/schema"}`)
	operations := []contracts.Operation{
		{ID: "render-open", Method: "POST", Path: serviceclient.RenderOpenPath, Class: "action", Remote: new(true), Body: "none", Response: "json", PrincipalBound: true, Idempotency: "key-optional"},
		{ID: "render-renew", Method: "POST", Path: serviceclient.RenderRenewPath, Class: "action", Remote: new(true), Body: "none", Response: "json", Idempotency: "natural"},
		{ID: closeOperation, Method: "POST", Path: serviceclient.RenderClosePath, Class: "action", Remote: new(true), Body: "none", Response: "none", Idempotency: "natural"},
		{ID: "fixture-seal", Operation: "fixture-seal", Method: "POST", Path: router.FixtureContextPath, Class: "action", Remote: new(true), Body: "stream", Response: "json", Idempotency: "none", Shape: &contracts.RequestShape{ContentType: "application/octet-stream"}, RequestHeaders: []string{"Content-Type"}},
		{ID: "fixture-proof", Method: "GET", Path: router.FixtureContextProofPath, Class: "read", Remote: new(true), Response: "none", RequestHeaders: []string{"Haeryong-Context-Binding", "If-None-Match"}, ResponseHeaders: []string{"ETag", "Haeryong-Context-Verified"}},
	}
	for _, read := range serviceclient.HaeryongLibraryReads() {
		operations = append(operations, read.Operation())
	}
	if principalEnd {
		operations = append(operations, contracts.Operation{ID: "principal-end", Method: "POST", Path: principalEndPath, Class: "action", Remote: new(false), Body: "none", Response: "none", PrincipalEnd: true, Idempotency: "natural"})
	}
	index := contracts.ManifestContract{Tool: tool, Base: api, Kind: kind}
	for _, op := range operations {
		binding := contracts.ContractOperation{Method: op.Method, Path: op.Path, OperationID: op.ID}
		if op.Shape != nil {
			binding.Requests = map[string]contracts.RequestMedia{"application/octet-stream": {Schema: json.RawMessage(`{"type":"object"}`)}}
		}
		index.Operations = append(index.Operations, binding)
	}
	raw, err := json.Marshal(contracts.Manifest{Schema: "aquarium.operation-manifest/v1", Tool: tool, API: api, Operations: operations,
		Errors: []contracts.ErrorEntry{
			{Code: "RENDER_GONE", HTTPStatus: new(http.StatusGone), Retryable: new(false), ActionClass: contracts.ActionRefresh},
			{Code: "RENDER_UNMAPPED", HTTPStatus: new(http.StatusForbidden), Retryable: new(false), ActionClass: contracts.ActionDenied},
		}})
	if err != nil {
		return nil, serviceclient.Registration{}, err
	}
	f.manifest = raw
	pin := contracts.APIPin{Tool: tool, Base: api, ContractKind: kind, Envelope: string(contracts.ProfileHaeryong),
		ContractDigest: contracts.RawDigest(contract), ManifestDigest: contracts.RawDigest(raw)}
	indexPin, err := serviceclient.ManifestContractDigest(pin.ContractDigest, index)
	if err != nil {
		return nil, serviceclient.Registration{}, err
	}
	f.describe = contracts.Describe{Schema: "aquarium.describe/v1", Tool: tool, ToolVersion: "1.0.0",
		InstanceID: "gul-library-fixture", Manifest: manifestPath,
		API:          []contracts.API{{Base: pin.Base, Digest: pin.ContractDigest, Contract: pin.ContractKind, Envelope: pin.Envelope}},
		Events:       []contracts.EventSource{serviceclient.HaeryongLibraryEvents},
		Capabilities: []string{"search", "annotations", "review", "revisit", "cursor_files", "streamed_files", "renderer"},
	}
	socket := filepath.Join(root, "library.sock")
	return f, serviceclient.Registration{
		Tool: domain.ToolRegistration{ID: tool, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root, Profile: "gul-fixture"},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: pin.ContractDigest}},
		Endpoint: serviceclient.Endpoint{Transport: serviceclient.UDS, SocketPath: socket}, APIPin: pin,
		ContractFiles: contracts.ContractFiles{Format: contracts.ContractSingle, Entrypoint: "schema.json",
			Files: []contracts.ContractFile{{Path: "schema.json", Bytes: contract}}},
		ManifestContract: index, ManifestContractPin: indexPin,
	}, nil
}

func (f *Fixture) Close() error { return f.producer.Close() }

func (f *Fixture) Wire(desktop, tailnet string, first, second [2]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.origins = [2][2]string{first, second}
	f.shells = map[string][2]string{desktop: {first[0], second[0]}, tailnet: {first[1], second[1]}}
}

func (f *Fixture) RotateOrigins() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.current = 1 - f.current
}

func (f *Fixture) Counts() Counts {
	f.mu.Lock()
	defer f.mu.Unlock()
	result := f.counts
	for _, session := range f.sessions {
		if session.active && time.Now().Before(session.lease) {
			result.Active++
		}
	}
	return result
}

func (f *Fixture) Change(event string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if event == "restore" {
		f.hidden = false
		return
	}
	for _, session := range f.sessions {
		session.active = false
		clear(session.contexts)
	}
	f.hidden = event != "drop" && event != "resync.required"
	for sub := range f.subscribers {
		if event == "drop" {
			delete(f.subscribers, sub)
			close(sub)
			continue
		}
		select {
		case sub <- event:
		default:
			delete(f.subscribers, sub)
			close(sub)
		}
	}
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func renderEnvelope(r *http.Request, data any) any {
	requestID := r.Header.Get("Aquarium-Request-Id")
	if requestID == "" {
		requestID = "fixture-request"
	}
	return map[string]any{"data": data, "request_id": requestID}
}

func gone(w http.ResponseWriter) {
	reply(w, http.StatusGone, map[string]any{"error": map[string]any{"code": "RENDER_GONE", "retryable": false}})
}

func (f *Fixture) control(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/aquarium/v1/describe":
		f.mu.Lock()
		desc := f.describe
		for _, origin := range f.origins[f.current] {
			if origin != "" {
				desc.ContentOrigins = append(desc.ContentOrigins, origin)
			}
		}
		f.mu.Unlock()
		reply(w, http.StatusOK, desc)
		return
	case manifestPath:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(f.manifest)
		return
	}
	if r.Header.Get("Aquarium-Passive-Read") == "1" && r.URL.Path == "/api/v1/events" && r.Method == "GET" {
		f.watch(w, r)
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if f.libraryRead(w, r) {
			return
		}
	}
	principal, shell := r.Header.Get(serviceclient.PrincipalRefHeader), r.Header.Get("Aquarium-Shell-Origin")
	if principal == "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Gul-Library-Grant") != "" {
		http.Error(w, "fixture principal required", http.StatusForbidden)
		return
	}
	if r.URL.Path == "/api/v1/events" && r.Method == "GET" {
		f.watch(w, r)
		return
	}
	if r.URL.Path == principalEndPath && r.Method == "POST" {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.counts.Ends++
		for _, delivery := range f.sessions {
			if principal == delivery.principal {
				delivery.active, delivery.closed = false, true
				clear(delivery.contexts)
			}
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	const prefix = "/api/v1/versions/" + VersionID + "/render-sessions"
	if r.URL.Path == prefix && r.Method == "POST" {
		f.open(w, r, principal, shell)
		return
	}
	if r.URL.Path == "/api/v1/versions/"+unmappedVersionID+"/render-sessions" && r.Method == http.MethodPost {
		reply(w, http.StatusForbidden, map[string]any{"error": map[string]any{"code": "RENDER_UNMAPPED", "retryable": false}})
		return
	}
	path := strings.Split(strings.TrimPrefix(r.URL.Path, prefix+"/"), "/")
	if len(path) < 2 || !strings.HasPrefix(r.URL.Path, prefix+"/") {
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delivery := f.sessions[path[0]]
	if delivery == nil || delivery.principal != principal || shell != "" && delivery.shell != shell {
		gone(w)
		return
	}
	if path[1] == "close" && len(path) == 2 && r.Method == "POST" {
		if !delivery.closed {
			f.counts.Closes++
		}
		delivery.active, delivery.closed = false, true
		clear(delivery.contexts)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !delivery.active || !time.Now().Before(delivery.lease) {
		gone(w)
		return
	}
	switch {
	case path[1] == "renew" && len(path) == 2 && r.Method == "POST":
		f.counts.Renews++
		delivery.lease = time.Now().Add(Lease)
		reply(w, http.StatusOK, renderEnvelope(r, map[string]string{"session_id": path[0], "state": "active"}))
	case path[1] == "fixture-contexts" && r.URL.Query().Get("document_id") == DocumentID:
		f.context(w, r, delivery, path[2:])
	default:
		http.NotFound(w, r)
	}
}

func (f *Fixture) open(w http.ResponseWriter, r *http.Request, principal, shell string) {
	f.mu.Lock()
	origin := f.shells[shell][f.current]
	if f.hidden || origin == "" {
		f.mu.Unlock()
		gone(w)
		return
	}
	id, secret := auth.NewSecret(), auth.NewSecret()
	now := time.Now()
	d := &delivery{principal: principal, origin: origin, shell: shell, secret: secret,
		handoffExpires: now.Add(10 * time.Second), lease: now.Add(Lease), active: true, contexts: make(map[string]sealed)}
	f.sessions[id] = d
	f.counts.Opens++
	dto := router.RenderSession{Version: VersionID, RenderOrigin: origin, Session: id,
		LeaseExpires: d.lease, Handoff: router.RenderHandoff{URL: origin + "/__haeryong/handoff", Secret: secret, ExpiresAt: d.handoffExpires}}
	beforeReply := f.BeforeOpenReply
	f.mu.Unlock()
	if beforeReply == nil || beforeReply(r.Context()) {
		// Extra native fields exercise the Gul DTO projection.
		reply(w, http.StatusCreated, renderEnvelope(r, struct {
			router.RenderSession
			ProducerOnly string `json:"producer_only"`
		}{dto, "fixture-internal"}))
	}
}

func (f *Fixture) watch(w http.ResponseWriter, r *http.Request) {
	sub := make(chan string, 8)
	f.mu.Lock()
	f.counts.Watches++
	f.subscribers[sub] = true
	f.mu.Unlock()
	defer func() { f.mu.Lock(); delete(f.subscribers, sub); f.mu.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	controller := http.NewResponseController(w)
	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil || controller.Flush() != nil {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case event, ok := <-sub:
			if !ok {
				return
			}
			var resource any
			switch event {
			case "document.lifecycle_changed":
				resource = map[string]string{"type": "document", "id": DocumentID}
			case "resource.invalidated":
				resource = map[string]string{"type": "version", "id": VersionID}
			}
			data, _ := json.Marshal(map[string]any{"type": event, "resource": resource})
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil || controller.Flush() != nil {
				return
			}
		}
	}
}

func (f *Fixture) context(w http.ResponseWriter, r *http.Request, delivery *delivery, path []string) {
	if r.Method == "POST" && len(path) == 0 {
		page := router.ContextPage{Version: VersionID, Page: r.URL.Query().Get("page_path"), Instance: r.URL.Query().Get("render_instance_id")}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, router.MaxFixtureContext))
		if err != nil || !contracts.LibraryPage(page.Page) || !contracts.LibraryID(page.Instance) {
			http.Error(w, "invalid context", http.StatusBadRequest)
			return
		}
		digest := sha256.Sum256(data)
		ref := auth.NewSecret()
		delivery.contexts[ref] = sealed{page, data, hex.EncodeToString(digest[:])}
		reply(w, http.StatusCreated, map[string]string{"context_ref": ref, "bytes_sha256": hex.EncodeToString(digest[:])})
		return
	}
	if r.Method != "GET" || len(path) != 1 {
		http.NotFound(w, r)
		return
	}
	value, ok := delivery.contexts[path[0]]
	var binding router.ContextPage
	raw, err := base64.RawURLEncoding.DecodeString(r.Header.Get("Haeryong-Context-Binding"))
	tag := `"sha256-` + value.digest + `"`
	if !ok || err != nil || json.Unmarshal(raw, &binding) != nil || binding != value.page || r.Header.Get("If-None-Match") != tag {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	f.counts.Proofs++
	w.Header().Set("ETag", tag)
	w.Header().Set("Haeryong-Context-Verified", "fresh")
	w.WriteHeader(http.StatusNotModified)
}

func artifactURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(u.Path, "/") || !contracts.LibraryPage(strings.TrimPrefix(u.Path, "/")) {
		return nil, false
	}
	return u, true
}

func (f *Fixture) libraryRead(w http.ResponseWriter, r *http.Request) bool {
	doc := map[string]any{"document_id": DocumentID, "project_id": "fixture-project", "title": "Fixture <b>Library</b>", "latest_version_id": VersionID, "lifecycle": "active"}
	version := map[string]any{"document_id": DocumentID, "version_id": VersionID, "sequence": 2, "title_snapshot": doc["title"], "default_page": "index.html"}
	unmapped := map[string]any{"document_id": DocumentID, "version_id": unmappedVersionID, "sequence": 1, "title_snapshot": doc["title"], "default_page": unmappedFile}
	list := func(items ...map[string]any) any {
		return map[string]any{"items": items, "next_cursor": nil}
	}
	var data any
	switch r.URL.Path {
	case "/api/v1/status":
		data = map[string]any{"storage": map[string]any{"state": "ready"}}
	case "/api/v1/capabilities":
		features := map[string]bool{}
		for _, capability := range f.describe.Capabilities {
			features[capability] = true
		}
		data = map[string]any{"api_version": "1.0", "library_id": "fixture-library", "features": features}
	case "/api/v1/projects":
		data = list(map[string]any{"project_id": "fixture-project", "name": "Fixture project"})
	case "/api/v1/documents":
		f.mu.Lock()
		hidden := f.hidden
		f.mu.Unlock()
		data = list()
		if !hidden {
			data = list(doc)
		}
	case "/api/v1/documents/" + DocumentID:
		data = doc
	case "/api/v1/documents/" + DocumentID + "/versions":
		data = list(version, unmapped)
	case "/api/v1/versions/" + VersionID:
		data = version
	case "/api/v1/versions/" + unmappedVersionID:
		data = unmapped
	case "/api/v1/search":
		data = map[string]any{"items": []map[string]any{{"project_id": "fixture-project", "document_id": DocumentID,
			"version_id": VersionID, "kind": "page", "title": doc["title"], "page_path": "index.html", "snippet": "<em>fixture search</em>"}},
			"next_cursor": nil, "total_matches": "1", "index": map[string]any{"state": "complete", "discovery_complete": true}}
	case "/api/v1/versions/" + VersionID + "/annotations":
		data = list(map[string]any{"annotation_id": "fixture-note", "document_id": DocumentID, "body": "<strong>fixture note</strong>"})
	case "/api/v1/versions/" + VersionID + "/review":
		data = map[string]any{"version_id": VersionID, "exists": false, "value": map[string]any{"state": "unreviewed"}}
	case "/api/v1/documents/" + DocumentID + "/revisit":
		data = map[string]any{"document_id": DocumentID, "exists": false, "value": map[string]any{"flag": false}}
	case "/api/v1/versions/" + VersionID + "/files":
		data = list(map[string]any{"path": "index.html", "kind": "file", "byte_size": "18"})
	case "/api/v1/versions/" + VersionID + "/file":
		if r.URL.Query().Get("path") != "index.html" {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader("<p>fixture file</p>"))
		return true
	case "/api/v1/versions/" + unmappedVersionID + "/files":
		data = list(map[string]any{"path": unmappedFile, "kind": "file", "byte_size": fmt.Sprint(len(unmappedText))})
	case "/api/v1/versions/" + unmappedVersionID + "/file":
		if r.URL.Query().Get("path") != unmappedFile {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		http.ServeContent(w, r, "unmapped.txt", time.Time{}, strings.NewReader(unmappedText))
		return true
	default:
		return false
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return true
	}
	reply(w, http.StatusOK, renderEnvelope(r, data))
	return true
}
