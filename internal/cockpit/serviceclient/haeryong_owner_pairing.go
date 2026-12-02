package serviceclient

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const HaeryongOwnerPairingSource = "fd7823b521b3e685c5e8799fd82bf606595e51a0"

const haeryongCapabilities = "library-capabilities"
const haeryongEventsPath = "/api/v1/events"

var HaeryongLibraryEvents = contracts.EventSource{
	Mode: "sse", Scope: "tool", Path: haeryongEventsPath, ResyncEvent: "resync.required",
}

// HaeryongLibraryRead binds a Gul operation ID to its reviewed native read.
type HaeryongLibraryRead struct {
	ID, Method, Path, Requires string
	Query                      []string
	File                       bool
}

var haeryongLibraryReads = []HaeryongLibraryRead{
	{ID: "library-status", Path: "/api/v1/status"},
	{ID: haeryongCapabilities, Path: "/api/v1/capabilities"},
	{ID: "library-projects", Path: "/api/v1/projects", Query: []string{"cursor"}},
	{ID: "library-projects-head", Method: http.MethodHead, Path: "/api/v1/projects"},
	{ID: "library-documents", Path: "/api/v1/documents", Query: strings.Fields("document_purpose project_id lifecycle cursor revisit review")},
	{ID: "library-document", Path: "/api/v1/documents/{id}"},
	{ID: "library-versions", Path: "/api/v1/documents/{id}/versions", Query: []string{"cursor"}},
	{ID: "library-version", Path: "/api/v1/versions/{id}"},
	{ID: "library-files", Path: "/api/v1/versions/{id}/files", Requires: "cursor_files", Query: []string{"cursor"}},
	{ID: "library-search", Path: "/api/v1/search", Requires: "search", Query: strings.Fields("q project_id lifecycle versions kind cursor limit document_purpose")},
	{ID: "library-annotations", Path: "/api/v1/versions/{id}/annotations", Requires: "annotations", Query: []string{"cursor"}},
	{ID: "library-review", Path: "/api/v1/versions/{id}/review", Requires: "review"},
	{ID: "library-revisit", Path: "/api/v1/documents/{id}/revisit", Requires: "revisit"},
	{ID: "library-file", Path: "/api/v1/versions/{id}/file", Requires: "streamed_files", Query: []string{"path"}, File: true},
}

func HaeryongLibraryReads() []HaeryongLibraryRead {
	reads := slices.Clone(haeryongLibraryReads)
	for i := range reads {
		reads[i].Query = slices.Clone(reads[i].Query)
	}
	return reads
}

func HaeryongLibraryReadByID(id string) (HaeryongLibraryRead, bool) {
	for _, read := range haeryongLibraryReads {
		if read.ID == id {
			read.Query = slices.Clone(read.Query)
			return read, true
		}
	}
	return HaeryongLibraryRead{}, false
}

func (read HaeryongLibraryRead) ValidArguments(params, query map[string]string) bool {
	if _, err := routePath(read.Path, params); err != nil {
		return false
	}
	values := make(url.Values, len(query))
	for key, value := range query {
		values.Set(key, value)
	}
	return validOwnerPairingParams(params) && validOwnerPairingQuery(read, values)
}

func (read HaeryongLibraryRead) Operation() contracts.Operation {
	op := contracts.Operation{ID: read.ID, Method: read.Method, Path: read.Path, Class: "read",
		Body: "none", Response: "json", Requires: read.Requires, Remote: new(true)}
	if op.Method == "" {
		op.Method = http.MethodGet
	}
	if op.Method == http.MethodHead {
		op.Response = "none"
	}
	if read.File {
		op.Response = "stream"
		op.RequestHeaders = []string{"Range", "If-Range"}
		op.ResponseHeaders = []string{"ETag", "Content-Range", "Accept-Ranges", "Last-Modified"}
	}
	return op
}

// HaeryongOwnerBinding is supplied only by the host's Mac-local configuration.
type HaeryongOwnerBinding struct {
	Profile, Origin, LibraryID, CredentialFile, TokenFingerprint string
}

