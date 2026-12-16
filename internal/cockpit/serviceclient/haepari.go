package serviceclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

// haepariMaxProtocol is the newest Haepari protocol this adapter speaks.
const haepariMaxProtocol = 1

var ErrHaepariSocketPathLength = errors.New("Haepari control socket path exceeds 103 bytes")

// HaepariSocketPath resolves an explicit installation root (D14) to the
// physical control socket passed to the kernel.
func HaepariSocketPath(root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", ErrUnavailable
	}
	physical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", errors.Join(ErrUnavailable, err)
	}
	socket := filepath.Join(physical, "control.sock")
	if len(socket) > 103 {
		return "", ErrHaepariSocketPathLength
	}
	return socket, nil
}

// ToolFailure is a classified producer rejection on a background path. It
// unwraps to the sentinel the shared Watch policy already handles.
type ToolFailure struct {
	Failure contracts.RemoteError
}

func (f *ToolFailure) Error() string { return "tool rejected the request: " + f.Failure.Code }

func (f *ToolFailure) Unwrap() error {
	switch f.Failure.Class {
	case contracts.ActionUnavailable:
		return ErrUnavailable
	case contracts.ActionIncompatible, contracts.ActionOperatorRepair:
		return contracts.ErrIncompatible
	default:
		return nil
	}
}

// ClassifyOperationError classifies a non-2xx response of a verified
// operation. A read-class operation admits the D52/R1-40 observer rule.
func (c *Client) ClassifyOperationError(id string, status int, body []byte) (contracts.RemoteError, bool) {
	op := c.operations[id]
	return contracts.ClassifyOperationError(c.errorProfile, c.operationErrors, op.Class == "read", status, body)
}

// classifiedFailure reads a bounded non-2xx body for a Haepari background
// path. Unclassified responses are unavailable.
func (c *Client) classifiedFailure(id string, resp *http.Response, cause error) error {
	body, err := readControl(resp.Body)
	if err == nil {
		if failure, ok := c.ClassifyOperationError(id, resp.StatusCode, body); ok {
			return &ToolFailure{Failure: failure}
		}
	}
	return fmt.Errorf("%w: %w", ErrUnavailable, cause)
}

// haepariProtocolRange translates the registered half-open pin [Min, Max)
// to the inclusive range this adapter can negotiate.
func haepariProtocolRange(pin domain.ToolPin) (lower, upper uint64, err error) {
	minimum, err := strconv.ParseUint(pin.Min, 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: Haepari protocol range", contracts.ErrIncompatible)
	}
	upper = haepariMaxProtocol
	if pin.Max != "" {
		maximum, err := strconv.ParseUint(pin.Max, 10, 64)
		switch {
		case errors.Is(err, strconv.ErrRange):
		case err != nil:
			return 0, 0, fmt.Errorf("%w: Haepari protocol range", contracts.ErrIncompatible)
		case maximum == 0:
			upper = 0
		default:
			upper = min(maximum-1, haepariMaxProtocol)
		}
	}
	lower = max(minimum, 1)
	if lower > upper {
		return 0, 0, fmt.Errorf("%w: Haepari protocol range", contracts.ErrIncompatible)
	}
	return lower, upper, nil
}

// observeHaepariProtocol reads the provisional Describe protocol_version.
func observeHaepariProtocol(describe []byte, _ http.Header) string {
	decoder := json.NewDecoder(bytes.NewReader(describe))
	decoder.UseNumber()
	var doc map[string]json.RawMessage
	if decoder.Decode(&doc) != nil {
		return ""
	}
	raw := bytes.TrimSpace(doc["protocol_version"])
	version, err := strconv.ParseUint(string(raw), 10, 64)
	if err != nil || len(raw) > 1 && raw[0] == '0' {
		return ""
	}
	return strconv.FormatUint(version, 10)
}

// haepariWait encodes only the after and timeout parameters (G-13). The zero
// marker is the probe.
func haepariWait(after ChangeMarker, timeout time.Duration) (url.Values, []byte, error) {
	query := url.Values{"after": {"none"}, "timeout": {timeout.String()}}
	if after.Epoch != "" {
		query.Set("after", after.Epoch+":"+strconv.FormatUint(after.Generation, 10))
	}
	return query, nil, nil
}

var haepariEpoch = regexp.MustCompile(`^[0-9a-f]{32}$`)

func readHaepariChangeMarker(r io.Reader) (ChangeMarker, error) {
	body, err := readControl(r)
	if err != nil {
		return ChangeMarker{}, err
	}
	return decodeHaepariChangeMarker(body)
}

