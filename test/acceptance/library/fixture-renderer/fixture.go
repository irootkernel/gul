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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

const DocumentID = "10000000-0000-0000-0000-000000000001"
const VersionID = "10000000-0000-0000-0000-000000000002"
const MappedVersionID = "10000000-0000-0000-0000-000000000012"
const DraftID = "10000000-0000-0000-0000-000000000021"
const DraftRejectID = "10000000-0000-0000-0000-000000000014"
const Lease = 20 * time.Second

const unmappedVersionID = "10000000-0000-0000-0000-000000000008"
const unmappedFile = "notes/unmapped.txt"
const unmappedText = "fixture unmapped version\n"
const largeFile = "notes/large.txt"
const markupFile = "notes/<em>자료.txt"
const unavailableFile = "notes/unavailable.txt"

const manifestPath = "/aquarium/v1/operations"
const CloseOperation = "post-versions-id-render-sessions-session_id-close"
const principalEndPath = serviceclient.HaeryongPrincipalEndPath

type Counts struct {
	PanelWrites, ConfigurationCalls, NativeUploadCalls                       int
	NativeAbandons, NativeImportJobReads                                     int
	Opens, Renews, Closes, Ends, Handoffs, Proofs, Watches, Active           int
	Business, PassiveReads, NoteWrites, PositionWrites, ConsoleInvalidations int
	FileReads, ScrollWrites                                                  int
	SharedCookie, ProtectedIntact                                            bool
}

type delivery struct {
	principal, origin, shell, token, tokenHash string
	version                                    string
	lease                                      time.Time
	active, closed                             bool
	contexts                                   map[string]sealed
}

type sealed struct {
	page   router.ContextPage
	digest string
}

type Fixture struct {
	mu          sync.Mutex
	tokens      map[string]*delivery
	sessions    map[string]*delivery
	subscribers map[chan string]bool
	counts      Counts
	hidden      bool
	current     int
	shells      map[string][2]string
	origins     [2][2]string
	mapped      [2]string
	mappedLocal bool
	manifest    []byte
	describe    contracts.Describe
	producer    *http.Server

	// BeforeOpenReply allows the native integration tests to stop a confirmed
	// producer reply behind the end barrier or simulate a lost response.
	BeforeOpenReply    func(context.Context) bool
	afterContextPrefix func(context.Context)
	failFirstEnd       bool
	eventHead          uint64
	console            consoleState
	panel              libraryPanelState
}

func StartProducer(root string, principalEnd bool) (*Fixture, serviceclient.Registration, error) {
	f, reg, err := fixtureRegistration(root, principalEnd)
	if err != nil {
		return nil, serviceclient.Registration{}, err
	}
	if err := os.MkdirAll(filepath.Dir(reg.Endpoint.SocketPath), 0700); err != nil {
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
	f := &Fixture{sessions: make(map[string]*delivery), tokens: make(map[string]*delivery), subscribers: make(map[chan string]bool)}
	tool := domain.ToolHaeryong
	pin := contracts.HaeryongAPIPin()
	index, err := contracts.HaeryongContract()
	if err != nil {
		return nil, serviceclient.Registration{}, err
	}
	f.manifest = contracts.HaeryongManifestBytes()
	if !principalEnd {
		legacy, err := contracts.ReadManifest(f.manifest, index)
		if err != nil {
			return nil, serviceclient.Registration{}, err
		}
		for i, op := range legacy.Operations {
			if op.PrincipalEnd {
				legacy.Operations = append(legacy.Operations[:i], legacy.Operations[i+1:]...)
				break
			}
		}
		f.manifest, err = json.Marshal(legacy)
		if err != nil {
			return nil, serviceclient.Registration{}, err
		}
		pin.ManifestDigest = contracts.RawDigest(f.manifest)
	}
	indexPin, err := serviceclient.ManifestContractDigest(pin.ContractDigest, index)
	if err != nil {
		return nil, serviceclient.Registration{}, err
	}
	f.describe = contracts.Describe{Schema: "aquarium.describe/v1", Tool: tool, ToolVersion: "1.0.0",
		InstanceID: "gul-library-fixture", Manifest: manifestPath,
		API:          []contracts.API{{Base: pin.Base, Digest: pin.ContractDigest, Contract: pin.ContractKind, Envelope: pin.Envelope}},
		Events:       []contracts.EventSource{serviceclient.HaeryongLibraryEvents},
		Capabilities: []string{"features.search", "features.annotations", "features.drafts", "features.review", "features.revisit", "features.cursor_files", "features.streamed_files", "features.renderer", "features.references", "features.backlinks", "features.lifecycle", "features.purge", "features.resumable_uploads", "features.atomic_import"},
	}
	socket, err := serviceclient.HaeryongSocketPath(root)
	if err != nil {
		return nil, serviceclient.Registration{}, err
	}
	return f, serviceclient.Registration{
		Tool: domain.ToolRegistration{ID: tool, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root, Profile: "gul-fixture"},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: pin.ContractDigest}},
		Endpoint: serviceclient.Endpoint{Transport: serviceclient.UDS, SocketPath: socket}, APIPin: pin,
		ContractFiles:    contracts.HaeryongFiles(),
		ManifestContract: index, ManifestContractPin: indexPin,
	}, nil
}

