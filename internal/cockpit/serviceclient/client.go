package serviceclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	describePath = "/aquarium/v1/describe"
	// MaxControlBytes applies to discovery and change-marker JSON.
	MaxControlBytes = 8 * 1024 * 1024
)

var (
	ErrPayloadTooLarge      = errors.New("tool control document or event frame exceeds size bound")
	ErrOperation            = errors.New("tool operation is outside the verified contract")
	ErrInstanceChanged      = errors.New("tool instance identity changed")
	ErrPinChanged           = errors.New("tool pin or contract digest changed")
	ErrUpstreamUnauthorized = errors.New("tool rejected service authentication")
)

type Registration struct {
	Tool             domain.ToolRegistration
	Endpoint         Endpoint
	APIPin           contracts.APIPin
	ContractFiles    contracts.ContractFiles
	ManifestContract contracts.ManifestContract
	// ManifestContractPin is registered with the reviewed index and its source
	// contract digest. Connect checks this pin against the supplied pair.
	ManifestContractPin string

	BootstrapHeaders http.Header
	ProtocolHeaders  http.Header
	// ObserveProtocol maps the Describe response to the Haepari protocol
	// identity. The registration owns the mapping from its pinned contract.
	ObserveProtocol func(describe []byte, headers http.Header) string
	WaitEncodings   map[contracts.EventSource]WaitEncoding
	WaitPolicies    map[contracts.EventSource]WaitPolicy
	// RequestGuard can narrow outgoing methods and paths, including discovery
	// and streaming. Production registrations use the verified manifest.
	RequestGuard func(method, path string) error

	sorageProfile bool
}

// ManifestContractDigest pins an operation index together with the digest of
// the contract files from which it was built.
func ManifestContractDigest(sourceDigest string, index contracts.ManifestContract) (string, error) {
	raw, err := json.Marshal(struct {
		SourceDigest string                     `json:"source_digest"`
		Index        contracts.ManifestContract `json:"index"`
	}{sourceDigest, index})
	if err != nil {
		return "", err
	}
	return contracts.RawDigest(raw), nil
}

type Client struct {
	http            *http.Client
	oneShot         *http.Client
	socket          *socketBinding
	file            *fileBinding
	origin          string
	describe        contracts.Describe
	apiPin          contracts.APIPin
	instanceID      string
	credential      *CredentialBinding
	required        http.Header
	operations      map[string]contracts.Operation
	contract        contracts.ManifestContract
	capabilities    []string
	tool            domain.ToolID
	version         string
	errorProfile    contracts.EnvelopeProfile
	operationErrors []contracts.ErrorEntry
	events          []contracts.EventSource
	wait            map[contracts.EventSource]WaitEncoding
	waitPolicies    map[contracts.EventSource]WaitPolicy
	requestGuard    func(method, path string) error
	sorageProfile   bool
}

