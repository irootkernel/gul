package dolgoraev2

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client talks to a local Dolgorae v2 daemon over Unix domain socket HTTP/1.1.
type Client struct {
	socketPath  string
	httpClient  *http.Client
	sseClient   *http.Client
	bearerToken string
}

// NewClient creates a UDS HTTP/1.1 client for socketPath.
func NewClient(socketPath string) *Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	unixTransport := func() *http.Transport {
		return &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "unix", socketPath)
			},
			MaxIdleConns:        16,
			IdleConnTimeout:     60 * time.Second,
			DisableCompression:  true,
			ForceAttemptHTTP2:   false,
			TLSHandshakeTimeout: 0,
		}
	}
	return &Client{
		socketPath: socketPath,
		httpClient: &http.Client{
			Transport: unixTransport(),
			Timeout:   30 * time.Second,
		},
		sseClient: &http.Client{
			Transport: unixTransport(),
		},
	}
}

// WithBearerToken returns a shallow copy attaching Authorization: Bearer <token>.
func (c *Client) WithBearerToken(token string) *Client {
	cp := *c
	cp.bearerToken = token
	return &cp
}

func (c *Client) SocketPath() string { return c.socketPath }

// CloseIdleConnections releases idle UDS connections.
func (c *Client) CloseIdleConnections() {
	if c == nil {
		return
	}
	if tr, ok := c.httpClient.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
	if tr, ok := c.sseClient.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, dst any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("encode dolgorae v2 request: %w", err)
		}
		if len(raw) > MaxReceiveBytes {
			return ErrPayloadTooLarge
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost"+path, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearerToken)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	raw, err := readBounded(resp.Body, MaxReceiveBytes)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeAPIError(resp.StatusCode, raw)
	}
	if dst == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("decode dolgorae v2 response (%s %s): %w", method, path, err)
	}
	return nil
}

func readBounded(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrPayloadTooLarge
	}
	return data, nil
}

func decodeAPIError(status int, raw []byte) error {
	var env errorEnvelope
	if json.Unmarshal(raw, &env) == nil && (env.Error.Code != "" || env.Error.Message != "") {
		return &APIError{
			StatusCode: status,
			Code:       env.Error.Code,
			Message:    env.Error.Message,
			Details:    env.Error.Details,
		}
	}
	msg := strings.TrimSpace(string(raw))
	if len(msg) > 512 {
		msg = msg[:512]
	}
	return &APIError{
		StatusCode: status,
		Message:    msg,
	}
}

func (c *Client) Health(ctx context.Context) (Health, error) {
	var out Health
	err := c.doJSON(ctx, http.MethodGet, "/v2/health", nil, &out)
	return out, err
}

func (c *Client) Capabilities(ctx context.Context) (Capabilities, error) {
	var out Capabilities
	err := c.doJSON(ctx, http.MethodGet, "/v2/capabilities", nil, &out)
	return out, err
}

func (c *Client) ListRoles(ctx context.Context, workspace string) ([]RoleSummary, error) {
	path := "/v2/roles"
	if workspace != "" {
		path += "?workspace=" + url.QueryEscape(workspace)
	}
	var out ListRolesResponse
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Roles, nil
}

func (c *Client) GetRole(ctx context.Context, name, workspace string) (RoleDetail, error) {
	path := "/v2/roles/" + url.PathEscape(name)
	if workspace != "" {
		path += "?workspace=" + url.QueryEscape(workspace)
	}
	var out RoleDetail
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) ListSessions(ctx context.Context, filter ListSessionsFilter) ([]SessionSnapshot, error) {
	q := url.Values{}
	if filter.ParentSessionID != "" {
		q.Set("parent_session_id", filter.ParentSessionID)
	}
	if filter.RootSessionID != "" {
		q.Set("root_session_id", filter.RootSessionID)
	}
	if filter.Status != "" {
		q.Set("status", filter.Status)
	}
	path := "/v2/sessions"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out ListSessionsResponse
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Sessions, nil
}

func (c *Client) CreateSession(ctx context.Context, req CreateSessionRequest) (SessionSnapshot, error) {
	var out SessionSnapshot
	err := c.doJSON(ctx, http.MethodPost, "/v2/sessions", req, &out)
	return out, err
}