func (f *Fixture) FailFirstPrincipalEnd() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failFirstEnd = true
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

func (f *Fixture) MapVersion(origins [2]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mapped = origins
}

func (f *Fixture) Counts() Counts {
	f.mu.Lock()
	defer f.mu.Unlock()
	result := f.counts
	if note := f.console.notes[protectedNoteID]; note != nil {
		result.ProtectedIntact = note["revision"] == 1 && note["body"] == fixturePrivate &&
			note["context_ref"] == "10000000-0000-0000-0000-000000000009" && note["body_ref"] != nil
	}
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

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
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
	reply(w, http.StatusGone, map[string]any{"request_id": "fixture", "error": map[string]any{"code": "TARGET_GONE", "retryable": false, "message": "target gone", "details": map[string]any{}}})
}

func (f *Fixture) control(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/aquarium/v1/describe":
		f.mu.Lock()
		desc := f.describe
		local, remote := f.origins[f.current][0], f.origins[f.current][1]
		localOrigins := []string{}
		remoteBindings, upstreamBindings := []map[string]string{}, []map[string]string{}
		desc.ContentOrigins = []string{}
		if local != "" {
			desc.ContentOrigins = append(desc.ContentOrigins, local)
			localOrigins = append(localOrigins, local)
		}
		if local != "" && remote != "" {
			if !slices.Contains(desc.ContentOrigins, remote) {
				desc.ContentOrigins = append(desc.ContentOrigins, remote)
			}
			remoteBindings = append(remoteBindings, map[string]string{"version_id": VersionID, "origin": remote})
			upstreamBindings = append(upstreamBindings, map[string]string{"version_id": VersionID, "origin": local})
		}
		if f.mapped[0] != "" && f.mapped[1] != "" {
			for _, origin := range f.mapped {
				if origin != "" && !slices.Contains(desc.ContentOrigins, origin) {
					desc.ContentOrigins = append(desc.ContentOrigins, origin)
				}
			}
			remoteBindings = append(remoteBindings, map[string]string{"version_id": MappedVersionID, "origin": f.mapped[1]})
			upstreamBindings = append(upstreamBindings, map[string]string{"version_id": MappedVersionID, "origin": f.mapped[0]})
			if f.mappedLocal {
				localOrigins = append(localOrigins, f.mapped[0])
			}
		}
		bindings := map[string]any{"local": localOrigins, "remote": remoteBindings, "upstream": upstreamBindings}
		slices.Sort(desc.ContentOrigins)
		desc.OriginBindings, _ = json.Marshal(bindings)
		f.mu.Unlock()
		reply(w, http.StatusOK, desc)
		return
	case manifestPath:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(f.manifest)
		return
	}
	f.mu.Lock()
	f.counts.Business++
	if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/file") {
		f.counts.FileReads++
	}
	if r.Method == http.MethodGet && r.Header.Get("Aquarium-Passive-Read") == "1" {
		f.counts.PassiveReads++
	}
	f.mu.Unlock()
	if r.Header.Get("Aquarium-Passive-Read") == "1" && r.URL.Path == "/api/v1/events" && r.Method == "GET" {
		f.watch(w, r)
		return
	}
	if f.panelControl(w, r) || f.consoleControl(w, r) {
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
	if r.URL.Path == "/api/v1/contexts" || strings.HasPrefix(r.URL.Path, "/api/v1/contexts/") {
		f.context(w, r, principal)
		return
	}
	if r.URL.Path == principalEndPath && r.Method == "POST" {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.counts.Ends++
		if f.failFirstEnd && f.counts.Ends == 1 {
			http.Error(w, "fixture retry", http.StatusServiceUnavailable)
			return
		}
		for _, delivery := range f.sessions {
			if principal == delivery.principal {
				delivery.active, delivery.closed = false, true
				clear(delivery.contexts)
			}
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	version := VersionID
	isDraft := false
	switch {
	case strings.HasPrefix(r.URL.Path, "/api/v1/versions/"+MappedVersionID+"/"):
		version = MappedVersionID
	case strings.HasPrefix(r.URL.Path, "/api/v1/drafts/"+DraftID+"/render-sessions"):
		version = DraftID
		isDraft = true
	case strings.HasPrefix(r.URL.Path, "/api/v1/drafts/"+DraftRejectID+"/render-sessions"):
		version = DraftRejectID
		isDraft = true
	}
	prefix := "/api/v1/versions/" + version + "/render-sessions"
	if isDraft {
		prefix = "/api/v1/drafts/" + version + "/render-sessions"
	}
	if r.URL.Path == prefix && r.Method == "POST" {
		f.openTarget(w, r, principal, shell, version, isDraft)
		return
	}
	if r.URL.Path == "/api/v1/versions/"+unmappedVersionID+"/render-sessions" && r.Method == http.MethodPost {
		reply(w, http.StatusForbidden, map[string]any{"request_id": "fixture", "error": map[string]any{"code": "FORBIDDEN", "retryable": false, "message": "forbidden", "details": map[string]any{}}})
		return
	}
	path := strings.Split(strings.TrimPrefix(r.URL.Path, prefix+"/"), "/")
	if len(path) < 1 || !strings.HasPrefix(r.URL.Path, prefix+"/") {
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delivery := f.sessions[path[0]]
	if delivery == nil || delivery.version != version || delivery.principal != principal || shell != "" && delivery.shell != shell {
		gone(w)
		return
	}
	if (len(path) == 2 && path[1] == "close" && r.Method == "POST") || (isDraft && len(path) == 1 && r.Method == http.MethodDelete) {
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
	case len(path) == 2 && path[1] == "renew" && r.Method == "POST":
		f.counts.Renews++
		delivery.lease = time.Now().Add(Lease)
		reply(w, http.StatusOK, renderEnvelope(r, map[string]any{"session_id": path[0], "state": "active", "lease_expires_at": delivery.lease}))
	default:
		http.NotFound(w, r)
	}
}

func (f *Fixture) openTarget(w http.ResponseWriter, r *http.Request, principal, shell, version string, isDraft bool) {
	f.mu.Lock()
	origin := f.shells[shell][f.current]
	if version == MappedVersionID {
		switch r.Header.Get("Aquarium-Origin") {
		case "remote":
			if f.mapped[1] == "" {
				origin = ""
			} else {
				f.mappedLocal = true
				for sub := range f.subscribers {
					select {
					case sub <- "renderer_origin_binding":
					default:
					}
				}
			}
		case "local":
			if !f.mappedLocal || f.mapped[0] == "" {
				origin = ""
			}
		}
	}
	if f.hidden || origin == "" {
		f.mu.Unlock()
		gone(w)
		return
	}
	id, token := auth.NewSecret(), sha256Hex(auth.NewSecret())
	now := time.Now()
	d := &delivery{principal: principal, origin: origin, shell: shell, token: token, tokenHash: sha256Hex(token), version: version,
		lease: now.Add(Lease), active: true, contexts: make(map[string]sealed)}
	f.sessions[id] = d
	f.tokens[d.tokenHash] = d
	f.counts.Opens++
	contentBase := "/r/" + token + "/"
	if isDraft {
		contentBase = "/rd/" + token + "/"
	}
	entryURL := contentBase + "index.html"
	dto := router.RenderSession{
		Session: id, Delivery: "single_port_opaque_sandbox",
		ContentBaseURL: contentBase, EntryURL: entryURL,
		SessionProof: sha256Hex("haeryong.viewer.session.v1:" + token),
		LeaseExpires: d.lease,
	}
	if isDraft {
		dto.Draft = version
	} else {
		dto.Version = version
	}
	beforeReply := f.BeforeOpenReply
	f.mu.Unlock()
	if beforeReply == nil || beforeReply(r.Context()) {
		// Extra native fields exercise the Gul DTO projection.
		reply(w, http.StatusCreated, renderEnvelope(r, struct {
			router.RenderSession
			ExpiresAt    time.Time `json:"expires_at"`
			ProducerOnly string    `json:"producer_only"`
		}{dto, d.lease, "fixture-internal"}))
	}
}

func (f *Fixture) watch(w http.ResponseWriter, r *http.Request) {
	sub := make(chan string, 8)
	f.mu.Lock()
	f.counts.Watches++
	if r.Header.Get(serviceclient.PrincipalRefHeader) != "" {
		f.mu.Unlock()
		http.Error(w, "viewer principal on shared stream", http.StatusForbidden)
		return
	}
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
			case "renderer_origin_binding":
				event = "resource.invalidated"
				resource = map[string]string{"type": "renderer_origin_binding", "id": MappedVersionID}
			}
			f.mu.Lock()
			f.eventHead++
			head := fmt.Sprint(f.eventHead)
			f.mu.Unlock()
			cursor := "fixture-epoch:" + head
			payload := map[string]any{"type": event, "resource": resource, "private_path": "/Volumes/PRIVATE_K2_EVENT"}
			if event == "resync.required" {
				payload["stream_epoch"], payload["head"], payload["resume_cursor"] = "fixture-epoch", head, cursor
			}
			data, _ := json.Marshal(payload)
			if _, err := fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", cursor, event, data); err != nil || controller.Flush() != nil {
				return
			}
		}
	}
}