// Connect verifies the endpoint and contract before exposing any operation.
func Connect(ctx context.Context, reg Registration) (*Client, error) {
	if !reg.Tool.Enabled {
		return nil, ErrUnavailable
	}
	if err := reg.Tool.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", contracts.ErrIncompatible, err)
	}
	tool, pin, index := reg.Tool.ID, reg.APIPin, reg.ManifestContract
	if tool != pin.Tool || tool != index.Tool || pin.Base != index.Base || pin.ContractKind != index.Kind {
		return nil, fmt.Errorf("%w: inconsistent API registration", contracts.ErrIncompatible)
	}
	if tool == domain.ToolHaeryong {
		if reg.Endpoint.Transport != UDS || reg.Endpoint.Credential != nil || reg.Endpoint.Origin != "" {
			return nil, ErrCredential
		}
		socket, err := HaeryongSocketPath(reg.Tool.Locator.Path)
		if err != nil {
			return nil, err
		}
		if reg.Endpoint.SocketPath != socket {
			return nil, contracts.ErrIncompatible
		}
		if reg.Tool.Pin.Value != pin.ContractDigest {
			return nil, errors.Join(contracts.ErrIncompatible, ErrPinChanged)
		}
	}
	if tool == domain.ToolHaepari {
		if reg.Endpoint.Transport != UDS || reg.Endpoint.Credential != nil || reg.Endpoint.Origin != "" {
			return nil, ErrCredential
		}
		socket, err := HaepariSocketPath(reg.Tool.Locator.Path)
		if err != nil {
			return nil, err
		}
		if reg.Endpoint.SocketPath != socket {
			return nil, contracts.ErrIncompatible
		}
		// D14: the persisted root must remain the physical installation root.
		if filepath.Dir(socket) != reg.Tool.Locator.Path {
			return nil, fmt.Errorf("%w: Haepari root is no longer physical", ErrUnavailable)
		}
	}
	var sorageDaemonRec *SorageDaemonRecord
	var sorageDaemonInfo os.FileInfo
	var sorageDaemonPath string
	sorageK6 := reg.sorageProfile || (tool == domain.ToolSorage && pin.ContractDigest == contracts.SorageContractPin)
	if sorageK6 {
		if reg.Endpoint.Transport != UDS || reg.Endpoint.Credential != nil || reg.Endpoint.Origin != "" {
			return nil, ErrCredential
		}
		socket, err := SorageSocketPath(reg.Tool.Locator.Path)
		if err != nil {
			return nil, err
		}
		if reg.Endpoint.SocketPath != socket {
			return nil, contracts.ErrIncompatible
		}
		if filepath.Dir(filepath.Dir(socket)) != reg.Tool.Locator.Path {
			return nil, fmt.Errorf("%w: Sorage root is no longer physical", ErrUnavailable)
		}
		if reg.Tool.Pin.Value != pin.ContractDigest {
			return nil, errors.Join(contracts.ErrIncompatible, ErrPinChanged)
		}
		if err := verifySoragePathPermissions(socket); err != nil {
			return nil, err
		}
		sorageDaemonPath = SorageDaemonRecordPath(reg.Tool.Locator.Path)
		rec, dInfo, err := readSorageDaemonRecord(sorageDaemonPath, socket)
		if err != nil {
			return nil, err
		}
		sorageDaemonRec, sorageDaemonInfo = &rec, dInfo
	}
	c, err := clientForEndpoint(tool, reg.Endpoint)
	if err != nil {
		return nil, err
	}
	if sorageK6 {
		binding, err := bindSorageDaemonFile(sorageDaemonPath, sorageDaemonInfo, reg.Endpoint.SocketPath, reg.Endpoint.Current)
		if err != nil {
			c.CloseIdleConnections()
			return nil, err
		}
		c.file = binding
	}
	c.requestGuard = reg.RequestGuard
	c.sorageProfile = sorageK6

	err = c.discoverWithDaemon(ctx, reg, sorageDaemonRec)
	if err != nil {
		c.CloseIdleConnections()
		return nil, err
	}
	return c, nil
}

// SameDiscovery compares the Describe document and verified contract and
// manifest pins of two connected clients. The instance ID may be absent.
func (c *Client) SameDiscovery(other *Client) bool {
	return c.apiPin == other.apiPin && reflect.DeepEqual(c.describe, other.describe)
}

// CheckHealth checks compatibility without a session or a process manager.
func CheckHealth(ctx context.Context, reg Registration) (domain.ToolHealth, error) {
	c, err := Connect(ctx, reg)
	switch {
	case err == nil:
		c.CloseIdleConnections()
		return domain.ToolCompatible, nil
	case errors.Is(err, contracts.ErrIncompatible):
		return domain.ToolIncompatible, err
	default:
		return domain.ToolUnavailable, err
	}
}

