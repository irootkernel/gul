package router

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

var haepariJobState = regexp.MustCompile(`^[a-z_]{1,32}$`)

// haepariQueries lists the reviewed query fields of each Haepari v0.1.2
// observer read. active and attribution are gated server-side on the
// observer-reads/v1 capability before page-token binding.
var haepariQueries = map[string][]string{
	"resources.list": {"limit", "cursor"},
	"jobs.list":      {"limit", "cursor", "resource", "state", "active", "attribution"},
	"inspect":        {"attribution"},
	"locks.list":     {"limit", "cursor", "lock", "active", "attribution"},
	"events":         {"after", "limit"},
}

// HaepariObserverPolicies are the reviewed Gul-side bindings of the Haepari
// v0.1.2 observer reads. changes.wait is bound only for the declared Watch
// wait; Invoke refuses it as a blocking operation.
func HaepariObserverPolicies() map[string]Policy {
	policies := make(map[string]Policy, len(contracts.HaepariObserverReads)+1)
	for _, id := range contracts.HaepariObserverReads {
		policies[id] = Policy{RemoteClass: "read", QueryFields: slices.Clone(haepariQueries[id]),
			ResponseSchemas: []string{"haepari.envelope/v1"}, NativeOperation: id}
	}
	policies[contracts.HaepariChangesEvent.Operation] = Policy{RemoteClass: "read", NativeOperation: contracts.HaepariChangesEvent.Operation}
	return policies
}

func haepariPaged(op string) bool {
	return op == "resources.list" || op == "jobs.list" || op == "locks.list"
}

func haepariLimit(value string, maximum int) bool {
	n, err := strconv.Atoi(value)
	return err == nil && n >= 1 && n <= maximum && strconv.Itoa(n) == value
}

// normalizeHaepariArguments normalizes an empty jobs.list state filter
// (state="") to an omitted state before validation, page-token binding, and
// upstream dispatch, matching Haepari's observer contract.
func normalizeHaepariArguments(op string, args Arguments) Arguments {
	if op == "jobs.list" {
		if value, exists := args.Query["state"]; exists && value == "" {
			query := maps.Clone(args.Query)
			delete(query, "state")
			args.Query = query
		}
	}
	return args
}

// haepariArguments validates every Invoke argument of an observer read.
// Body and header arguments are never accepted.
func haepariArguments(op string, args Arguments) bool {
	args = normalizeHaepariArguments(op, args)
	if len(args.Headers) != 0 || len(args.Body) != 0 {
		return false
	}
	for name := range args.Query {
		if !slices.Contains(haepariQueries[op], name) {
			return false
		}
	}
	for name, value := range args.Params {
		if name != "id" || !domain.HaepariID.MatchString(value) {
			return false
		}
	}
	switch op {
	case "resources.list", "jobs.list", "locks.list":
		if len(args.Params) != 0 {
			return false
		}
	case "events", "inspect", "resource.inspect":
		if len(args.Params) != 1 {
			return false
		}
	default:
		return false
	}
	for name, value := range args.Query {
		valid := true
		switch name {
		case "limit":
			maximum := 100
			if op == "events" {
				maximum = 1000
			}
			valid = haepariLimit(value, maximum)
		case "cursor":
			valid = value != "" && len(value) <= domain.MaximumTokenBytes
		case "resource", "lock":
			valid = domain.HaepariID.MatchString(value)
		case "state":
			valid = op == "jobs.list" && haepariJobState.MatchString(value)
		case "active", "attribution":
			valid = value == "1"
		case "after":
			n, err := strconv.ParseInt(value, 10, 64)
			valid = err == nil && n >= 0 && strconv.FormatInt(n, 10) == value
		}
		if !valid {
			return false
		}
	}
	// Haepari returns 400 INVALID_REQUEST when jobs.list combines active=1 with state.
	if op == "jobs.list" && args.Query["active"] == "1" && args.Query["state"] != "" {
		return false
	}
	return true
}

// gateHaepariObserverReads applies server-side observer-reads/v1 capability
// gating before page-token binding so tokens bind to the actual upstream query
// (G-02, G-03, G-26). Browsers never see Describe capabilities.
func (c invocation) gateHaepariObserverReads(op string, wire *serviceclient.Request) {
	if wire == nil {
		return
	}
	if c.target.Service == nil || !c.target.Service.HasCapability("observer-reads/v1") {
		if wire.Query != nil {
			wire.Query.Del("active")
			wire.Query.Del("attribution")
		}
		return
	}
	switch op {
	case "jobs.list", "inspect", "locks.list":
		if wire.Query == nil {
			wire.Query = make(url.Values)
		}
		wire.Query.Set("attribution", "1")
	}
}

// haepariPageBinding binds a Gul page token to the ingress, the pinned
// installation, the operation and its other query arguments.
func (c invocation) haepariPageBinding(op string, wire serviceclient.Request, identity Identity) domain.PageBinding {
	query := make(map[string][]string, len(wire.Query))
	for name, values := range wire.Query {
		if name != "cursor" {
			query[name] = values
		}
	}
	canonical := url.Values(query).Encode()
	return domain.PageBinding{
		SourceIdentity: fmt.Sprintf("%q %q %q %q", c.access.Ingress, c.target.Registration.Pin.InstallationID, op, canonical),
		AccountID:      identity.SubjectID, SessionID: identity.PrincipalRef,
		Query: domain.HaepariObserverQuery, ProjectionVersion: 1,
	}
}

func haepariCursorInvalid() *Failure {
	return fail(http.StatusBadRequest, "cursor_invalid", contracts.ActionRefresh)
}

// resolveHaepariCursor replaces a Gul page token with the native cursor.
func (c invocation) resolveHaepariCursor(op string, wire serviceclient.Request, binding domain.PageBinding) *Failure {
	token := wire.Query.Get("cursor")
	if !haepariPaged(op) || token == "" {
		return nil
	}
	page, err := c.router.haepariPages.Resolve(binding, token, time.Now())
	if err != nil || page.SnapshotID != c.target.Registration.Pin.InstallationID {
		return haepariCursorInvalid()
	}
	wire.Query.Set("cursor", page.Position.ProviderCursor)
	return nil
}

// issueHaepariPage wraps a native list cursor in a Gul page token. A page
// that claims more rows must carry a non-empty string cursor.
func (c invocation) issueHaepariPage(op string, native json.RawMessage, binding domain.PageBinding) (*ReadPage, *Failure) {
	if !haepariPaged(op) {
		return nil, nil
	}
	var doc struct {
		More       bool            `json:"more"`
		NextCursor json.RawMessage `json:"next_cursor"`
	}
	if err := json.Unmarshal(native, &doc); err != nil {
		return nil, incompatible()
	}
	if !doc.More {
		return nil, nil
	}
	var cursor string
	if err := json.Unmarshal(doc.NextCursor, &cursor); err != nil || cursor == "" {
		return nil, incompatible()
	}
	now := time.Now()
	token, err := c.router.haepariPages.Issue(domain.PageScope{PageBinding: binding, SnapshotID: c.target.Registration.Pin.InstallationID},
		domain.PagePosition{ProviderCursor: cursor}, now, now.Add(10*time.Minute))
	if err != nil { // domain.ErrPageTokenCapacity: deliver page with more:true and omitted next_cursor (E26-FB-007)
		return nil, nil
	}
	return &ReadPage{NextCursor: json.RawMessage(strconv.Quote(token))}, nil
}
