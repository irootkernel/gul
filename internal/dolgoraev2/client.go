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
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

// Client talks to a local Dolgorae v2 daemon over Unix domain socket HTTP/1.1.
type Client struct {
	socketPath  string
	httpClient  *http.Client
	sseClient   *http.Client
	bearerToken string
	manager     *Manager
}

// NewClient creates a UDS HTTP/1.1 client for socketPath.
func NewClient(socketPath string) *Client {
	return &Client{
		socketPath: socketPath,
		httpClient: &http.Client{
			Transport: serviceclient.NewUnixTransport(socketPath),
			Timeout:   30 * time.Second,
		},
		sseClient: &http.Client{
			Transport: serviceclient.NewUnixTransport(socketPath),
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

type sendStart struct{ ctx context.Context }

type generationConn struct {
	net.Conn
	manager *Manager
	start   atomic.Pointer[sendStart]
}

func (c *generationConn) Write(p []byte) (int, error) {
	if start := c.start.Swap(nil); start != nil {
		// Admit the first write on both fresh and reused HTTP/1.1 connections.
		c.manager.mu.RLock()
		_, err := c.manager.generationLocked(start.ctx)
		c.manager.mu.RUnlock()
		if err != nil {
			return 0, err
		}
	}
	return c.Conn.Write(p)
}

func (m *Manager) guardTransport(transport *http.Transport) {
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		ctx, err := m.client.Bind(ctx)
		if err != nil {
			return nil, err
		}
		dialCtx, cancel := m.client.ReadContext(ctx, ctx)
		defer cancel()
		conn, err := dial(dialCtx, network, address)
		if err != nil {
			if _, blocked := m.client.Bind(ctx); errors.Is(blocked, ErrDisabled) {
				return nil, blocked
			}
			return nil, err
		}
		return &generationConn{Conn: conn, manager: m}, nil
	}
}

// Bind pins a multi-step operation to the current enabled generation.
func (c *Client) Bind(ctx context.Context) (context.Context, error) {
	if c == nil || c.manager == nil {
		return ctx, nil
	}
	m := c.manager
	m.mu.RLock()
	defer m.mu.RUnlock()
	gen, err := m.generationLocked(ctx)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, generationKey{}, gen), nil
}

// SameGeneration distinguishes an older watcher that is still unwinding.
func SameGeneration(a, b context.Context) bool {
	return a.Value(generationKey{}) == b.Value(generationKey{})
}

// WhileEnabled fences local watcher registration and publication against a mode change.
func (c *Client) WhileEnabled(ctx context.Context, fn func()) {
	if c != nil && c.manager != nil {
		c.manager.mu.RLock()
		defer c.manager.mu.RUnlock()
		if _, err := c.manager.generationLocked(ctx); err != nil {
			return
		}
	}
	if ctx.Err() == nil {
		fn()
	}
}

// ReadContext binds read or watcher work to the admitted generation and cancels
// it when that generation closes.
func (c *Client) ReadContext(ctx, admission context.Context) (context.Context, context.CancelFunc) {
	gen, _ := admission.Value(generationKey{}).(*providerGeneration)
	if gen == nil {
		return ctx, func() {}
	}
	ctx = context.WithValue(ctx, generationKey{}, gen)
	readCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(gen.ctx, cancel)
	if gen.ctx.Err() != nil {
		cancel()
	}
	return readCtx, func() { stop(); cancel() }
}

func (c *Client) send(client *http.Client, req *http.Request, read bool) (*http.Response, context.CancelFunc, error) {
	ctx, err := c.Bind(req.Context())
	if err != nil {
		return nil, nil, err
	}
	cancel := context.CancelFunc(func() {})
	if read {
		ctx, cancel = c.ReadContext(ctx, ctx)
	}
	sendCtx := ctx
	if c.manager != nil {
		sendCtx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
			GotConn: func(info httptrace.GotConnInfo) {
				if conn, ok := info.Conn.(*generationConn); ok {
					conn.start.Store(&sendStart{ctx: ctx})
				}
			},
		})
	}
	// Mutations keep the caller's cancellation and deadline through the response.
	resp, err := client.Do(req.WithContext(sendCtx))
	if err != nil {
		cancel()
		if req.Context().Err() != nil {
			return nil, nil, req.Context().Err()
		}
		if errors.Is(err, ErrDisabled) {
			return nil, nil, ErrDisabled
		}
		if read {
			if _, blocked := c.Bind(ctx); errors.Is(blocked, ErrDisabled) {
				return nil, nil, blocked
			}
		}
		return nil, nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return resp, cancel, nil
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

	resp, done, err := c.send(c.httpClient, req, method == http.MethodGet)
	if err != nil {
		return err
	}
	defer done()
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
	if filter.Workspace != "" {
		q.Set("workspace", filter.Workspace)
	}
	if filter.ContextRef != "" {
		q.Set("context_ref", filter.ContextRef)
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
	resp, done, err := c.send(c.sseClient, httpReq, true)
	if err != nil {
		return WaitSessionsResponse{}, err
	}
	defer done()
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
	resp, done, err := c.send(c.httpClient, req, false)
	if err != nil {
		return ArtifactRef{}, err
	}
	defer done()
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
	resp, done, err := c.send(c.httpClient, req, true)
	if err != nil {
		return nil, err
	}
	defer done()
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
	ctx, err := c.Bind(ctx)
	if err != nil {
		return nil, err
	}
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