func clientForEndpoint(tool domain.ToolID, ep Endpoint) (*Client, error) {
	if (tool == domain.ToolHaeryong || tool == domain.ToolHaepari) && (ep.Transport != UDS || ep.Credential != nil || ep.Origin != "") {
		return nil, ErrCredential
	}
	var transport *http.Transport
	c := &Client{origin: ep.Origin, tool: tool}
	switch ep.Transport {
	case UDS:
		if !filepath.IsAbs(ep.SocketPath) || ep.Origin != "" || ep.Credential != nil {
			return nil, fmt.Errorf("%w: invalid UDS endpoint", ErrUnavailable)
		}
		c.origin = unixOrigin
		transport = NewUnixTransport(ep.SocketPath)
		if tool == domain.ToolHaeryong || tool == domain.ToolHaepari || tool == domain.ToolSorage {
			var err error
			c.socket, err = bindSocket(ep.SocketPath, ep.Current)
			if err != nil {
				return nil, err
			}
			transport = http11Transport(c.socket.dial)
		}
	case LoopbackCredential:
		if ep.SocketPath != "" {
			return nil, fmt.Errorf("%w: loopback endpoint includes a socket", ErrUnavailable)
		}
		address, err := loopbackAddress(ep.Origin)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		c.credential, err = bindCredential(tool, ep)
		if err != nil {
			return nil, err
		}
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		transport = http11Transport(func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp4", address)
		})
	default:
		return nil, fmt.Errorf("%w: unknown service transport", ErrUnavailable)
	}
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return &responseHeaderConn{Conn: conn}, nil
	}

	c.http = &http.Client{
		Transport: endpointTransport{Transport: transport},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	oneShotTransport := transport.Clone()
	oneShotTransport.DisableKeepAlives = true
	c.oneShot = &http.Client{Transport: endpointTransport{Transport: oneShotTransport}, CheckRedirect: c.http.CheckRedirect}
	return c, nil
}

func (c *Client) discover(ctx context.Context, reg Registration) error {
	return c.discoverWithDaemon(ctx, reg, nil)
}

