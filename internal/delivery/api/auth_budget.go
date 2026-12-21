package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/domain"
)

type sessionBudget struct {
	last             time.Time
	reads, mutations float64
	streams          int
	observerReads    int // Admitted Haepari and Mulgae reads in flight.
}

// Observer-read limits. Admitted Haepari and Mulgae reads hold no stream
// slot; these bound them in flight per auth session and per tool across the
// process, which caps browser-driven load on the shared controller.
const (
	observerReadsPerSession = 2
	observerReadsPerTool    = 4
)

func (b *BrowserBoundary) loginAllowed(now time.Time) bool {
	if b.loginWindow.start.IsZero() || !now.Before(b.loginWindow.start.Add(time.Minute)) {
		b.loginWindow.start, b.loginWindow.count = now, 0
	}
	return b.loginWindow.count < 5
}
func (b *BrowserBoundary) productKey(ctx context.Context) ([32]byte, error) {
	if state, ok := ctx.Value(authRequestKey{}).(*authRequest); !ok || state.owner != b {
		return [32]byte{}, authError(auth.ErrInvalidSession)
	}
	session, err := b.Sessions.Current(ctx)
	if err != nil {
		return [32]byte{}, authError(err)
	}
	return sha256.Sum256([]byte(session.PrincipalRef)), nil
}

// Caller holds the boundary mutex. Inactive budgets expire; active streams and
// observer reads keep their reservation until their authenticated handler exits.
func (b *BrowserBoundary) budget(key [32]byte, now time.Time) (*sessionBudget, error) {
	for key, window := range b.productWindows {
		if window.streams == 0 && window.observerReads == 0 && !now.Before(window.last.Add(time.Minute)) {
			delete(b.productWindows, key)
		}
	}
	if b.productWindows == nil {
		b.productWindows = make(map[[32]byte]*sessionBudget)
	}
	window := b.productWindows[key]
	if window == nil {
		if len(b.productWindows) >= 256 {
			return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("session budget capacity; retry later"))
		}
		window = &sessionBudget{last: now, reads: 90, mutations: 2}
		b.productWindows[key] = window
	}
	elapsed := max(now.Sub(window.last).Seconds(), 0)
	window.reads = min(90, window.reads+30*elapsed)
	window.mutations = min(2, window.mutations+2*elapsed)
	window.last = now
	return window, nil
}
func (b *BrowserBoundary) allowProduct(ctx context.Context, procedure string) error {
	method := procedure[strings.LastIndex(procedure, "/")+1:]
	read := strings.HasPrefix(method, "Get") || strings.HasPrefix(method, "List") || strings.HasPrefix(method, "Read") || strings.HasPrefix(method, "Watch")
	switch procedure {
	case gulv2connect.FileServiceInspectPathProcedure,
		gulv2connect.FileServiceCompareFixedRevisionsProcedure,
		gulv2connect.FileServiceRefreshFilesProcedure,
		gulv2connect.EventsServiceFocusProcedure,
		gulv2connect.WorkspaceServiceBrowseProcedure,
		cockpitDownloadPath, cockpitFocusPath, cockpitListWorktreesPath, cockpitGetCorrelationLinksPath,
		LibraryPrefix + "Renew", LibraryPrefix + "Close", LibraryPrefix + "Context",
		LibraryPrefix + "SavePagePosition", libraryGrantPath,
		gulv2connect.SettingsServiceRetryProviderProcedure:
		read = true
	}
	return b.chargeProduct(ctx, read)
}

func (b *BrowserBoundary) chargeProduct(ctx context.Context, read bool) error {
	key, err := b.productKey(ctx)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	window, err := b.budget(key, b.now())
	if err != nil {
		return err
	}
	tokens := &window.mutations
	if read {
		tokens = &window.reads
	}
	if *tokens < 1 {
		return connect.NewError(connect.CodeResourceExhausted, errors.New("session request rate limit; retry later"))
	}
	*tokens -= 1
	return nil
}

func (b *BrowserBoundary) reserveStream(ctx context.Context) (func(), error) {
	key, err := b.productKey(ctx)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	window, err := b.budget(key, b.now())
	if err != nil {
		return nil, err
	}
	if window.streams >= 3 || b.streamCount >= 12 {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("stream limit; retry later"))
	}
	window.streams++
	b.streamCount++
	return func() { b.mu.Lock(); defer b.mu.Unlock(); window.streams--; b.streamCount-- }, nil
}

// reserveObserverRead is reserveStream for an admitted observer read. It
// refuses at once instead of queueing: the browser's Invoke queue retries a
// resource_exhausted answer, and no handler goroutine waits here.
func (b *BrowserBoundary) reserveObserverRead(ctx context.Context, tool domain.ToolID) (func(), error) {
	key, err := b.productKey(ctx)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	window, err := b.budget(key, b.now())
	if err != nil {
		return nil, err
	}
	if window.observerReads >= observerReadsPerSession || b.observerReads[tool] >= observerReadsPerTool {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("observer read limit; retry later"))
	}
	if b.observerReads == nil {
		b.observerReads = make(map[domain.ToolID]int)
	}
	window.observerReads++
	b.observerReads[tool]++
	return sync.OnceFunc(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		window.observerReads--
		b.observerReads[tool]--
	}), nil
}

type productBudget struct{ boundary *BrowserBoundary }

func (p productBudget) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
		if err := p.boundary.allowProduct(ctx, request.Spec().Procedure); err != nil {
			return nil, err
		}
		return next(ctx, request)
	}
}
func (p productBudget) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}
func (p productBudget) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, connection connect.StreamingHandlerConn) error {
		release, err := p.boundary.reserveStream(ctx)
		if err != nil {
			return err
		}
		defer release()
		return next(ctx, &budgetConnection{StreamingHandlerConn: connection, boundary: p.boundary, ctx: ctx})
	}
}

type budgetConnection struct {
	connect.StreamingHandlerConn
	boundary *BrowserBoundary
	ctx      context.Context
	charged  bool
}

func (c *budgetConnection) Receive(message any) error {
	if err := c.StreamingHandlerConn.Receive(message); err != nil {
		return err
	}
	if !c.charged {
		c.charged = true
		return c.boundary.allowProduct(c.ctx, c.Spec().Procedure)
	}
	return nil
}
