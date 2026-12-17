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
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

// MaxEventFrameBytes bounds one SSE frame or NDJSON record.
const MaxEventFrameBytes = 1024 * 1024

func (c *Client) bindEvents(sources []contracts.EventSource, encodings map[contracts.EventSource]WaitEncoding) error {
	c.wait = make(map[contracts.EventSource]WaitEncoding)
	for _, source := range sources {
		route := source.Path
		if source.Operation != "" {
			op, ok := c.operations[source.Operation]
			if !ok || op.Class != "read" || source.Mode == "poll" && op.Blocking ||
				source.Mode == "wait" && !op.Blocking {
				return fmt.Errorf("%w: event source must bind to an eligible read", contracts.ErrIncompatible)
			}
			route = c.apiPath(op.Path)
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
			route = c.apiPath(op.Path)
			if !c.credential.permitsOperation(op) {
				return contracts.EventSource{}, fmt.Errorf("%w: event operation outside credential scope", ErrCredential)
			}
			if !slices.Contains(c.credential.AllowedEventPaths, route) && !slices.Contains(c.credential.AllowedEventPaths, op.Path) {
				return contracts.EventSource{}, fmt.Errorf("%w: event path outside credential scope", ErrCredential)
			}
			return source, nil
		}
		if !slices.Contains(c.credential.AllowedEventPaths, route) {
			return contracts.EventSource{}, fmt.Errorf("%w: event path outside credential scope", ErrCredential)
		}
	}
	return source, nil
}