func (c *Client) discoverWithDaemon(ctx context.Context, reg Registration, sorageDaemon *SorageDaemonRecord) error {
	bootstrap := make(http.Header)
	if err := validateProtocolHeaders(reg.BootstrapHeaders); err != nil {
		return err
	}
	copyHeaders(bootstrap, reg.BootstrapHeaders, nil, nil, false)
	route := describePath
	if c.credential != nil {
		route = c.credential.DescribePath
	}
	raw, responseHeaders, err := c.control(ctx, route, bootstrap)
	if err != nil {
		return err
	}
	desc, err := contracts.ReadDescribe(raw, reg.Tool.ID)
	if err != nil {
		return err
	}
	if reg.Tool.ID == domain.ToolHaeryong {
		// The discovery route is itself a trust boundary.
		pin := reg.APIPin
		api := slices.IndexFunc(desc.API, func(declared contracts.API) bool {
			return declared.Base == pin.Base && declared.Contract == pin.ContractKind && declared.Envelope == pin.Envelope
		})
		if desc.InstanceID == "" || desc.Manifest != contracts.HaeryongManifestPath || api < 0 ||
			pin.Base != "/api/v1" || pin.ContractKind != "json-schema-2020-12" || pin.Envelope != string(contracts.ProfileHaeryong) {
			return contracts.ErrIncompatible
		}
		if desc.API[api].Digest != pin.ContractDigest {
			return errors.Join(contracts.ErrIncompatible, ErrPinChanged)
		}
	}
	if sorageDaemon != nil {
		pin := reg.APIPin
		api := slices.IndexFunc(desc.API, func(declared contracts.API) bool {
			return declared.Base == pin.Base && declared.Contract == pin.ContractKind && declared.Envelope == pin.Envelope
		})
		if desc.Manifest != contracts.SorageManifestPath || api < 0 ||
			(desc.PeerCheck != "path-permissions" && desc.PeerCheck != "uid") {
			return contracts.ErrIncompatible
		}
		if desc.InstanceID == "" || desc.InstanceID != sorageDaemon.InstallationID {
			return errors.Join(ErrUnavailable, ErrInstanceChanged)
		}
		if desc.API[api].Digest != pin.ContractDigest {
			return errors.Join(contracts.ErrIncompatible, ErrPinChanged)
		}
	}
	observation := domain.ToolObservation{Identity: reg.APIPin.ContractDigest, InstallationID: desc.InstanceID}
	if reg.Tool.ID == domain.ToolHaepari {
		if desc.InstanceID == "" {
			return fmt.Errorf("%w: missing Haepari installation identity", ErrUnavailable)
		}
		if desc.InstanceID != reg.Tool.Pin.InstallationID {
			return errors.Join(ErrUnavailable, ErrInstanceChanged)
		}
		observation.Identity = ""
		if reg.ObserveProtocol != nil {
			observation.Identity = reg.ObserveProtocol(raw, responseHeaders)
		}
	}
	if reg.Tool.ObservedHealth(observation) != domain.ToolCompatible {
		err := fmt.Errorf("%w: registered tool pin", contracts.ErrIncompatible)
		if observation.Identity == "" || reg.Tool.ID == domain.ToolHaepari &&
			(strings.ContainsFunc(observation.Identity, func(r rune) bool { return r < '0' || r > '9' }) ||
				len(observation.Identity) > 1 && observation.Identity[0] == '0') {
			return err
		}
		return errors.Join(err, ErrPinChanged)
	}
	for _, api := range desc.API {
		if api.Base == reg.APIPin.Base && api.Digest != reg.APIPin.ContractDigest {
			return errors.Join(contracts.ErrIncompatible, ErrPinChanged)
		}
	}

	c.required, err = requiredHeaders(desc.RequiredHeaders, reg.ProtocolHeaders)
	if err != nil {
		return err
	}
	if err := validateDiscoveryPath(desc.Manifest); err != nil {
		return err
	}
	if c.credential != nil && !slices.Contains(c.credential.AllowedManifestPaths, desc.Manifest) {
		return fmt.Errorf("%w: manifest path outside the registered discovery scope", ErrCredential)
	}
	// Discovery fetches just the manifest. The pinned contract and operation
	// index were registered locally.
	raw, _, err = c.control(ctx, desc.Manifest, c.required)
	if err != nil {
		return err
	}
	if err := contracts.VerifyAPIPin(reg.APIPin, desc, reg.ContractFiles, raw); err != nil {
		if contracts.RawDigest(raw) != reg.APIPin.ManifestDigest {
			return errors.Join(err, ErrPinChanged)
		}
		return err
	}
	indexPin, err := ManifestContractDigest(reg.APIPin.ContractDigest, reg.ManifestContract)
	if err != nil || indexPin != reg.ManifestContractPin {
		return fmt.Errorf("%w: operation index is not pinned to the verified contract", contracts.ErrIncompatible)
	}
	manifest, err := contracts.ReadManifest(raw, reg.ManifestContract)
	if err != nil {
		return err
	}
	c.operations = make(map[string]contracts.Operation, len(manifest.Operations))
	for _, op := range manifest.Operations {
		if op.Method != "" {
			if err := validateRouteTemplate(op.Path); err != nil {
				return err
			}
			if err := validateRouteTemplate(resolveAPIPath(reg.APIPin.Base, op.Path)); err != nil {
				return err
			}
			c.operations[op.ID] = op
		}
	}
	c.describe, c.apiPin = desc, reg.APIPin
	c.instanceID = desc.InstanceID
	c.version = desc.ToolVersion
	c.capabilities = desc.Capabilities
	c.contract = reg.ManifestContract
	c.errorProfile = contracts.EnvelopeProfile(reg.APIPin.Envelope)
	c.operationErrors = manifest.Errors
	if c.tool == domain.ToolHaeryong {
		event, ok := c.Operation("events")
		if !ok || event.Method != http.MethodGet || event.Path != HaeryongLibraryEvents.Path ||
			!event.Blocking || event.Body != "none" || event.Response != "stream" ||
			!slices.Equal(desc.Events, []contracts.EventSource{HaeryongLibraryEvents}) {
			return contracts.ErrIncompatible
		}
	}
	if sorageDaemon != nil && !slices.Contains(desc.Events, contracts.SorageChangesPollEvent) {
		return contracts.ErrIncompatible
	}
	if err := c.bindEvents(desc.Events, reg.WaitEncodings); err != nil {
		return err
	}
	return c.bindWaitPolicies(reg.WaitPolicies)
}