// PauseContextAfterPrefix lets the host test hold a slow producer reader.
func (f *Fixture) PauseContextAfterPrefix(pause func(context.Context)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.afterContextPrefix = pause
}

func (f *Fixture) context(w http.ResponseWriter, r *http.Request, principal string) {
	if r.Method == http.MethodPost {
		page := router.ContextPage{Version: r.URL.Query().Get("version_id"), Page: r.URL.Query().Get("page_path"), Instance: r.URL.Query().Get("render_instance_id")}
		if r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("Idempotency-Key") == "" || r.URL.Query().Get("input") != "direct" ||
			page.Version != VersionID || !contracts.LibraryPage(page.Page) || !contracts.LibraryID(page.Instance) {
			http.Error(w, "invalid context", http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		pause := f.afterContextPrefix
		f.mu.Unlock()
		sum := sha256.New()
		if _, err := io.CopyN(sum, r.Body, 1); err != nil {
			http.Error(w, "invalid context", http.StatusBadRequest)
			return
		}
		if pause != nil {
			pause(r.Context())
		}
		if _, err := io.Copy(sum, r.Body); err != nil {
			http.Error(w, "invalid context", http.StatusBadRequest)
			return
		}
		digest := hex.EncodeToString(sum.Sum(nil))
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, delivery := range f.sessions {
			if delivery.principal != principal || !delivery.active || !time.Now().Before(delivery.lease) {
				continue
			}
			ref := auth.NewSecret()
			delivery.contexts[ref] = sealed{page, digest}
			reply(w, http.StatusCreated, renderEnvelope(r, map[string]string{"context_ref": ref, "bytes_sha256": digest}))
			return
		}
		gone(w)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodGet {
		ref := strings.TrimPrefix(r.URL.Path, "/api/v1/contexts/")
		for _, delivery := range f.sessions {
			value, ok := delivery.contexts[ref]
			if !ok || !delivery.active || !time.Now().Before(delivery.lease) || delivery.principal != principal {
				continue
			}
			var binding router.ContextPage
			raw, err := base64.RawURLEncoding.DecodeString(r.Header.Get("Haeryong-Context-Binding"))
			tag := `"sha256-` + value.digest + `"`
			if err != nil || json.Unmarshal(raw, &binding) != nil || binding != value.page || r.Header.Get("If-None-Match") != tag {
				break
			}
			f.counts.Proofs++
			w.Header().Set("ETag", tag)
			w.Header().Set("Haeryong-Context-Verified", "fresh")
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	reply(w, http.StatusPreconditionFailed, map[string]any{"request_id": "fixture", "data": nil,
		"error": map[string]any{"code": "PRECONDITION_FAILED", "retryable": false, "message": "precondition failed", "details": map[string]any{}}})
}

func artifactURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(u.Path, "/") || !contracts.LibraryPage(strings.TrimPrefix(u.Path, "/")) {
		return nil, false
	}
	return u, true
}

func (f *Fixture) libraryRead(w http.ResponseWriter, r *http.Request) bool {
	f.mu.Lock()
	lifecycle, revision := f.panel.document()
	f.mu.Unlock()
	doc := map[string]any{"document_id": DocumentID, "project_id": projectID, "title": "Fixture <b>Library</b>", "latest_version_id": VersionID, "lifecycle": lifecycle, "review_state": "unreviewed", "revisit": false,
		"revision": revision, "updated_at": fixtureTime, "versions_url": "/api/v1/documents/" + DocumentID + "/versions", "etag": fmt.Sprintf("\"doc-%d\"", revision)}
	version := map[string]any{"document_id": DocumentID, "version_id": VersionID, "sequence": "2", "title_snapshot": doc["title"], "default_page": "index.html", "viewer_profile": "html_js_v1", "source_basis": "unverified", "payload_sha256": strings.Repeat("a", 64), "manifest_sha256": strings.Repeat("b", 64)}
	unmapped := map[string]any{"document_id": DocumentID, "version_id": unmappedVersionID, "sequence": "1", "title_snapshot": doc["title"], "default_page": unmappedFile, "viewer_profile": "html_js_v1", "source_basis": "unverified", "payload_sha256": strings.Repeat("a", 64), "manifest_sha256": strings.Repeat("b", 64)}
	list := func(items ...map[string]any) any {
		return map[string]any{"items": items, "next_cursor": nil}
	}
	var data any
	switch r.URL.Path {
	case "/api/v1/status":
		f.mu.Lock()
		state := "ready"
		if f.console.busy {
			state = "busy"
		}
		f.mu.Unlock()
		data = map[string]any{"storage": map[string]any{"state": state}}
	case "/api/v1/capabilities":
		features := map[string]bool{}
		for _, capability := range f.describe.Capabilities {
			features[strings.TrimPrefix(capability, "features.")] = true
		}
		data = map[string]any{"api_version": "1.0", "library_id": "fixture-library", "runtime_generation": "fixture-generation", "stream_epoch": "fixture-epoch", "features": features, "private_path": "/Users/PRIVATE_K2_SNAPSHOT"}
	case "/api/v1/projects":
		data = list(map[string]any{"project_id": projectID, "name": "Fixture project"})
	case "/api/v1/documents":
		f.mu.Lock()
		hidden := f.hidden
		f.mu.Unlock()
		data = list()
		if !hidden {
			data = list(doc)
		}
	case "/api/v1/documents/" + DocumentID:
		if lifecycle == "trash" {
			consoleFixtureError(w, http.StatusNotFound, "NOT_FOUND", "document")
			return true
		}
		data = doc
	case "/api/v1/documents/" + DocumentID + "/versions":
		data = list(version, unmapped)
	case "/api/v1/versions/" + VersionID:
		data = version
	case "/api/v1/versions/" + MappedVersionID:
		version["version_id"] = MappedVersionID
		data = version
	case "/api/v1/versions/" + unmappedVersionID:
		data = unmapped
	case "/api/v1/search":
		data = map[string]any{"items": []map[string]any{{"project_id": projectID, "document_id": DocumentID,
			"version_id": VersionID, "kind": "page", "title": doc["title"], "page_path": "index.html", "snippet": "<em>fixture search</em>"}},
			"next_cursor": nil, "total_matches": "1", "index": map[string]any{"state": "complete", "discovery_complete": true}}
	case "/api/v1/versions/" + VersionID + "/annotations":
		data = list(map[string]any{"annotation_id": "fixture-note", "document_id": DocumentID, "body": "<strong>fixture note</strong>"})
	case "/api/v1/versions/" + VersionID + "/review":
		data = map[string]any{"version_id": VersionID, "exists": false, "value": map[string]any{"state": "unreviewed", "reviewed_at": nil}, "revision": nil, "etag": nil, "required_precondition": "if_none_match_star"}
	case "/api/v1/documents/" + DocumentID + "/revisit":
		data = map[string]any{"document_id": DocumentID, "exists": false, "value": map[string]any{"flag": false}, "revision": nil, "etag": nil, "required_precondition": "if_none_match_star"}
	case "/api/v1/versions/" + VersionID + "/files", "/api/v1/versions/" + MappedVersionID + "/files":
		data = list(nativeFixtureFile("index.html", fixtureDownload), nativeFixtureFile("card.svg", fixtureDownload))
	case "/api/v1/versions/" + VersionID + "/file":
		if r.URL.Query().Get("path") != "index.html" {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		w.Header().Set("ETag", nativeFixtureFile("index.html", fixtureDownload)["etag"].(string))
		http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(fixtureDownload))
		return true
	case "/api/v1/versions/" + unmappedVersionID + "/files":
		data = list(map[string]any{"path": unmappedFile, "kind": "file", "byte_size": fmt.Sprint(len(unmappedText))},
			map[string]any{"path": largeFile, "kind": "file", "byte_size": fmt.Sprint(17 * 1024 * 1024)},
			map[string]any{"path": markupFile, "kind": "file", "byte_size": fmt.Sprint(len(unmappedText))},
			map[string]any{"path": unavailableFile, "kind": "file", "byte_size": "12"})
	case "/api/v1/versions/" + unmappedVersionID + "/file":
		switch r.URL.Query().Get("path") {
		case unmappedFile, markupFile:
			w.Header().Set("ETag", fmt.Sprintf(`"sha256-%x"`, sha256.Sum256([]byte(unmappedText))))
			http.ServeContent(w, r, "unmapped.txt", time.Time{}, strings.NewReader(unmappedText))
		case largeFile:
			http.ServeContent(w, r, "large.txt", time.Time{}, strings.NewReader(strings.Repeat("A", 17*1024*1024)))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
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
