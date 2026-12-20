package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
)

func budgetContext(t *testing.T, f *authFixture, token string) context.Context {
	t.Helper()
	ctx, release, err := f.boundary.Sessions.Bind(t.Context(), token, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return context.WithValue(ctx, authRequestKey{}, &authRequest{owner: f.boundary, token: token})
}
func TestAuthSessionReadAndMutationBudgetsAndRefill(t *testing.T) {
	f := newAuthFixture(t, true)
	token, csrf := loginFixture(t, f, "")
	other, otherCSRF := loginFixture(t, f, "")
	ctx := budgetContext(t, f, token)
	now := time.Now()
	f.boundary.now = func() time.Time { return now }
	path := gulv2connect.SessionServiceGetSessionProcedure
	for i := 0; i < 90; i++ {
		if err := f.boundary.allowProduct(ctx, path); err != nil {
			t.Fatal(i, err)
		}
	}
	direct := gulv2connect.NewSessionServiceClient(f.server.Client(), f.server.URL)
	message := &gulv2.GetSessionRequest{SessionId: "one"}
	if _, err := direct.GetSession(t.Context(), authHeaders(f, message, token, csrf)); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatal("read quota not mounted", err)
	}
	if _, err := direct.GetSession(t.Context(), authHeaders(f, message, other, otherCSRF)); connect.CodeOf(err) == connect.CodeResourceExhausted {
		t.Fatal("auth sessions share quota", err)
	}
	if _, err := direct.GetSession(t.Context(), authHeaders(f, message, token, "")); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatal("quota bypassed CSRF", err)
	}
	if _, err := direct.GetSession(t.Context(), authHeaders(f, message, "", csrf)); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatal("quota bypassed auth", err)
	}
	for i := 0; i < 2; i++ {
		if err := f.boundary.allowProduct(ctx, gulv2connect.SessionServiceSubmitProcedure); err != nil {
			t.Fatal("reads exhausted mutation", err)
		}
	}
	if err := f.boundary.allowProduct(ctx, gulv2connect.SessionServiceSubmitProcedure); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatal("mutation quota missing", err)
	}
	now = now.Add(time.Second)
	for i := 0; i < 30; i++ {
		if err := f.boundary.allowProduct(ctx, path); err != nil {
			t.Fatal("read refill", i, err)
		}
	}
	if connect.CodeOf(f.boundary.allowProduct(ctx, path)) != connect.CodeResourceExhausted {
		t.Fatal("read refill exceeds 30/s")
	}
	for i := 0; i < 2; i++ {
		if err := f.boundary.allowProduct(ctx, gulv2connect.SessionServiceSubmitProcedure); err != nil {
			t.Fatal("mutation refill", err)
		}
	}
	events := gulv2connect.NewEventsServiceClient(f.server.Client(), f.server.URL)
	stream, err := events.Watch(t.Context(), authHeaders(f, &gulv2.WatchRequest{StreamId: "budget-stream"}, token, csrf))
	if err == nil {
		stream.Receive()
		err = stream.Err()
		stream.Close()
	}
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatal("stream read quota not mounted", err)
	}
	if f.boundary.streamCount != 0 {
		t.Fatal("rejected stream leaked reservation")
	}
}
func TestSettingsWorkspaceBrowseDoesNotConsumeMutationAllowance(t *testing.T) {
	f := newAuthFixture(t, true)
	token, _ := loginFixture(t, f, "")
	ctx := budgetContext(t, f, token)
	now := time.Now()
	f.boundary.now = func() time.Time { return now }
	for _, path := range []string{gulv2connect.WorkspaceServiceListRootsProcedure, gulv2connect.WorkspaceServiceBrowseProcedure, gulv2connect.WorkspaceServiceBrowseProcedure, gulv2connect.SettingsServiceRetryProviderProcedure} {
		if err := f.boundary.allowProduct(ctx, path); err != nil {
			t.Fatal("setup read refused", err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := f.boundary.allowProduct(ctx, gulv2connect.WorkspaceServiceRegisterProcedure); err != nil {
			t.Fatal("browse consumed mutation allowance", err)
		}
	}
	if err := f.boundary.allowProduct(ctx, gulv2connect.WorkspaceServiceRegisterProcedure); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatal("registration bypassed mutation allowance", err)
	}
}

func TestStreamReservationsArePerAuthSessionAndGlobal(t *testing.T) {
	f := newAuthFixture(t, true)
	var releases []func()
	for session := 0; session < 4; session++ {
		token, _ := loginFixture(t, f, "")
		ctx := budgetContext(t, f, token)
		for i := 0; i < 3; i++ {
			release, err := f.boundary.reserveStream(ctx)
			if err != nil {
				t.Fatal(session, i, err)
			}
			releases = append(releases, release)
		}
		if _, err := f.boundary.reserveStream(ctx); connect.CodeOf(err) != connect.CodeResourceExhausted {
			t.Fatal("fourth session stream admitted", err)
		}
	}
	token, _ := loginFixture(t, f, "")
	ctx := budgetContext(t, f, token)
	if _, err := f.boundary.reserveStream(ctx); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatal("thirteenth stream admitted", err)
	}
	for _, release := range releases {
		release()
	}
	release, err := f.boundary.reserveStream(ctx)
	if err != nil {
		t.Fatal("released capacity unavailable", err)
	}
	release()
	if f.boundary.streamCount != 0 {
		t.Fatal("stream reservation leaked")
	}
}
func TestProductBudgetStateIsBoundedAndExpires(t *testing.T) {
	b := &BrowserBoundary{}
	now := time.Now()
	for i := 0; i < 256; i++ {
		if _, err := b.budget(sha256.Sum256([]byte(fmt.Sprint(i))), now); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := b.budget(sha256.Sum256([]byte("overflow")), now); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatal("unbounded budget state", err)
	}
	if _, err := b.budget(sha256.Sum256([]byte("fresh")), now.Add(time.Minute)); err != nil || len(b.productWindows) != 1 {
		t.Fatal("expired state retained", err)
	}
}
func TestSuccessfulLoginsDoNotConsumeFailureBudget(t *testing.T) {
	f := newAuthFixture(t, true)
	for i := 0; i < 6; i++ {
		loginFixture(t, f, "")
	}
	if f.boundary.loginWindow.count != 0 {
		t.Fatal("success counted as failure")
	}
	for i := 0; i < 5; i++ {
		_, err := f.client.Login(t.Context(), authHeaders(f, &gulv2.LoginRequest{Password: []byte("incorrect password")}, "", ""))
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Fatal(i, err)
		}
	}
	_, err := f.client.Login(t.Context(), authHeaders(f, &gulv2.LoginRequest{Password: []byte("browser password 한글 😀")}, "", ""))
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatal("failure budget not applied", err)
	}
}