func validateDiscoveryPath(route string) error {
	if err := validateRouteTemplate(route); err != nil {
		return err
	}
	if strings.Contains(route, "{") {
		return fmt.Errorf("%w: discovery path cannot be a template", contracts.ErrIncompatible)
	}
	return nil
}

// control fetches a discovery route already validated by the caller.
func (c *Client) control(ctx context.Context, route string, headers http.Header) ([]byte, http.Header, error) {
	h := make(http.Header)
	copyHeaders(h, headers, nil, nil, false)
	h.Set("Accept", "application/json")
	resp, err := c.send(ctx, http.MethodGet, route, nil, h, nil, false)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		if c.tool == domain.ToolHaeryong {
			if body, readErr := readControl(resp.Body); readErr == nil {
				if classified, ok := contracts.ClassifyHaeryongDiscoveryError(resp.StatusCode, body); ok {
					err = fmt.Errorf("%w: %s", err, classified.Code)
				}
			}
			if resp.StatusCode == http.StatusUnauthorized {
				err = errors.Join(ErrUpstreamUnauthorized, err)
			}
		}
		if c.tool == domain.ToolHaepari {
			if body, readErr := readControl(resp.Body); readErr == nil {
				if classified, ok := contracts.ClassifyHaepariDiscoveryError(resp.StatusCode, body); ok {
					if classified.Class == contracts.ActionIncompatible {
						return nil, nil, fmt.Errorf("%w: %s", contracts.ErrIncompatible, classified.Code)
					}
					err = fmt.Errorf("%w: %s", err, classified.Code)
				}
			}
		}
		if c.tool == domain.ToolSorage {
			if body, readErr := readControl(resp.Body); readErr == nil {
				if classified, ok := contracts.ClassifySorageError(resp.StatusCode, body); ok {
					if classified.Class == contracts.ActionIncompatible {
						return nil, nil, fmt.Errorf("%w: %s", contracts.ErrIncompatible, classified.Code)
					}
					err = fmt.Errorf("%w: %s", err, classified.Code)
				}
			}
		}
		return nil, nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}

	body, err := readControl(resp.Body)
	return body, resp.Header, err
}

func (c *Client) CloseIdleConnections() {
	c.http.CloseIdleConnections()
	c.oneShot.CloseIdleConnections()
}

// BindingIdentity identifies a socket or daemon-record generation for principal journals.
func (c *Client) BindingIdentity() string {
	if c.socket != nil {
		return c.socket.identity()
	}
	if c.file != nil {
		return c.file.identity()
	}
	return ""
}

func (c *Client) VerifyBinding() error {
	if c.socket != nil {
		if err := c.socket.verify(); err != nil {
			c.CloseIdleConnections()
			return err
		}
	}
	if c.file != nil {
		if err := c.file.verify(); err != nil {
			c.CloseIdleConnections()
			return err
		}
	}
	return nil
}

func (c *Client) LibraryPolicy(shell string, reserved []string) (contracts.LibraryPolicy, error) {
	return contracts.SelectLibraryPolicy(c.describe, shell, c.BindingIdentity(), reserved)
}

// OperationAt selects a single manifest operation for a fixed method and path.
func (c *Client) OperationAt(method, path string) (contracts.Operation, bool) {
	var id string
	for _, op := range c.operations {
		if op.Method == method && (op.Path == path || c.apiPath(op.Path) == path) {
			if id != "" {
				return contracts.Operation{}, false
			}
			id = op.ID
		}
	}
	return c.Operation(id)
}

