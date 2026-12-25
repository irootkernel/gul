package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/domain"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const SessionCookie = "__Host-gul-session"
const CSRFHeader = "X-Gul-CSRF"
const BrowserHeader = "X-Gul-Request"
const SetupHeader = "X-Gul-Setup"
const DesktopHeader = "X-Gul-Desktop"

type authRequestKey struct{}
type authRequest struct {
	owner            *BrowserBoundary
	token            string
	grant            *auth.LocalSetupGrant
	ingress          ingress
	origin           string
	uploadSession    context.Context
	libraryWorkspace string
}

type requestWindow struct {
	start time.Time
	count int
}

func (w *requestWindow) allow(now time.Time, limit int) bool {
	if w.start.IsZero() || !now.Before(w.start.Add(time.Minute)) {
		w.start, w.count = now, 0
	}
	if w.count >= limit {
		return false
	}
	w.count++
	return true
}

type ingress string

const (
	localIngress   ingress = "local"
	desktopIngress ingress = "desktop"
	remoteIngress  ingress = "remote"
)

type verifiedServeKey struct{}

// WithVerifiedServe is used by the host after admitting the exact Tailnet origin.
func WithVerifiedServe(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), verifiedServeKey{}, true))
}

func HasProxyMarkers(headers http.Header) bool {
	for name := range headers {
		name = strings.ToLower(name)
		if strings.HasPrefix(name, "x-forwarded-") {
			return true
		}
		switch name {
		case "forwarded", "via", "x-real-ip", "tailscale-funnel-request",
			"tailscale-user-login", "tailscale-user-name", "tailscale-user-profile-pic":
			return true
		}
	}
	return false
}

func DirectLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && net.ParseIP(host).IsLoopback() && !HasProxyMarkers(r.Header)
}

func DirectLoopbackTLS(r *http.Request) bool { return r.TLS != nil && DirectLoopback(r) }

func fetchMetadata(h http.Header, required bool) bool {
	if len(h.Values("Sec-Fetch-User")) != 0 {
		return false
	}
	site, mode, dest := h.Values("Sec-Fetch-Site"), h.Values("Sec-Fetch-Mode"), h.Values("Sec-Fetch-Dest")
	return (!required && len(site) == 0 || slices.Equal(site, []string{"same-origin"})) &&
		(!required && len(mode) == 0 || len(mode) == 1 && (mode[0] == "cors" || mode[0] == "same-origin")) &&
		(!required && len(dest) == 0 || slices.Equal(dest, []string{"empty"}))
}

// BrowserBoundary is shared by all mounted RPCs and the core authorization
// port. Origins are exact HTTPS origins supplied by verified host composition.
// Forwarded headers, loopback source addresses and browser subjects grant no
// authority. T3 owns the listener and protected native credential delivery.
type BrowserBoundary struct {
	Accounts       *auth.Service
	Sessions       *auth.Sessions
	localOrigin    string
	libraryOrigin  string
	libraryGrants  map[string]libraryGrant
	desktopSecret  string
	origins        map[string]bool
	now            func() time.Time
	mu             sync.Mutex
	setupDigest    string
	setupGrant     *auth.LocalSetupGrant
	loginWindow    requestWindow
	loginGate      chan struct{}
	productWindows map[[32]byte]*sessionBudget
	streamCount    int
	observerReads  map[domain.ToolID]int // Per tool, across sessions.
	setupWindow    requestWindow
	controlWindow  requestWindow
}

func NewBrowserBoundary(accounts *auth.Service, sessions *auth.Sessions, localOrigin string, remoteOrigins ...string) (*BrowserBoundary, error) {
	return NewBrowserBoundaryWithClock(accounts, sessions, time.Now, localOrigin, remoteOrigins...)
}