// Block the first verification while the other handlers queue behind it.
type queuedLoginRepository struct {
	auth.AccountRepository
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (r *queuedLoginRepository) PasswordAccount(ctx context.Context) (auth.PasswordAccount, error) {
	if r.calls.Add(1) == 1 {
		close(r.entered)
		select {
		case <-r.release:
		case <-ctx.Done():
			return auth.PasswordAccount{}, ctx.Err()
		}
	}
	return r.AccountRepository.PasswordAccount(ctx)
}
func TestConcurrentQueuedLoginsRecheckFailureBudget(t *testing.T) {
	f := newAuthFixture(t, true)
	repository := &queuedLoginRepository{AccountRepository: f.store.Auth(), entered: make(chan struct{}), release: make(chan struct{})}
	f.boundary.Accounts = auth.NewService(repository)
	handler := &AuthHandler{Boundary: f.boundary}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, authRequestKey{}, &authRequest{owner: f.boundary})
	results := make(chan connect.Code, 24)
	call := func() {
		_, err := handler.Login(ctx, connect.NewRequest(&gulv2.LoginRequest{Password: []byte("incorrect password")}))
		results <- connect.CodeOf(err)
	}
	go call()
	select {
	case <-repository.entered:
	case <-ctx.Done():
		t.Fatal("first login did not reach verification")
	}
	started := make(chan struct{}, 23)
	for i := 0; i < 23; i++ {
		go func() { started <- struct{}{}; call() }()
	}
	for i := 0; i < 23; i++ {
		<-started
	}
	close(repository.release)
	failures, refused := 0, 0
	for i := 0; i < 24; i++ {
		select {
		case code := <-results:
			switch code {
			case connect.CodeUnauthenticated:
				failures++
			case connect.CodeResourceExhausted:
				refused++
			default:
				t.Fatal("unexpected result", code)
			}
		case <-ctx.Done():
			t.Fatal("queued login did not settle")
		}
	}
	if failures != 5 || refused != 19 || repository.calls.Load() != 5 {
		t.Fatalf("queued checks bypassed failure limit: failures=%d refused=%d verifications=%d", failures, refused, repository.calls.Load())
	}
}