func (c *Client) apiPath(opPath string) string {
	return resolveAPIPath(c.apiPin.Base, opPath)
}

func resolveAPIPath(base, opPath string) string {
	base = strings.TrimRight(base, "/")
	if base == "" || opPath == "" || opPath == base || strings.HasPrefix(opPath, base+"/") {
		return opPath
	}
	if opPath == "/" {
		return base
	}
	return base + opPath
}

// Operation returns a copy of a route from the verified manifest.
func (c *Client) Operation(id string) (contracts.Operation, bool) {
	op, ok := c.operations[id]
	if op.Remote != nil {
		op.Remote = new(*op.Remote)
	}
	if op.Shape != nil {
		op.Shape = new(*op.Shape)
	}
	if op.Confirm != nil {
		op.Confirm = new(*op.Confirm)
	}
	op.Effects = slices.Clone(op.Effects)
	op.Preconditions = slices.Clone(op.Preconditions)
	op.RequestHeaders = slices.Clone(op.RequestHeaders)
	op.ResponseHeaders = slices.Clone(op.ResponseHeaders)
	return op, ok
}

func (c *Client) HasCapability(name string) bool { return slices.Contains(c.capabilities, name) }

func (c *Client) MatchShape(op contracts.Operation, contentType string, body []byte) bool {
	return contracts.MatchRequestShape(c.contract, op, contentType, body)
}

func (c *Client) ReadRegistration(id, nativeOperation string, schemas, remoteFields []string, remote bool) contracts.ReadRegistration {
	return contracts.ReadRegistration{Tool: c.tool, ID: id, Profile: c.errorProfile, Operation: nativeOperation,
		Schemas: schemas, RemoteFields: remoteFields, Remote: remote, Errors: c.operationErrors, ToolVersion: c.version,
		Class: c.operations[id].Class}
}

func (c *Client) ClassifyError(status int, body []byte) (contracts.RemoteError, bool) {
	return contracts.ClassifyServiceError(c.errorProfile, c.operationErrors, status, body)
}

// EffectiveHeaders exposes the same filtering and registered defaults used
// on the wire so a caller can verify preconditions before dispatch.
func (c *Client) EffectiveHeaders(op contracts.Operation, input Request) http.Header {
	headers := operationHeaders(input.Header, input.TrustedHeader, op.RequestHeaders)
	for name, values := range c.required {
		headers[name] = slices.Clone(values)
	}
	return headers
}

type Request struct {
	Params map[string]string
	Query  url.Values
	Header http.Header
	// TrustedHeader is for protocol context supplied by a trusted Gul caller.
	TrustedHeader http.Header
	// An upload's Close must unblock a concurrent Read. The HTTP transport
	// owns the body once dispatch begins.
	Body io.ReadCloser
	// ContentLength is set for a stream with known framing, including zero.
	ContentLength *int64
	// AbortUpload interrupts an unfinished read before the transport closes Body.
	AbortUpload func()
}

type Response struct {
	StatusCode      int
	Header          http.Header
	Body            io.ReadCloser
	ContentType     []string
	ContentEncoding []string
	ContentLength   int64
}

// Do dispatches an operation by verified manifest ID. The caller closes the
// response body. Response status is returned as received, including redirects.
func (c *Client) Do(ctx context.Context, id string, input Request) (*Response, error) {
	op, ok := c.operations[id]
	if !ok {
		return nil, ErrOperation
	}
	resp, err := c.call(ctx, op, input, nil)
	if err != nil {
		return nil, err
	}
	length := resp.ContentLength
	if connectionHeaders(resp.Header)["Content-Length"] {
		length = -1
	}
	allowed := op.ResponseHeaders
	if c.tool == domain.ToolHaeryong && op.ID == "delete-annotations-id" {
		allowed = append(slices.Clone(allowed), "ETag")
	}
	if c.tool == domain.ToolHaeryong && (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) {
		allowed = append(slices.Clone(allowed), "Retry-After")
	}
	return &Response{
		StatusCode:      resp.StatusCode,
		Header:          responseHeaders(resp.Header, allowed),
		Body:            resp.Body,
		ContentType:     resp.Header.Values("Content-Type"),
		ContentEncoding: resp.Header.Values("Content-Encoding"),
		ContentLength:   length,
	}, nil
}

