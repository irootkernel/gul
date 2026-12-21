package serviceclient

import (
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const haeryongCapabilities = "library-capabilities"
const haeryongEventsPath = "/api/v1/events"

// LostOpenLease is the K2 render lease used when no absolute expiry is available.
const LostOpenLease = 30 * time.Minute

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
	{ID: "library-documents", Path: "/api/v1/documents", Query: strings.Fields("document_purpose project_id lifecycle cursor revisit review context_ref")},
	{ID: "library-document", Path: "/api/v1/documents/{id}"},
	{ID: "library-versions", Path: "/api/v1/documents/{id}/versions", Query: []string{"cursor"}},
	{ID: "library-version", Path: "/api/v1/versions/{id}"},
	{ID: "library-files", Path: "/api/v1/versions/{id}/files", Requires: "features.cursor_files", Query: []string{"cursor"}},
	{ID: "library-search", Path: "/api/v1/search", Requires: "features.search", Query: strings.Fields("q project_id lifecycle versions kind cursor limit document_purpose")},
	{ID: "library-annotations", Path: "/api/v1/versions/{id}/annotations", Requires: "features.annotations", Query: []string{"cursor"}},
	{ID: "library-review", Path: "/api/v1/versions/{id}/review", Requires: "features.review"},
	{ID: "library-revisit", Path: "/api/v1/documents/{id}/revisit", Requires: "features.revisit"},
	{ID: "library-file", Path: "/api/v1/versions/{id}/file", Requires: "features.streamed_files", Query: []string{"path"}, File: true},
	{ID: "get-drafts", Path: "/api/v1/drafts", Requires: "features.drafts", Query: strings.Fields("project_id cursor scan_job_id")},
	{ID: "get-drafts-id", Path: "/api/v1/drafts/{id}", Requires: "features.drafts"},
	{ID: "get-drafts-id-files", Path: "/api/v1/drafts/{id}/files", Requires: "features.drafts", Query: strings.Fields("revision cursor")},
	{ID: "get-drafts-id-file", Path: "/api/v1/drafts/{id}/file", Requires: "features.drafts", Query: strings.Fields("revision path"), File: true},
	{ID: "get-drafts-id-history", Path: "/api/v1/drafts/{id}/history", Requires: "features.drafts", Query: []string{"cursor"}},
	{ID: "get-jobs", Path: "/api/v1/jobs", Query: []string{"context_ref"}},
	{ID: "get-jobs-id", Path: "/api/v1/jobs/{id}"},
	{ID: "operation-outcome", Path: "/api/v1/operations/{operation_id}"},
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
	return validLibraryParams(params) && validLibraryQuery(read, values)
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
		op.RequestHeaders = []string{"Range", "If-Range", "If-Match", "If-None-Match"}
		op.ResponseHeaders = []string{"ETag", "Content-Range", "Accept-Ranges", "Last-Modified"}
	}
	return op
}

func validLibraryParams(params map[string]string) bool {
	for _, id := range params {
		if !contracts.LibraryID(id) {
			return false
		}
	}
	return true
}

func validLibraryQuery(read HaeryongLibraryRead, query url.Values) bool {
	for field, values := range query {
		if !slices.Contains(read.Query, field) || len(values) != 1 {
			return false
		}
		if field == "revision" {
			rev, err := strconv.ParseInt(values[0], 10, 64)
			if err != nil || rev < 1 || strconv.FormatInt(rev, 10) != values[0] {
				return false
			}
		}
		if field == "context_ref" && !contracts.ValidPublicContextRef(values[0]) {
			return false
		}
	}
	if read.ID == "get-drafts-id-files" || read.ID == "get-drafts-id-file" {
		if !query.Has("revision") {
			return false
		}
	}
	return !read.File || contracts.LibraryPage(query.Get("path"))
}

const HaeryongPrincipalEndPath = "/api/v1/render-delivery/principal-end"

var ErrSocketPathLength = errors.New("Haeryong cockpit socket path exceeds 103 bytes")

// HaeryongSocketPath is shared by registration and connection. Validate the
// physical path passed to the kernel, including the cockpit directory suffix.
func HaeryongSocketPath(profile string) (string, error) {
	if !filepath.IsAbs(profile) {
		return "", ErrUnavailable
	}
	physical, err := filepath.EvalSymlinks(profile)
	if err != nil {
		return "", errors.Join(ErrUnavailable, err)
	}
	socket := filepath.Join(physical, "cockpit", "api.sock")
	if len(socket) > 103 {
		return "", ErrSocketPathLength
	}
	return socket, nil
}

var haeryongIndexPin = sync.OnceValues(func() (string, error) {
	index, err := contracts.HaeryongContract()
	if err != nil {
		return "", err
	}
	return ManifestContractDigest(contracts.HaeryongSchemaPin, index)
})

func HaeryongK2Registration(tool domain.ToolRegistration) (Registration, error) {
	if tool.ID != domain.ToolHaeryong || tool.Pin.Value != contracts.HaeryongSchemaPin {
		return Registration{}, contracts.ErrIncompatible
	}
	socket, err := HaeryongSocketPath(tool.Locator.Path)
	if err != nil {
		return Registration{}, err
	}
	index, err := contracts.HaeryongContract()
	if err != nil {
		return Registration{}, err
	}
	indexPin, err := haeryongIndexPin()
	if err != nil {
		return Registration{}, err
	}
	return Registration{
		Tool: tool, Endpoint: Endpoint{Transport: UDS, SocketPath: socket},
		APIPin: contracts.HaeryongAPIPin(), ContractFiles: contracts.HaeryongFiles(),
		ManifestContract: index, ManifestContractPin: indexPin,
	}, nil
}