// NewBrowserBoundaryWithClock creates a BrowserBoundary using now for rate-limit
// windows. A nil clock defaults to time.Now.
func NewBrowserBoundaryWithClock(accounts *auth.Service, sessions *auth.Sessions, now func() time.Time, localOrigin string, remoteOrigins ...string) (*BrowserBoundary, error) {
	if accounts == nil || sessions == nil {
		return nil, errors.New("authentication dependencies unavailable")
	}
	if now == nil {
		now = time.Now
	}
	b := &BrowserBoundary{Accounts: accounts, Sessions: sessions, localOrigin: localOrigin, desktopSecret: auth.NewSecret(), origins: make(map[string]bool), now: now, loginGate: make(chan struct{}, 1)}
	for _, origin := range append([]string{localOrigin}, remoteOrigins...) {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || u.String() != origin {
			return nil, errors.New("invalid authenticated browser origin")
		}
		if origin == localOrigin {
			ip := net.ParseIP(u.Hostname())
			if ip == nil || !ip.IsLoopback() {
				return nil, errors.New("native setup origin must use a loopback IP")
			}
		}
		b.origins[origin] = true
	}
	return b, nil
}

// GrantNativeSetup is a host API, never an RPC. The return value must be
// delivered only through T3's protected native bootstrap, never a URL or log.
// A new grant supersedes the previous transport credential.
func (b *BrowserBoundary) GrantNativeSetup(ctx context.Context) (string, error) {
	grant, err := b.Accounts.GrantLocalSetup(ctx)
	if err != nil {
		return "", err
	}
	secret := auth.NewSecret()
	b.mu.Lock()
	b.setupDigest, b.setupGrant = auth.SecretDigest(secret), grant
	b.mu.Unlock()
	return secret, nil
}

func cookieToken(r *http.Request) (string, error) {
	var token string
	count := 0
	for _, cookie := range r.Cookies() {
		if cookie.Name == SessionCookie {
			token = cookie.Value
			count++
		}
	}
	if count > 1 || (count == 1 && !auth.ValidSecret(token)) {
		return "", auth.ErrInvalidSession
	}
	return token, nil
}