func (c *Client) call(ctx context.Context, op contracts.Operation, input Request, wire http.Header) (*http.Response, error) {
	if c.credential != nil && !c.credential.permitsOperation(op) {
		return nil, fmt.Errorf("%w: operation outside credential scope", ErrCredential)
	}
	if op.Body == "none" && input.Body != nil {
		return nil, fmt.Errorf("%w: operation does not accept a body", ErrOperation)
	}
	if c.tool == domain.ToolHaeryong && op.ID == "delete-annotations-id" && op.Method == http.MethodDelete && op.Path == "/api/v1/annotations/{id}" && input.Body != nil {
		return nil, fmt.Errorf("%w: K2 annotation DELETE requires a bodyless request", ErrOperation)
	}
	path, err := routePath(c.apiPath(op.Path), input.Params)
	if err != nil {
		return nil, err
	}
	headers := operationHeaders(input.Header, input.TrustedHeader, op.RequestHeaders)
	for name, values := range wire {
		headers[name] = values
	}
	var upload *uploadBody
	if input.Body != nil {
		upload = &uploadBody{ReadCloser: input.Body, length: input.ContentLength, abort: input.AbortUpload}
	}
	oneShot := op.Body == "stream" || op.Idempotency == "none" || op.Idempotency == "key-replay-only" ||
		c.tool == domain.ToolHaeryong && op.ID == "delete-annotations-id"
	return c.send(ctx, op.Method, path, input.Query, headers, upload, oneShot)
}

func (c *Client) send(ctx context.Context, method, path string, query url.Values, headers http.Header, upload *uploadBody, oneShot bool) (*http.Response, error) {
	if c.requestGuard != nil {
		if err := c.requestGuard(method, path); err != nil {
			if upload != nil {
				_ = upload.Close()
			}
			return nil, err
		}
	}
	if err := c.VerifyBinding(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, nil)
	if err != nil {
		return nil, err
	}
	req.URL.RawQuery = query.Encode()
	req.Header = headers.Clone()
	for name, values := range c.required {
		req.Header[name] = slices.Clone(values)
	}
	if origins := req.Header.Values("Aquarium-Origin"); len(origins) > 1 {
		req.Header.Set("Aquarium-Origin", origins[0])
	}
	if c.tool == domain.ToolHaeryong && path == HaeryongPrincipalEndPath {
		req.Header.Del("Aquarium-Origin")
	}
	if c.sorageProfile {
		// I2 / D9: every Sorage UDS call (discovery, Watch, Invoke, Download)
		// identifies Gul acting for the user actor.
		req.Header.Set("Aquarium-Actor", "user")
		if req.Header.Get("Aquarium-Actor-Via") == "" {
			req.Header.Set("Aquarium-Actor-Via", "gul")
		}
		if req.Header.Get("Aquarium-Client") == "" {
			req.Header.Set("Aquarium-Client", "gul/0.2.0")
		}
	}
	if c.credential != nil {
		token, err := c.credential.authorization()
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", token)
	}
	var stop func() bool
	if upload != nil && upload.length != nil && *upload.length == 0 {
		_ = upload.ReadCloser.Close()
		req.Body = http.NoBody
		upload = nil
	}
	if upload != nil {
		req.Body = upload
		if upload.length != nil {
			req.ContentLength = *upload.length
		}
		stop = context.AfterFunc(ctx, func() { _ = upload.Close() })
	}
	client := c.http
	if oneShot {
		// No reused connection and no GetBody: neither a bodyless read
		// nor an idempotency header can make this send replayable.
		client = c.oneShot
	}
	resp, err := client.Do(req)
	if err != nil {
		if upload != nil {
			stop()
			_ = upload.Close()
		}
		if cause := ctx.Err(); cause != nil {
			return nil, cause
		}
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if upload != nil {
		resp.Body = &responseBody{ReadCloser: resp.Body, upload: upload, stop: stop}
	}
	return resp, nil
}

type uploadBody struct {
	io.ReadCloser
	length    *int64
	abort     func()
	eof       atomic.Bool
	abortOnce sync.Once
	once      sync.Once
	err       error
}

func (b *uploadBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.eof.Store(true)
	}
	return n, err
}