// decodeHaepariChangeMarker unwraps haepari.envelope/v1 for changes.wait and
// delegates the data payload to DecodeChangeMarker so uint64 generations keep
// exact precision without affecting generic bare-marker callers.
func decodeHaepariChangeMarker(body []byte) (ChangeMarker, error) {
	invalid := fmt.Errorf("%w: invalid Haepari changes.wait envelope", contracts.ErrIncompatible)
	if !utf8.Valid(body) || !json.Valid(body) {
		return ChangeMarker{}, invalid
	}
	d := json.NewDecoder(bytes.NewReader(body))
	first, err := d.Token()
	if err != nil || first != json.Delim('{') {
		return ChangeMarker{}, invalid
	}
	seen := map[string]bool{}
	var (
		schema, operation string
		okValue           bool
		dataRaw           json.RawMessage
	)
	for d.More() {
		tok, err := d.Token()
		if err != nil {
			return ChangeMarker{}, invalid
		}
		key, _ := tok.(string)
		if seen[key] {
			return ChangeMarker{}, invalid
		}
		seen[key] = true
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return ChangeMarker{}, invalid
		}
		switch key {
		case "schema":
			if json.Unmarshal(raw, &schema) != nil {
				return ChangeMarker{}, invalid
			}
		case "operation":
			if json.Unmarshal(raw, &operation) != nil {
				return ChangeMarker{}, invalid
			}
		case "ok":
			if json.Unmarshal(raw, &okValue) != nil {
				return ChangeMarker{}, invalid
			}
		case "data":
			dataRaw = raw
		case "error":
			return ChangeMarker{}, invalid
		}
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') {
		return ChangeMarker{}, invalid
	}
	if _, err := d.Token(); err != io.EOF {
		return ChangeMarker{}, invalid
	}
	if schema != string(contracts.ProfileHaepari) || operation != contracts.HaepariChangesEvent.Operation ||
		!okValue || len(dataRaw) == 0 {
		return ChangeMarker{}, invalid
	}
	marker, err := DecodeChangeMarker(dataRaw)
	if err != nil {
		return ChangeMarker{}, err
	}
	if !haepariEpoch.MatchString(marker.Epoch) {
		return ChangeMarker{}, fmt.Errorf("%w: invalid Haepari change marker epoch", contracts.ErrIncompatible)
	}
	return marker, nil
}

type haepariRoute struct{ segments []string }

// haepariGuardRoutes derives the admitted routes from the verified Haepari
// v0.1.2 manifest: the observer reads, the declared wait, and discovery.
var haepariGuardRoutes = sync.OnceValues(func() ([]haepariRoute, error) {
	manifest, err := contracts.HaepariObserverManifest()
	if err != nil {
		return nil, err
	}
	routes := []haepariRoute{
		{strings.Split(describePath, "/")},
		{strings.Split(contracts.HaepariObserverManifestPath, "/")},
	}
	for _, op := range manifest.Operations {
		if (slices.Contains(contracts.HaepariObserverReads, op.ID) || op.ID == contracts.HaepariChangesEvent.Operation) &&
			op.Method == http.MethodGet {
			routes = append(routes, haepariRoute{strings.Split(op.Path, "/")})
		}
	}
	return routes, nil
})

// haepariRequestGuard admits only GET on the reviewed observer routes. A
// template segment must carry a Haepari identifier.
func haepariRequestGuard(method, path string) error {
	routes, err := haepariGuardRoutes()
	if err != nil || method != http.MethodGet {
		return ErrOperation
	}
	segments := strings.Split(path, "/")
	for _, route := range routes {
		if len(route.segments) != len(segments) {
			continue
		}
		match := true
		for i, part := range route.segments {
			if routeParameter(part) != "" {
				match = domain.HaepariID.MatchString(segments[i])
			} else {
				match = part == segments[i]
			}
			if !match {
				break
			}
		}
		if match {
			return nil
		}
	}
	return ErrOperation
}

var haepariIndexPin = sync.OnceValues(func() (string, error) {
	index, err := contracts.HaepariObserverContract()
	if err != nil {
		return "", err
	}
	return ManifestContractDigest(contracts.HaepariObserverContractPin, index)
})

// HaepariObserverRegistration binds one installation through its explicit
// root and pins (D14, R1-30, R4-13). Gul never calls /v1/hello.
func HaepariObserverRegistration(tool domain.ToolRegistration) (Registration, error) {
	if tool.ID != domain.ToolHaepari || tool.Pin.Kind != domain.PinProtocolRange {
		return Registration{}, contracts.ErrIncompatible
	}
	lower, upper, err := haepariProtocolRange(tool.Pin)
	if err != nil {
		return Registration{}, err
	}
	socket, err := HaepariSocketPath(tool.Locator.Path)
	if err != nil {
		return Registration{}, err
	}
	index, err := contracts.HaepariObserverContract()
	if err != nil {
		return Registration{}, err
	}
	indexPin, err := haepariIndexPin()
	if err != nil {
		return Registration{}, err
	}
	headers := http.Header{}
	headers.Set("X-Haepari-Protocol-Min", strconv.FormatUint(lower, 10))
	headers.Set("X-Haepari-Protocol-Max", strconv.FormatUint(upper, 10))
	headers.Set("X-Haepari-Protocol", contracts.HaepariObserverProtocol)
	return Registration{
		Tool: tool, Endpoint: Endpoint{Transport: UDS, SocketPath: socket},
		APIPin: contracts.HaepariObserverAPIPin(), ContractFiles: contracts.HaepariObserverFiles(),
		ManifestContract: index, ManifestContractPin: indexPin,
		BootstrapHeaders: headers, ProtocolHeaders: headers.Clone(),
		ObserveProtocol: observeHaepariProtocol,
		WaitEncodings:   map[contracts.EventSource]WaitEncoding{contracts.HaepariChangesEvent: haepariWait},
		WaitPolicies: map[contracts.EventSource]WaitPolicy{
			contracts.HaepariChangesEvent: {MaxTimeout: 30 * time.Second, Probe: haepariWait},
		},
		RequestGuard: haepariRequestGuard,
	}, nil
}
