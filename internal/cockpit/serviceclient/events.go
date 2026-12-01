package serviceclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
)

// MaxEventFrameBytes bounds one SSE frame or NDJSON record.
const MaxEventFrameBytes = 1024 * 1024

func (c *Client) bindEvents(sources []contracts.EventSource, encodings map[contracts.EventSource]WaitEncoding) error {
	c.wait = make(map[contracts.EventSource]WaitEncoding)
	for _, source := range sources {
		route := source.Path
		if source.Operation != "" {
			op, ok := c.operations[source.Operation]
			if !ok || op.Class != "read" || source.Mode == "poll" && op.Blocking {
				return fmt.Errorf("%w: event source must bind to an eligible read", contracts.ErrIncompatible)
			}
			route = op.Path
		}
		if err := validateRouteTemplate(route); err != nil {
			return err
		}
		if (source.Scope == "resource") != strings.Contains(route, "{") {
			return fmt.Errorf("%w: event path does not match its scope", contracts.ErrIncompatible)
		}
		switch source.Mode {
		case "poll":
			if source.Operation == "" || strings.TrimSpace(source.Marker) == "" {
				return fmt.Errorf("%w: poll requires an operation and marker", contracts.ErrIncompatible)
			}
		case "wait":
			encode := encodings[source]
			if encode == nil {
				return fmt.Errorf("%w: missing registered wait encoding", contracts.ErrIncompatible)
			}
			c.wait[source] = encode
		}
	}
	c.events = sources
	return nil
}

// Events returns the verified declarations indexed by the stream methods.
func (c *Client) Events() []contracts.EventSource { return slices.Clone(c.events) }

func (c *Client) event(index int, mode string) (contracts.EventSource, error) {
	if index < 0 || index >= len(c.events) || c.events[index].Mode != mode {
		return contracts.EventSource{}, ErrOperation
	}
	source := c.events[index]
	if c.credential != nil {
		route := source.Path
		if source.Operation != "" {
			op := c.operations[source.Operation]
			route = op.Path
			if !c.credential.permitsOperation(op) {
				return contracts.EventSource{}, fmt.Errorf("%w: event operation outside credential scope", ErrCredential)
			}
		}
		if !slices.Contains(c.credential.AllowedEventPaths, route) {
			return contracts.EventSource{}, fmt.Errorf("%w: event path outside credential scope", ErrCredential)
		}
	}
	return source, nil
}

func (c *Client) sendEvent(ctx context.Context, source contracts.EventSource, input Request, headers http.Header) (*http.Response, error) {
	if source.Operation != "" {
		return c.call(ctx, c.operations[source.Operation], input, headers)
	}
	if input.Body != nil {
		return nil, fmt.Errorf("%w: path-based event does not accept a body", ErrOperation)
	}
	path, err := routePath(source.Path, input.Params)
	if err != nil {
		return nil, err
	}
	merged := operationHeaders(input.Header, input.TrustedHeader, nil)
	for name, values := range headers {
		merged[name] = values
	}
	return c.send(ctx, http.MethodGet, path, input.Query, merged, nil, false)
}

func (c *Client) openEvent(ctx context.Context, source contracts.EventSource, input Request, media, lastID string) (io.ReadCloser, error) {
	headers := http.Header{"Accept": {media}}
	if media == "text/event-stream" {
		// The resume marker comes only from the lastID parameter.
		headers["Last-Event-Id"] = nil
		if lastID != "" {
			headers.Set("Last-Event-ID", lastID)
		}
	}
	resp, err := c.sendEvent(ctx, source, input, headers)
	if err != nil {
		return nil, err
	}
	if err := checkStatus(resp); err != nil {
		resp.Body.Close()
		return nil, err
	}
	got, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || got != media {
		resp.Body.Close()
		return nil, fmt.Errorf("expected tool event Content-Type %s", media)
	}
	return resp.Body, nil
}

type SSEEvent struct {
	ID     string
	Type   string
	Data   string
	Resync bool
}

type SSEStream struct {
	body   io.ReadCloser
	lines  *bufio.Scanner
	lastID string
	resync string
}

// OpenSSE opens one stream, resuming from the caller's marker when provided.
func (c *Client) OpenSSE(ctx context.Context, index int, input Request, lastID string) (*SSEStream, error) {
	source, err := c.event(index, "sse")
	if err != nil {
		return nil, err
	}
	body, err := c.openEvent(ctx, source, input, "text/event-stream", lastID)
	if err != nil {
		return nil, err
	}
	lines := eventScanner(body)
	lines.Split(scanSSELine)
	return &SSEStream{body: body, lines: lines, lastID: lastID, resync: source.ResyncEvent}, nil
}

func (s *SSEStream) Close() error { return s.body.Close() }

// Next reads a complete frame. Empty frames and SSE comments are skipped.
func (s *SSEStream) Next() (SSEEvent, error) {
	var name string
	var data strings.Builder
	var gotData bool
	id := s.lastID
	size := 0
	for s.lines.Scan() {
		line := s.lines.Text()
		if line == "" {
			s.lastID = id
			size = 0
			if name == "" && !gotData {
				continue
			}
			if name == s.resync {
				s.lastID = ""
				return SSEEvent{Type: name, Data: strings.TrimSuffix(data.String(), "\n"), Resync: true}, nil
			}
			if name == "" {
				name = "message"
			}
			return SSEEvent{ID: id, Type: name, Data: strings.TrimSuffix(data.String(), "\n")}, nil
		}
		size += len(line) + 1
		if size > MaxEventFrameBytes {
			return SSEEvent{}, ErrPayloadTooLarge
		}
		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch key {
		case "event":
			name = value
		case "data":
			data.WriteString(value)
			data.WriteByte('\n')
			gotData = true
		case "id":
			if !strings.ContainsRune(value, 0) {
				id = value
			}
		}
	}
	return SSEEvent{}, eventScanError(s.lines)
}