func (b *uploadBody) abortRead() {
	if b.abort != nil && !b.eof.Load() {
		b.abortOnce.Do(b.abort)
	}
}

func (b *uploadBody) Close() error {
	b.once.Do(func() {
		b.abortRead()
		b.err = b.ReadCloser.Close()
	})
	return b.err
}

type responseBody struct {
	io.ReadCloser
	upload *uploadBody
	stop   func() bool
}

func (b *responseBody) Close() error {
	b.stop()
	_ = b.upload.Close()
	return b.ReadCloser.Close()
}

func readControl(r io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxControlBytes+1))
	if len(raw) > MaxControlBytes {
		return nil, ErrPayloadTooLarge
	}
	return raw, err
}

func checkStatus(resp *http.Response) error {
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("unexpected tool HTTP status %d", resp.StatusCode)
	}
	return nil
}

func validateRouteTemplate(route string) error {
	if !strings.HasPrefix(route, "/") || strings.HasPrefix(route, "//") ||
		strings.ContainsAny(route, "?#\\") {
		return fmt.Errorf("%w: unsafe service path", contracts.ErrIncompatible)
	}
	for part := range strings.SplitSeq(route[1:], "/") {
		decoded, err := url.PathUnescape(part)
		if err != nil || decoded == "." || decoded == ".." || strings.ContainsAny(decoded, "/\\\x00\r\n") ||
			strings.ContainsAny(part, "{}") && routeParameter(part) == "" {
			return fmt.Errorf("%w: unsafe service path segment", contracts.ErrIncompatible)
		}
		for _, ch := range part {
			if ch <= ' ' || ch == 0x7f {
				return fmt.Errorf("%w: invalid service path character", contracts.ErrIncompatible)
			}
		}
	}
	return nil
}

func routeParameter(segment string) string {
	if len(segment) > 2 && segment[0] == '{' && segment[len(segment)-1] == '}' &&
		!strings.ContainsAny(segment[1:len(segment)-1], "{}") {
		return segment[1 : len(segment)-1]
	}
	return ""
}

// routePath escapes each parameter as one path segment and rejects dot
// segments, including when a resource ID itself contains slashes.
func routePath(route string, params map[string]string) (string, error) {
	if err := validateRouteTemplate(route); err != nil {
		return "", err
	}
	parts := strings.Split(route, "/")
	used := make(map[string]bool)
	for i, part := range parts {
		name := routeParameter(part)
		if name == "" {
			continue
		}
		id := params[name]
		if id == "" || strings.ContainsAny(id, "\\\x00\r\n") {
			return "", fmt.Errorf("%w: invalid or missing path parameter %q", ErrOperation, name)
		}
		for section := range strings.SplitSeq(id, "/") {
			if section == "." || section == ".." {
				return "", fmt.Errorf("%w: dot segment in path parameter %q", ErrOperation, name)
			}
		}
		used[name] = true
		parts[i] = url.PathEscape(id)
	}
	if len(used) != len(params) {
		return "", fmt.Errorf("%w: unbound path parameters", ErrOperation)
	}
	return strings.Join(parts, "/"), nil
}