func (c *Client) GetSession(ctx context.Context, sessionID string) (SessionSnapshot, error) {
	var out SessionSnapshot
	err := c.doJSON(ctx, http.MethodGet, "/v2/sessions/"+url.PathEscape(sessionID), nil, &out)
	return out, err
}

func (c *Client) CloseSession(ctx context.Context, sessionID string) (SessionSnapshot, error) {
	var out SessionSnapshot
	err := c.doJSON(ctx, http.MethodDelete, "/v2/sessions/"+url.PathEscape(sessionID), nil, &out)
	return out, err
}

func (c *Client) ResumeSession(ctx context.Context, sessionID string, req ResumeSessionRequest) (SessionSnapshot, error) {
	var out SessionSnapshot
	err := c.doJSON(ctx, http.MethodPost, "/v2/sessions/"+url.PathEscape(sessionID)+"/resume", req, &out)
	return out, err
}

func (c *Client) SubmitTurn(ctx context.Context, sessionID string, req SubmitTurnRequest) (TurnAccepted, error) {
	var out TurnAccepted
	err := c.doJSON(ctx, http.MethodPost, "/v2/sessions/"+url.PathEscape(sessionID)+"/turns", req, &out)
	return out, err
}

func (c *Client) InterruptTurn(ctx context.Context, sessionID, turnID string) (InterruptResponse, error) {
	var out InterruptResponse
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/turns/" + url.PathEscape(turnID) + "/interrupt"
	err := c.doJSON(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

func (c *Client) GetTimeline(ctx context.Context, sessionID, pageToken string, limit int) (TimelinePage, error) {
	q := url.Values{}
	if pageToken != "" {
		q.Set("page_token", pageToken)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/timeline"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out TimelinePage
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) ListInteractions(ctx context.Context, sessionID string, pendingOnly bool) (InteractionList, error) {
	q := url.Values{}
	q.Set("pending_only", strconv.FormatBool(pendingOnly))
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/interactions?" + q.Encode()
	var out InteractionList
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) AnswerInteraction(ctx context.Context, sessionID, interactionID string, req AnswerInteractionRequest) (AnswerInteractionResponse, error) {
	var out AnswerInteractionResponse
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/interactions/" + url.PathEscape(interactionID) + "/answer"
	err := c.doJSON(ctx, http.MethodPost, path, req, &out)
	return out, err
}

func (c *Client) ListMailbox(ctx context.Context, sessionID, afterCursor string, limit int) (MailboxPage, error) {
	q := url.Values{}
	if afterCursor != "" {
		q.Set("after", afterCursor)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/mailbox"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out MailboxPage
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) PostMailbox(ctx context.Context, sessionID string, req PostMailboxRequest) (MailboxMessage, error) {
	var out MailboxMessage
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/mailbox"
	err := c.doJSON(ctx, http.MethodPost, path, req, &out)
	return out, err
}

func (c *Client) WaitSessions(ctx context.Context, req WaitSessionsRequest) (WaitSessionsResponse, error) {
	// Wait may block longer than standard 30s RPC timeout; use sseClient (ctx-bound).
	raw, err := json.Marshal(req)
	if err != nil {
		return WaitSessionsResponse{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/v2/sessions/wait", bytes.NewReader(raw))
	if err != nil {
		return WaitSessionsResponse{}, err
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Content-Type", "application/json")
	if c.bearerToken != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.bearerToken)
	}
	resp, err := c.sseClient.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return WaitSessionsResponse{}, ctx.Err()
		}
		return WaitSessionsResponse{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	body, err := readBounded(resp.Body, MaxReceiveBytes)
	if err != nil {
		return WaitSessionsResponse{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return WaitSessionsResponse{}, decodeAPIError(resp.StatusCode, body)
	}
	var out WaitSessionsResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return WaitSessionsResponse{}, err
	}
	return out, nil
}

func (c *Client) AcquireWriterLease(ctx context.Context, workspace, sessionID string) (WriterLease, error) {
	var out WriterLease
	err := c.doJSON(ctx, http.MethodPost, "/v2/workspaces/lease", map[string]string{
		"workspace":  workspace,
		"session_id": sessionID,
	}, &out)
	return out, err
}

func (c *Client) ReleaseWriterLease(ctx context.Context, workspace, sessionID string) (ReleaseLeaseResponse, error) {
	q := url.Values{}
	q.Set("workspace", workspace)
	q.Set("session_id", sessionID)
	var out ReleaseLeaseResponse
	err := c.doJSON(ctx, http.MethodDelete, "/v2/workspaces/lease?"+q.Encode(), nil, &out)
	return out, err
}

func (c *Client) TransferWriterLease(ctx context.Context, workspace, fromSessionID, toSessionID string) (WriterLease, error) {
	var out WriterLease
	err := c.doJSON(ctx, http.MethodPost, "/v2/workspaces/lease/transfer", map[string]string{
		"workspace":       workspace,
		"from_session_id": fromSessionID,
		"to_session_id":   toSessionID,
	}, &out)
	return out, err
}

func (c *Client) CreateArtifact(ctx context.Context, mediaType string, data []byte) (ArtifactRef, error) {
	if int64(len(data)) > MaxArtifactBytes {
		return ArtifactRef{}, ErrPayloadTooLarge
	}
	path := "/v2/artifacts"
	if mediaType != "" {
		path += "?media_type=" + url.QueryEscape(mediaType)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost"+path, bytes.NewReader(data))
	if err != nil {
		return ArtifactRef{}, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Accept", "application/json")
	if c.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearerToken)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ArtifactRef{}, ctx.Err()
		}
		return ArtifactRef{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	body, err := readBounded(resp.Body, MaxReceiveBytes)
	if err != nil {
		return ArtifactRef{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ArtifactRef{}, decodeAPIError(resp.StatusCode, body)
	}
	var out ArtifactRef
	if err := json.Unmarshal(body, &out); err != nil {
		return ArtifactRef{}, err
	}
	return out, nil
}

func (c *Client) GetArtifact(ctx context.Context, artifactID string, offset uint64, maxBytes int) ([]byte, error) {
	q := url.Values{}
	if offset > 0 {
		q.Set("offset", strconv.FormatUint(offset, 10))
	}
	if maxBytes > 0 {
		q.Set("max_bytes", strconv.Itoa(maxBytes))
	}
	path := "/v2/artifacts/" + url.PathEscape(artifactID)
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost"+path, nil)
	if err != nil {
		return nil, err
	}
	if c.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearerToken)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	limit := int64(MaxArtifactBytes)
	if maxBytes > 0 && int64(maxBytes) < limit {
		limit = int64(maxBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, rerr := readBounded(resp.Body, MaxReceiveBytes)
		if rerr != nil {
			return nil, rerr
		}
		return nil, decodeAPIError(resp.StatusCode, raw)
	}
	return readBounded(resp.Body, limit)
}

// ReadArtifactAll reads an entire artifact in bounded 4 MiB chunks up to MaxArtifactBytes.
func (c *Client) ReadArtifactAll(ctx context.Context, artifactID string, expectedLen uint64) ([]byte, error) {
	if expectedLen > MaxArtifactBytes {
		return nil, ErrPayloadTooLarge
	}
	var buf bytes.Buffer
	if expectedLen > 0 {
		buf.Grow(int(expectedLen))
	}
	const chunkSize = MaxPageBytes
	var offset uint64
	for {
		chunk, err := c.GetArtifact(ctx, artifactID, offset, chunkSize)
		if err != nil {
			return nil, err
		}
		if len(chunk) == 0 {
			break
		}
		if uint64(buf.Len()+len(chunk)) > MaxArtifactBytes {
			return nil, ErrPayloadTooLarge
		}
		buf.Write(chunk)
		offset += uint64(len(chunk))
		if len(chunk) < chunkSize {
			break
		}
	}
	if expectedLen > 0 && uint64(buf.Len()) != expectedLen {
		return nil, errors.New("dolgorae v2 artifact length mismatch")
	}
	return buf.Bytes(), nil
}