// SSE permits CR, LF and CRLF line endings, including across reads.
func scanSSELine(data []byte, atEOF bool) (int, []byte, error) {
	i := bytes.IndexAny(data, "\r\n")
	if i < 0 {
		if atEOF {
			return len(data), nil, nil
		}
		return 0, nil, nil
	}
	end := i + 1
	if data[i] == '\r' {
		if end == len(data) && !atEOF {
			return 0, nil, nil
		}
		if end < len(data) && data[end] == '\n' {
			end++
		}
	}
	return end, data[:i], nil
}

type NDJSONRecordType string

const (
	NDJSONPage      NDJSONRecordType = "page"
	NDJSONHeartbeat NDJSONRecordType = "heartbeat"
	NDJSONResync    NDJSONRecordType = "resync"
	NDJSONEnd       NDJSONRecordType = "end"
	NDJSONError     NDJSONRecordType = "error"
)

type NDJSONRecord struct {
	Type NDJSONRecordType
	Raw  json.RawMessage
}

func (r NDJSONRecord) Resync() bool { return r.Type == NDJSONResync }

type NDJSONStream struct {
	body     io.ReadCloser
	lines    *bufio.Scanner
	terminal bool
}

func (c *Client) OpenNDJSON(ctx context.Context, index int, input Request) (*NDJSONStream, error) {
	source, err := c.event(index, "ndjson")
	if err != nil {
		return nil, err
	}
	body, err := c.openEvent(ctx, source, input, "application/x-ndjson", "")
	if err != nil {
		return nil, err
	}
	return &NDJSONStream{body: body, lines: eventScanner(body)}, nil
}

func (s *NDJSONStream) Close() error { return s.body.Close() }

// Next preserves the native record bytes. EOF before a terminal record is an
// interrupted stream.
func (s *NDJSONStream) Next() (NDJSONRecord, error) {
	if s.terminal {
		return NDJSONRecord{}, io.EOF
	}
	for s.lines.Scan() {
		raw := s.lines.Bytes()
		if len(raw) > MaxEventFrameBytes {
			return NDJSONRecord{}, ErrPayloadTooLarge
		}
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var doc struct {
			Type NDJSONRecordType `json:"type"`
		}
		if !utf8.Valid(raw) || json.Unmarshal(raw, &doc) != nil {
			return NDJSONRecord{}, errors.New("invalid tool NDJSON record")
		}
		switch doc.Type {
		case NDJSONPage, NDJSONHeartbeat, NDJSONResync:
		case NDJSONEnd, NDJSONError:
			s.terminal = true
		default:
			return NDJSONRecord{}, errors.New("unknown tool NDJSON record type")
		}
		return NDJSONRecord{Type: doc.Type, Raw: slices.Clone(raw)}, nil
	}
	err := eventScanError(s.lines)
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return NDJSONRecord{}, err
}

func eventScanner(r io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), MaxEventFrameBytes+2)
	return scanner
}

func eventScanError(s *bufio.Scanner) error {
	err := s.Err()
	switch {
	case err == nil:
		return io.EOF
	case errors.Is(err, bufio.ErrTooLong):
		return ErrPayloadTooLarge
	default:
		return err
	}
}

// Poll makes one request to the declared read with its change-marker query field.
func (c *Client) Poll(ctx context.Context, index int, input Request, marker string) (*Response, error) {
	source, err := c.event(index, "poll")
	if err != nil {
		return nil, err
	}
	query := make(url.Values, len(input.Query)+1)
	maps.Copy(query, input.Query)
	query.Del(source.Marker)
	if marker != "" {
		query.Set(source.Marker, marker)
	}
	input.Query = query
	return c.Do(ctx, source.Operation, input)
}

type ChangeMarker struct {
	Epoch      string `json:"epoch"`
	Generation uint64 `json:"generation"`
}

// WaitEncoding comes from the registration for one declared wait source.
// A non-nil body is encoded JSON for a manifest-bound operation.
type WaitEncoding func(after ChangeMarker, timeout time.Duration) (query url.Values, body []byte, err error)

type WaitResult struct {
	ChangeMarker
	EpochChanged bool
}

// Wait makes one wait call with the registered encoding and compares epochs.
func (c *Client) Wait(ctx context.Context, index int, params map[string]string, after ChangeMarker, timeout time.Duration) (WaitResult, error) {
	source, err := c.event(index, "wait")
	if err != nil {
		return WaitResult{}, err
	}
	query, raw, err := c.wait[source](after, timeout)
	if err != nil {
		return WaitResult{}, err
	}
	headers := http.Header{"Accept": {"application/json"}}
	input := Request{Params: params, Query: query}
	if raw != nil {
		headers.Set("Content-Type", "application/json")
		input.Body = io.NopCloser(bytes.NewReader(raw))
	}
	resp, err := c.sendEvent(ctx, source, input, headers)
	if err != nil {
		return WaitResult{}, err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return WaitResult{}, err
	}
	body, err := readControl(resp.Body)
	if err != nil {
		return WaitResult{}, err
	}
	var doc struct {
		Epoch      string  `json:"epoch"`
		Generation *uint64 `json:"generation"`
	}
	if json.Unmarshal(body, &doc) != nil || doc.Epoch == "" || doc.Generation == nil {
		return WaitResult{}, errors.New("invalid tool wait marker")
	}
	return WaitResult{
		ChangeMarker: ChangeMarker{Epoch: doc.Epoch, Generation: *doc.Generation},
		EpochChanged: after.Epoch != "" && after.Epoch != doc.Epoch,
	}, nil
}
