package dolgoraev2

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// EventStream reads Server-Sent Events from GET /v2/sessions/{id}/events.
type EventStream struct {
	body   io.ReadCloser
	reader *bufio.Reader
	done   context.CancelFunc
}

// StreamEvents opens a live SSE stream for sessionID strictly after afterCursor.
func (c *Client) StreamEvents(ctx context.Context, sessionID, afterCursor string) (*EventStream, error) {
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/events"
	if afterCursor != "" {
		path += "?after=" + url.QueryEscape(afterCursor)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	if afterCursor != "" {
		req.Header.Set("Last-Event-ID", afterCursor)
	}
	if c.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearerToken)
	}
	resp, done, err := c.send(c.sseClient, req, true)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer done()
		defer resp.Body.Close()
		raw, rerr := readBounded(resp.Body, MaxReceiveBytes)
		if rerr != nil {
			return nil, rerr
		}
		return nil, decodeAPIError(resp.StatusCode, raw)
	}
	return &EventStream{
		body:   resp.Body,
		done:   done,
		reader: bufio.NewReaderSize(resp.Body, 64*1024),
	}, nil
}

// Close closes the underlying HTTP response body.
func (s *EventStream) Close() error {
	if s == nil || s.body == nil {
		return nil
	}
	if s.done != nil {
		s.done()
	}
	return s.body.Close()
}

// Next reads the next complete SSE event frame. Returns io.EOF when the stream ends.
func (s *EventStream) Next() (SSEEvent, error) {
	var (
		eventID   string
		eventName string
		dataBuf   bytes.Buffer
		hasFields bool
	)

	for {
		line, err := readLineBounded(s.reader, MaxReceiveBytes)
		if err != nil {
			if err == io.EOF && hasFields {
				return SSEEvent{
					ID:    eventID,
					Event: eventName,
					Data:  json.RawMessage(bytes.Clone(dataBuf.Bytes())),
				}, nil
			}
			return SSEEvent{}, err
		}
		// Strip trailing \r\n or \n.
		line = strings.TrimSuffix(line, "\n")
		line = strings.TrimSuffix(line, "\r")

		if line == "" {
			if !hasFields {
				continue
			}
			return SSEEvent{
				ID:    eventID,
				Event: eventName,
				Data:  json.RawMessage(bytes.Clone(dataBuf.Bytes())),
			}, nil
		}
		if strings.HasPrefix(line, ":") {
			// SSE comment line.
			continue
		}
		field, val, found := strings.Cut(line, ":")
		if !found {
			field = line
			val = ""
		} else if strings.HasPrefix(val, " ") {
			val = val[1:]
		}
		switch field {
		case "id":
			if !strings.ContainsRune(val, '\x00') {
				eventID = val
				hasFields = true
			}
		case "event":
			eventName = val
			hasFields = true
		case "data":
			if dataBuf.Len() > 0 {
				dataBuf.WriteByte('\n')
			}
			if dataBuf.Len()+len(val) > MaxReceiveBytes {
				return SSEEvent{}, ErrPayloadTooLarge
			}
			dataBuf.WriteString(val)
			hasFields = true
		}
	}
}

func readLineBounded(r *bufio.Reader, limit int) (string, error) {
	var buf bytes.Buffer
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			if err == io.EOF && buf.Len() > 0 {
				return buf.String(), nil
			}
			return "", err
		}
		if buf.Len()+len(chunk) > limit {
			return "", ErrPayloadTooLarge
		}
		buf.Write(chunk)
		if !isPrefix {
			return buf.String(), nil
		}
	}
}