func (b *BrowserBoundary) Protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		var source ingress
		deny := func(reason string, err error) {
			code, defaultReason := classifyConnectError(err)
			if reason == "" {
				reason = defaultReason
			}
			ingressClass := source
			if ingressClass == "" {
				ingressClass = sourceFromRequest(b, r)
			}
			ObserveRejection(r.Context(), code, reason, string(ingressClass))
			if r.URL.Path == libraryOpenPath && connect.CodeOf(err) == connect.CodePermissionDenied {
				w.Header().Set(libraryOpenDispatchedHeader, "false")
			}
			if strings.HasPrefix(r.URL.Path, LibraryPanelPrefix) || strings.HasPrefix(r.URL.Path, LibraryManagerPrefix) {
				denyPanelAuth(w, err)
				return
			}
			if IsLibraryConsole(r.URL.Path) {
				denyConsoleAuth(w, r, err)
				return
			}
			_ = connect.NewErrorWriter().Write(w, r, err)
		}
		origins := r.Header.Values("Origin")
		if r.TLS == nil || r.Method != http.MethodPost || r.URL.RawQuery != "" || r.URL.ForceQuery || !fetchMetadata(r.Header, true) || len(origins) != 1 || !b.origins[origins[0]] || !slices.Equal(r.Header.Values(BrowserHeader), []string{"1"}) {
			deny("browser_boundary_denied", accessError(connect.CodePermissionDenied, "browser request denied"))
			return
		}
		u, _ := url.Parse(origins[0])
		if r.Host != u.Host {
			deny("browser_boundary_denied", accessError(connect.CodePermissionDenied, "browser request denied"))
			return
		}
		if origins[0] == b.localOrigin && DirectLoopbackTLS(r) {
			source = localIngress
		} else if verified, _ := r.Context().Value(verifiedServeKey{}).(bool); verified && origins[0] != b.localOrigin {
			source = remoteIngress
		} else {
			deny("browser_boundary_denied", accessError(connect.CodePermissionDenied, "browser request denied"))
			return
		}
		SetIngressClass(r.Context(), string(source))
		token, err := cookieToken(r)
		if err != nil {
			deny("session_unauthenticated", accessError(connect.CodeUnauthenticated, "session unavailable"))
			return
		}
		desktop := r.Header.Values(DesktopHeader)
		if source == localIngress && len(desktop) == 1 && auth.ValidSecret(desktop[0]) &&
			subtle.ConstantTimeCompare([]byte(desktop[0]), []byte(b.desktopSecret)) == 1 {
			source = desktopIngress
			SetIngressClass(r.Context(), string(source))
		}
		r.Header.Del(DesktopHeader)
		state := &authRequest{owner: b, token: token, ingress: source, origin: origins[0]}
		ctx := context.WithValue(r.Context(), authRequestKey{}, state)
		switch r.URL.Path {
		case gulv2connect.AuthServiceLoginProcedure, gulv2connect.AuthServiceFirstRunSetupProcedure:
			b.mu.Lock()
			allowed := b.loginAllowed(b.now())
			if r.URL.Path == gulv2connect.AuthServiceFirstRunSetupProcedure {
				allowed = b.setupWindow.allow(b.now(), 5)
			}
			b.mu.Unlock()
			if !allowed {
				deny("rate_limited", connect.NewError(connect.CodeResourceExhausted, errors.New("authentication rate limit; retry later")))
				return
			}
			if r.URL.Path == gulv2connect.AuthServiceFirstRunSetupProcedure {
				secret := r.Header.Get(SetupHeader)
				b.mu.Lock()
				if source != remoteIngress && auth.ValidSecret(secret) && b.setupGrant != nil && subtle.ConstantTimeCompare([]byte(auth.SecretDigest(secret)), []byte(b.setupDigest)) == 1 {
					state.grant = b.setupGrant
				}
				b.mu.Unlock()
				r.Header.Del(SetupHeader)
				if state.grant == nil {
					deny("setup_denied", authError(auth.ErrSetupDenied))
					return
				}
			}
		case gulv2connect.AuthServiceGetSessionProcedure:
			// Same-origin custom-header POST protects even the anonymous state read.
			b.mu.Lock()
			allowed := b.controlWindow.allow(b.now(), 120)
			b.mu.Unlock()
			if !allowed {
				deny("rate_limited", connect.NewError(connect.CodeResourceExhausted, errors.New("request rate limit; retry later")))
				return
			}
		case gulv2connect.AuthServiceLogoutProcedure:
			b.mu.Lock()
			allowed := b.controlWindow.allow(b.now(), 120)
			b.mu.Unlock()
			if !allowed {
				deny("rate_limited", connect.NewError(connect.CodeResourceExhausted, errors.New("request rate limit; retry later")))
				return
			}
			if token != "" && !matchesCSRF(r, token) {
				deny("csrf_denied", accessError(connect.CodePermissionDenied, "browser request denied"))
				return
			}
		default:
			if token == "" {
				deny("session_unauthenticated", accessError(connect.CodeUnauthenticated, "authentication required"))
				return
			}
			if !matchesCSRF(r, token) {
				deny("csrf_denied", accessError(connect.CodePermissionDenied, "browser request denied"))
				return
			}
			upload := r.URL.Path == cockpitInvokePath && len(r.Header.Values(cockpitStreamHeader)) != 0
			stream := upload
			switch r.URL.Path {
			case cockpitListWorktreesPath, cockpitListWorkspaceRefsPath, cockpitGetCorrelationLinksPath, cockpitFocusPath:
				// Authenticated unary cockpit reads and controls.
			case gulv2connect.EventsServiceWatchProcedure, gulv2connect.FileServiceWatchFileChangesProcedure,
				cockpitDownloadPath, cockpitWatchPath, LibraryWatchPath, LibraryConsoleEventsPath:
				stream = true
			default:
				stream = stream || panelStream(r.URL.Path)
			}
			bindingCtx := ctx
			http1Upload := upload && r.ProtoMajor == 1
			if http1Upload {
				// An intentional HTTP/1 read timeout cancels the transport
				// context. Keep the session's revocation monitor alive.
				bindingCtx = context.WithoutCancel(ctx)
			}
			bound, release, err := b.Sessions.Bind(bindingCtx, token, stream)
			if err != nil {
				switch {
				case errors.Is(err, auth.ErrSessionCapacity):
					deny("session_capacity_exceeded", authError(err))
				case errors.Is(err, auth.ErrUnavailable):
					deny("session_unavailable", authError(err))
				default:
					deny("", authError(err))
				}
				return
			}
			defer release()
			if http1Upload {
				state.uploadSession = bound
				callCtx, cancel := context.WithCancel(bound)
				stop := context.AfterFunc(ctx, cancel)
				defer stop()
				defer cancel()
				if ctx.Err() != nil {
					cancel()
				}
				bound = callCtx
			}
			ctx = bound
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func matchesCSRF(r *http.Request, token string) bool {
	values := r.Header.Values(CSRFHeader)
	return len(values) == 1 && subtle.ConstantTimeCompare([]byte(values[0]), []byte(auth.CSRFToken(token))) == 1
}

func sourceFromRequest(b *BrowserBoundary, r *http.Request) ingress {
	if verified, _ := r.Context().Value(verifiedServeKey{}).(bool); verified {
		return remoteIngress
	}
	if b != nil && r.TLS != nil && r.Host == strings.TrimPrefix(b.localOrigin, "https://") && DirectLoopbackTLS(r) {
		return localIngress
	}
	return ""
}

// GrantNativeDesktop is host-only. Only the pinned native attachment may carry
// this memory credential; no browser RPC exposes or mints it.
func (b *BrowserBoundary) GrantNativeDesktop() string { return b.desktopSecret }

func (b *BrowserBoundary) requestIngress(ctx context.Context) ingress {
	if state, ok := ctx.Value(authRequestKey{}).(*authRequest); ok && state.owner == b {
		return state.ingress
	}
	return ""
}

func (b *BrowserBoundary) DesktopAllowed(ctx context.Context) bool {
	return b.requestIngress(ctx) == desktopIngress
}

func (b *BrowserBoundary) localRequest(ctx context.Context) bool {
	source := b.requestIngress(ctx)
	return source == localIngress || source == desktopIngress
}

func (b *BrowserBoundary) Principal(ctx context.Context) (app.Principal, error) {
	state, ok := ctx.Value(authRequestKey{}).(*authRequest)
	if !ok || state.owner != b {
		return app.Principal{}, auth.ErrInvalidSession
	}
	session, err := b.Sessions.Current(ctx)
	if err != nil {
		return app.Principal{}, err
	}
	return app.Principal{Subject: session.SubjectID}, nil
}

func (b *BrowserBoundary) Authorize(ctx context.Context, principal app.Principal) error {
	current, err := b.Principal(ctx)
	if err != nil || current.Subject != principal.Subject {
		return app.ErrAccessDenied
	}
	return nil
}

type AuthHandler struct{ Boundary *BrowserBoundary }

func (h *AuthHandler) state(ctx context.Context) (*authRequest, error) {
	state, ok := ctx.Value(authRequestKey{}).(*authRequest)
	if h == nil || h.Boundary == nil || !ok || state.owner != h.Boundary {
		return nil, authError(auth.ErrInvalidSession)
	}
	return state, nil
}

func (h *AuthHandler) FirstRunSetup(ctx context.Context, r *connect.Request[gulv2.FirstRunSetupRequest]) (*connect.Response[gulv2.FirstRunSetupResponse], error) {
	defer clear(r.Msg.Password)
	defer func() { r.Msg.Password = nil }()
	state, err := h.state(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := h.Boundary.Accounts.FirstRunSetup(ctx, state.grant, r.Msg.Password); err != nil {
		return nil, authError(err)
	}
	h.Boundary.mu.Lock()
	if h.Boundary.setupGrant == state.grant {
		h.Boundary.setupGrant, h.Boundary.setupDigest = nil, ""
	}
	h.Boundary.mu.Unlock()
	return connect.NewResponse(&gulv2.FirstRunSetupResponse{Session: &gulv2.BrowserSession{AccountConfigured: true}}), nil
}

func (h *AuthHandler) Login(ctx context.Context, r *connect.Request[gulv2.LoginRequest]) (*connect.Response[gulv2.LoginResponse], error) {
	defer clear(r.Msg.Password)
	defer func() { r.Msg.Password = nil }()
	state, err := h.state(ctx)
	if err != nil {
		return nil, err
	}
	release, err := h.Boundary.admitPassword(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	subject, err := h.Boundary.verifyPassword(ctx, r.Msg.Password)
	if err != nil {
		return nil, authError(err)
	}
	if state.token != "" {
		if err := h.Boundary.Sessions.Replace(ctx, state.token); err != nil {
			return nil, authError(err)
		}
	}
	label := "Local browser"
	switch state.ingress {
	case desktopIngress:
		label = "Gul desktop"
	case remoteIngress:
		label = "Remote browser"
	}
	credentials, err := h.Boundary.Sessions.IssueDevice(ctx, subject, auth.Device{Label: label, Origin: state.origin})
	if err != nil {
		return nil, authError(err)
	}
	response := connect.NewResponse(&gulv2.LoginResponse{Session: &gulv2.BrowserSession{AccountConfigured: true, Authenticated: true, CsrfToken: credentials.CSRF, ExpiresAt: timestamppb.New(credentials.Session.ExpiresAt)}})
	response.Header().Set("Set-Cookie", (&http.Cookie{Name: SessionCookie, Value: credentials.Token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(auth.SessionLifetime.Seconds()), Expires: credentials.Session.ExpiresAt}).String())
	return response, nil
}

func (h *AuthHandler) Logout(ctx context.Context, _ *connect.Request[gulv2.LogoutRequest]) (*connect.Response[gulv2.LogoutResponse], error) {
	state, err := h.state(ctx)
	if err != nil {
		return nil, err
	}
	if state.token != "" {
		if err := h.Boundary.Sessions.Revoke(ctx, state.token); err != nil {
			return nil, authError(err)
		}
	}
	response := connect.NewResponse(&gulv2.LogoutResponse{})
	response.Header().Set("Set-Cookie", expiredSessionCookie())
	return response, nil
}

func (h *AuthHandler) GetSession(ctx context.Context, _ *connect.Request[gulv2.AuthServiceGetSessionRequest]) (*connect.Response[gulv2.AuthServiceGetSessionResponse], error) {
	state, err := h.state(ctx)
	if err != nil {
		return nil, err
	}
	configured, err := h.Boundary.Accounts.AccountConfigured(ctx)
	if err != nil {
		return nil, authError(err)
	}
	result := &gulv2.BrowserSession{AccountConfigured: configured}
	if state.token != "" {
		session, err := h.Boundary.Sessions.Inspect(ctx, state.token)
		if err != nil && !errors.Is(err, auth.ErrInvalidSession) {
			return nil, authError(err)
		}
		if err == nil {
			result.Authenticated, result.CsrfToken, result.ExpiresAt = true, auth.CSRFToken(state.token), timestamppb.New(session.ExpiresAt)
			result.StepUpValid = session.StepUpValid
			result.StepUpAt, result.StepUpUntil = authTimestamp(session.StepUpAt), authTimestamp(session.StepUpUntil)
		}
	}
	return connect.NewResponse(&gulv2.AuthServiceGetSessionResponse{Session: result}), nil
}

func (b *BrowserBoundary) admitPassword(ctx context.Context) (func(), error) {
	// A queued request must check the shared budget after admission.
	select {
	case b.loginGate <- struct{}{}:
	case <-ctx.Done():
		return nil, authError(ctx.Err())
	}
	release := func() { <-b.loginGate }
	if err := ctx.Err(); err != nil {
		release()
		return nil, authError(err)
	}
	b.mu.Lock()
	allowed := b.loginAllowed(b.now())
	b.mu.Unlock()
	if !allowed {
		release()
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("authentication rate limit; retry later"))
	}
	return release, nil
}

func (b *BrowserBoundary) verifyPassword(ctx context.Context, password []byte) (string, error) {
	subject, err := b.Accounts.VerifyPassword(ctx, password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		b.mu.Lock()
		b.loginWindow.allow(b.now(), 5)
		b.mu.Unlock()
	}
	return subject, err
}

func (h *AuthHandler) StepUp(ctx context.Context, r *connect.Request[gulv2.StepUpRequest]) (*connect.Response[gulv2.StepUpResponse], error) {
	defer func() {
		clear(r.Msg.Password)
		r.Msg.Password = nil
	}()
	if _, err := h.state(ctx); err != nil {
		return nil, err
	}
	release, err := h.Boundary.admitPassword(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	session, err := h.Boundary.Sessions.StepUp(ctx, func(ctx context.Context) (string, error) {
		return h.Boundary.verifyPassword(ctx, r.Msg.Password)
	})
	if err != nil {
		return nil, authError(err)
	}
	return connect.NewResponse(&gulv2.StepUpResponse{
		StepUpAt: timestamppb.New(session.StepUpAt), StepUpUntil: timestamppb.New(session.StepUpUntil),
	}), nil
}

func (h *AuthHandler) ListDeviceSessions(ctx context.Context, _ *connect.Request[gulv2.ListDeviceSessionsRequest]) (*connect.Response[gulv2.ListDeviceSessionsResponse], error) {
	if _, err := h.state(ctx); err != nil {
		return nil, err
	}
	rows, err := h.Boundary.Sessions.ListDeviceSessions(ctx)
	if err != nil {
		return nil, authError(err)
	}
	result := &gulv2.ListDeviceSessionsResponse{}
	for _, row := range rows {
		result.Sessions = append(result.Sessions, &gulv2.DeviceSession{
			SessionId: row.SessionID, DeviceLabel: row.Device.Label, Origin: row.Device.Origin,
			CreatedAt: authTimestamp(row.CreatedAt), ExpiresAt: authTimestamp(row.ExpiresAt), EndedAt: authTimestamp(row.EndedAt),
			EndReason: string(row.EndReason), Active: row.Active, Current: row.Current,
		})
	}
	return connect.NewResponse(result), nil
}

func (h *AuthHandler) RevokeDeviceSession(ctx context.Context, r *connect.Request[gulv2.RevokeDeviceSessionRequest]) (*connect.Response[gulv2.RevokeDeviceSessionResponse], error) {
	if _, err := h.state(ctx); err != nil {
		return nil, err
	}
	current, err := h.Boundary.Sessions.RevokeDeviceSession(ctx, r.Msg.SessionId)
	if err != nil {
		return nil, authError(err)
	}
	response := connect.NewResponse(&gulv2.RevokeDeviceSessionResponse{})
	if current {
		response.Header().Set("Set-Cookie", expiredSessionCookie())
	}
	return response, nil
}

func authTimestamp(at time.Time) *timestamppb.Timestamp {
	if at.IsZero() {
		return nil
	}
	return timestamppb.New(at)
}

func expiredSessionCookie() string {
	return (&http.Cookie{Name: SessionCookie, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1, Expires: time.Unix(1, 0)}).String()
}

func authError(err error) error {
	code, message := connect.CodeUnavailable, "authentication unavailable"
	switch {
	case errors.Is(err, auth.ErrSetupDenied):
		code, message = connect.CodePermissionDenied, "local setup denied"
	case errors.Is(err, auth.ErrAlreadyConfigured):
		code, message = connect.CodeAlreadyExists, "password already configured"
	case errors.Is(err, auth.ErrInvalidPassword):
		code, message = connect.CodeInvalidArgument, "invalid password"
	case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrInvalidSession):
		code, message = connect.CodeUnauthenticated, "authentication required"
	case errors.Is(err, context.Canceled):
		code, message = connect.CodeCanceled, "authentication cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		code, message = connect.CodeDeadlineExceeded, "authentication timed out"
	}
	return accessError(code, message)
}