func TestQueuedLoginCancellationDoesNotConsumeFailureBudget(t *testing.T) {
	f := newAuthFixture(t, true)
	f.boundary.loginGate <- struct{}{}
	defer func() { <-f.boundary.loginGate }()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	ctx = context.WithValue(ctx, authRequestKey{}, &authRequest{owner: f.boundary})
	_, err := (&AuthHandler{Boundary: f.boundary}).Login(ctx, connect.NewRequest(&gulv2.LoginRequest{Password: []byte("incorrect password")}))
	if connect.CodeOf(err) != connect.CodeCanceled || f.boundary.loginWindow.count != 0 {
		t.Fatal("canceled queue consumed failure budget", err)
	}
}

func TestSaveReadingPositionUsesReadBudgetWhileConsoleMutationUsesMutationBudget(t *testing.T) {
	f := newAuthFixture(t, true)
	token, csrf := loginFixture(t, f, "")
	now := time.Now()
	f.boundary.now = func() time.Time { return now }
	resolver := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		return router.Target{}, errors.New("tool unavailable")
	})
	handler := f.boundary.Protect(f.boundary.LibraryConsole(resolver, nil))
	send := func(path, body string) int {
		r := httptest.NewRequest(http.MethodPost, "https://gul.example.ts.net"+path, strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), verifiedServeKey{}, true))
		r.Header.Set("Origin", "https://gul.example.ts.net")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(BrowserHeader, "1")
		r.Header.Set(CSRFHeader, csrf)
		browserFetchMetadata(r.Header)
		r.AddCookie(&http.Cookie{Name: SessionCookie, Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	for i := 0; i < 5; i++ {
		key := fmt.Sprintf("10000000-0000-0000-0000-00000000010%d", i)
		body := fmt.Sprintf(`{"workspace":"","version_id":"10000000-0000-0000-0000-000000000001","page_path":"index.html","page_query":"","page_fragment":"","key":%q,"if_none_match":"*"}`, key)
		if code := send(LibrarySavePositionPath, body); code == http.StatusTooManyRequests || code == http.StatusBadRequest {
			t.Fatalf("SaveReadingPosition %d failed or consumed mutation budget: status=%d", i, code)
		}
	}
	for i := 0; i < 2; i++ {
		key := fmt.Sprintf("10000000-0000-0000-0000-00000000020%d", i)
		body := fmt.Sprintf(`{"workspace":"","method":"POST","path":"/api/v1/drafts/10000000-0000-0000-0000-000000000001/publish","body":{},"headers":{"Content-Type":"application/json","Idempotency-Key":%q,"If-Match":"\"draft-1\""},"passive":false}`, key)
		if code := send(LibraryConsolePath, body); code == http.StatusTooManyRequests || code == http.StatusBadRequest {
			t.Fatalf("Console mutation %d failed unexpectedly or blocked by SaveReadingPosition: status=%d", i, code)
		}
	}
	body := `{"workspace":"","method":"POST","path":"/api/v1/drafts/10000000-0000-0000-0000-000000000001/publish","body":{},"headers":{"Content-Type":"application/json","Idempotency-Key":"10000000-0000-0000-0000-000000000202","If-Match":"\"draft-1\""},"passive":false}`
	if code := send(LibraryConsolePath, body); code != http.StatusTooManyRequests {
		t.Fatalf("3rd rapid Console mutation expected 429, got %d", code)
	}
}