func (c *Client) sendEvent(ctx context.Context, source contracts.EventSource, input Request, headers http.Header) (*http.Response, error) {
	if c.tool == domain.ToolHaeryong && source == HaeryongLibraryEvents {
		op := c.operations["events"]
		if len(input.Params) != 0 || len(input.Query) != 0 || input.Body != nil ||
			input.TrustedHeader.Get(PrincipalRefHeader) != "" {
			return nil, ErrOperation
		}
		return c.call(ctx, op, input, headers)
	}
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
		defer resp.Body.Close()
		if c.tool == domain.ToolHaepari && source.Path != "" {
			// The registration declares one path event; its read is events.
			return nil, c.classifiedFailure("events", resp, err)
		}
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
	HasID  bool // The frame declared an ID instead of inheriting the resume marker.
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
	var gotData, gotID bool
	id := s.lastID
	size := 0
	for s.lines.Scan() {
		line := s.lines.Text()
		if line == "" {
			s.lastID = id
			size = 0
			if name == "" && !gotData {
				gotID = false
				continue
			}
			if name == s.resync {
				s.lastID = ""
				if !gotID {
					id = ""
				}
				return SSEEvent{ID: id, HasID: gotID, Type: name, Data: strings.TrimSuffix(data.String(), "\n"), Resync: true}, nil
			}
			if name == "" {
				name = "message"
			}
			return SSEEvent{ID: id, HasID: gotID, Type: name, Data: strings.TrimSuffix(data.String(), "\n")}, nil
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
				id, gotID = value, true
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
// Dotted JSON response markers (e.g. Sorage's data.marker on runtime.changes)
// are never forwarded as HTTP query parameters.
func (c *Client) Poll(ctx context.Context, index int, input Request, marker string) (*Response, error) {
	source, err := c.event(index, "poll")
	if err != nil {
		return nil, err
	}
	query := make(url.Values, len(input.Query)+1)
	maps.Copy(query, input.Query)
	if !(c.tool == domain.ToolSorage && source.Operation == contracts.SorageChangesPollEvent.Operation) && !strings.Contains(source.Marker, ".") {
		query.Del(source.Marker)
		if marker != "" {
			query.Set(source.Marker, marker)
		}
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

// WaitPolicy is pinned by Gul, outside Describe. A nil Probe requires a
// separate authoritative baseline read.
type WaitPolicy struct {
	MaxTimeout time.Duration
	Probe      WaitEncoding // Encodes after=none with zero or the native minimum.
}

const DefaultWaitTimeoutCap = 30 * time.Second

func (c *Client) bindWaitPolicies(policies map[contracts.EventSource]WaitPolicy) error {
	c.waitPolicies = maps.Clone(policies)
	for source, policy := range policies {
		if c.wait[source] == nil || policy.MaxTimeout <= 0 {
			return fmt.Errorf("%w: invalid wait policy", contracts.ErrIncompatible)
		}
	}
	return nil
}

func (c *Client) WaitTimeoutCap(index int) time.Duration {
	source, err := c.event(index, "wait")
	if err != nil {
		return 0
	}
	if cap := c.waitPolicies[source].MaxTimeout; cap > 0 {
		return cap
	}
	return DefaultWaitTimeoutCap
}

func (c *Client) HasWaitProbe(index int) bool {
	source, err := c.event(index, "wait")
	return err == nil && c.waitPolicies[source].Probe != nil
}

// ProbeWait is the only wait path that accepts an absent marker and zero timeout.
func (c *Client) ProbeWait(ctx context.Context, index int, input Request) (ChangeMarker, error) {
	source, err := c.event(index, "wait")
	if err != nil {
		return ChangeMarker{}, err
	}
	encode := c.waitPolicies[source].Probe
	if encode == nil {
		return ChangeMarker{}, ErrOperation
	}
	return c.sendWait(ctx, source, input, encode, ChangeMarker{}, 0)
}

func (c *Client) Wait(ctx context.Context, index int, params map[string]string, after ChangeMarker, timeout time.Duration) (WaitResult, error) {
	return c.WaitWithRequest(ctx, index, Request{Params: params}, after, timeout)
}

func (c *Client) WaitWithRequest(ctx context.Context, index int, input Request, after ChangeMarker, timeout time.Duration) (WaitResult, error) {
	source, err := c.event(index, "wait")
	if err != nil {
		return WaitResult{}, err
	}
	if strings.TrimSpace(after.Epoch) == "" || timeout <= 0 || timeout > c.WaitTimeoutCap(index) {
		return WaitResult{}, ErrOperation
	}
	marker, err := c.sendWait(ctx, source, input, c.wait[source], after, timeout)
	if err != nil {
		return WaitResult{}, err
	}
	changed := after.Epoch != marker.Epoch
	if !changed && marker.Generation < after.Generation {
		return WaitResult{}, fmt.Errorf("%w: tool wait generation regressed", contracts.ErrIncompatible)
	}
	return WaitResult{ChangeMarker: marker, EpochChanged: changed}, nil
}

func (c *Client) sendWait(ctx context.Context, source contracts.EventSource, input Request, encode WaitEncoding, after ChangeMarker, timeout time.Duration) (ChangeMarker, error) {
	query, raw, err := encode(after, timeout)
	if err != nil {
		return ChangeMarker{}, err
	}
	headers := http.Header{"Accept": {"application/json"}}
	if c.tool == domain.ToolHaepari {
		if len(input.Query) != 0 {
			return ChangeMarker{}, fmt.Errorf("%w: Haepari changes.wait accepts only after and timeout", ErrOperation)
		}
		input.Query = query
	} else {
		merged := maps.Clone(input.Query)
		if merged == nil {
			merged = make(url.Values)
		}
		maps.Copy(merged, query)
		input.Query = merged
	}
	if raw != nil {
		headers.Set("Content-Type", "application/json")
		input.Body = io.NopCloser(bytes.NewReader(raw))
	}
	resp, err := c.sendEvent(ctx, source, input, headers)
	if err != nil {
		return ChangeMarker{}, err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		if c.tool == domain.ToolHaepari {
			return ChangeMarker{}, c.classifiedFailure(source.Operation, resp, err)
		}
		return ChangeMarker{}, err
	}
	if c.tool == domain.ToolHaepari {
		return readHaepariChangeMarker(resp.Body)
	}
	return ReadChangeMarker(resp.Body)
}

// ReadChangeMarker applies the same wire grammar to baseline and wait reads.
func ReadChangeMarker(r io.Reader) (ChangeMarker, error) {
	body, err := readControl(r)
	if err != nil {
		return ChangeMarker{}, err
	}
	return DecodeChangeMarker(body)
}

func DecodeChangeMarker(body []byte) (ChangeMarker, error) {
	invalid := fmt.Errorf("%w: invalid tool wait marker", contracts.ErrIncompatible)
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	first, err := d.Token()
	if !utf8.Valid(body) || err != nil || first != json.Delim('{') {
		return ChangeMarker{}, invalid
	}
	var marker ChangeMarker
	var epochSeen, generationSeen bool
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return ChangeMarker{}, invalid
		}
		value, err := d.Token()
		if err != nil {
			return ChangeMarker{}, invalid
		}
		switch key {
		case "epoch":
			epoch, ok := value.(string)
			if epochSeen || !ok || strings.TrimSpace(epoch) == "" {
				return ChangeMarker{}, invalid
			}
			marker.Epoch, epochSeen = epoch, true
		case "generation":
			number, ok := value.(json.Number)
			if generationSeen || !ok {
				return ChangeMarker{}, invalid
			}
			marker.Generation, err = strconv.ParseUint(string(number), 10, 64)
			if err != nil {
				return ChangeMarker{}, invalid
			}
			generationSeen = true
		default:
			return ChangeMarker{}, invalid
		}
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') || !epochSeen || !generationSeen {
		return ChangeMarker{}, invalid
	}
	if _, err := d.Token(); err != io.EOF {
		return ChangeMarker{}, invalid
	}
	return marker, nil
}

// HaeryongResyncCursor validates the K2 head before the shared worker adopts it.
func HaeryongResyncCursor(event SSEEvent) (string, error) {
	doc, err := contracts.RequestObject([]byte(event.Data))
	epoch, _ := doc["stream_epoch"].(string)
	head, _ := doc["head"].(string)
	cursor, _ := doc["resume_cursor"].(string)
	_, seqErr := strconv.ParseUint(head, 10, 64)
	if err != nil || !event.Resync || !event.HasID || !contracts.LibraryID(epoch) ||
		seqErr != nil || !decimalSequence(head) || cursor != epoch+":"+head || cursor != event.ID {
		return "", contracts.ErrIncompatible
	}
	return cursor, nil
}

func decimalSequence(value string) bool {
	return value != "" && (len(value) == 1 || value[0] != '0') &&
		!strings.ContainsFunc(value, func(ch rune) bool { return ch < '0' || ch > '9' })
}