func (b HaeryongOwnerBinding) Connect(ctx context.Context, tool domain.ToolRegistration) (_ *Client, failure error) {
	if !tool.Enabled || tool.ID != domain.ToolHaeryong || tool.Locator.Profile != b.Profile || tool.Validate() != nil {
		return nil, ErrUnavailable
	}
	fingerprint, err := hex.DecodeString(strings.TrimPrefix(b.TokenFingerprint, "sha256:"))
	if err != nil || len(fingerprint) != sha256.Size || !filepath.IsAbs(b.CredentialFile) || !contracts.LibraryID(b.LibraryID) {
		return nil, ErrCredential
	}
	credential := CredentialBinding{Tool: tool.ID, Origin: b.Origin, Kind: OwnerPairing,
		Path: b.CredentialFile, DescribePath: "/api/v1/capabilities",
		AllowedOperationClasses: []string{"read"}, AllowedEventPaths: []string{haeryongEventsPath},
		VerifyToken: func(token []byte) bool {
			sum := sha256.Sum256(token)
			return subtle.ConstantTimeCompare(sum[:], fingerprint) == 1
		},
	}
	for _, read := range haeryongLibraryReads {
		credential.AllowedOperationIDs = append(credential.AllowedOperationIDs, read.ID)
	}
	c, err := clientForEndpoint(tool.ID, Endpoint{Transport: LoopbackCredential, Origin: b.Origin, Credential: &credential})
	if err != nil {
		return nil, err
	}
	defer func() {
		if failure != nil {
			c.CloseIdleConnections()
		}
	}()
	data, _, err := c.control(ctx, credential.DescribePath, nil)
	if err != nil {
		return nil, err
	}
	var caps struct {
		Data struct {
			API      string          `json:"api_version"`
			Library  string          `json:"library_id"`
			Features map[string]bool `json:"features"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &caps) != nil || caps.Data.API != "1.0" ||
		caps.Data.Library != b.LibraryID || caps.Data.Features == nil {
		return nil, fmt.Errorf("%w: Haeryong Library identity or API version", contracts.ErrIncompatible)
	}
	for feature, enabled := range caps.Data.Features {
		if enabled {
			c.capabilities = append(c.capabilities, feature)
		}
	}
	slices.Sort(c.capabilities)
	c.describe.Capabilities = c.capabilities
	c.describe.InstanceID = caps.Data.Library
	c.errorProfile = contracts.ProfileHaeryong
	c.operations = make(map[string]contracts.Operation, len(haeryongLibraryReads))
	for _, read := range haeryongLibraryReads {
		c.operations[read.ID] = read.Operation()
	}
	if err := c.bindEvents([]contracts.EventSource{HaeryongLibraryEvents}, nil); err != nil {
		return nil, err
	}
	return c, nil
}

// ownerPairingHeaders is the final gate before credential file access. Only
// fixed discovery, registered operation reads and the exact SSE path qualify.
func (c *Client) ownerPairingHeaders(req *http.Request, op contracts.Operation, params map[string]string, upload *uploadBody) error {
	if upload != nil || req.Method != http.MethodGet && req.Method != http.MethodHead {
		return ErrCredential
	}
	path := req.URL.EscapedPath()
	query := req.URL.Query()
	if op.ID == "" {
		if req.Method != http.MethodGet || len(query) != 0 ||
			(path != "/api/v1/capabilities" || req.Header.Get("Accept") != "application/json") &&
				(path != haeryongEventsPath || req.Header.Get("Accept") != "text/event-stream") {
			return ErrCredential
		}
	} else {
		read, ok := HaeryongLibraryReadByID(op.ID)
		expected := read.Operation()
		expectedPath, err := routePath(expected.Path, params)
		if !ok || err != nil || op.Class != "read" || op.Cost != "" || len(op.Effects) != 0 ||
			op.Body != "none" || op.Blocking || op.PrincipalBound || op.PrincipalEnd || op.Confirm != nil || len(op.Preconditions) != 0 ||
			req.Method != expected.Method || op.Path != expected.Path || path != expectedPath ||
			!validOwnerPairingParams(params) || !validOwnerPairingQuery(read, query) {
			return ErrCredential
		}
	}
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	for field := range req.Header {
		if strings.EqualFold(field, "Haeryong-Passive-Read") || strings.EqualFold(field, "Authorization") {
			delete(req.Header, field)
		}
	}
	req.Header.Set("Haeryong-Passive-Read", "1")
	return nil
}

func validOwnerPairingParams(params map[string]string) bool {
	for _, id := range params {
		if !contracts.LibraryID(id) {
			return false
		}
	}
	return true
}

func validOwnerPairingQuery(read HaeryongLibraryRead, query url.Values) bool {
	for field, values := range query {
		if !slices.Contains(read.Query, field) || len(values) != 1 {
			return false
		}
	}
	return !read.File || contracts.LibraryPage(query.Get("path"))
}
