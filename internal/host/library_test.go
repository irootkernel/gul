package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	fixturerenderer "github.com/rootkernel/gul/test/acceptance/library/fixture-renderer"
)

const renderer = "http://127.0.0.1:28426"
const alternateRenderer = "http://127.0.0.1:28427"

func TestLibraryLogicalRedirect(t *testing.T) {
	for _, tc := range []struct{ target, location string }{
		{"/doc-1/ver-2?page=dir%2Fmain.html&page_query=chapter%3D1&page_fragment=section",
			"/cockpit/library/view?document_id=doc-1&page=dir%2Fmain.html&page_fragment=section&page_query=chapter%3D1&version_id=ver-2"},
		{"/doc-1/ver-2?page=..%2Fsecret", ""},
		{"/doc-1/ver-2?page=main.html&page=duplicate.html", ""},
		{"/doc-1/ver-2?page=main.html&page_query=chapter%3D1%26extra%3Dsecret", ""},
		{"/doc-1/ver-2?page=main.html&page_query=chapter%3D1%26chapter%3D2", ""},
		{"/doc-1/ver-2?page=main.html&q=secret", ""},
		{"/doc-1/ver-2?page=main.html&version_id=other", ""},
	} {
		query, err := libraryLogicalSelection(httptest.NewRequest(http.MethodGet, "https://test"+strings.TrimSuffix(contracts.LibraryLogicalPrefix, "/")+tc.target, nil), "")
		if tc.location == "" && err == nil || tc.location != "" && (err != nil || contracts.LibraryViewPath+"?"+query.Encode() != tc.location) {
			t.Errorf("%s: %v %v", tc.target, query, err)
		}
	}
}

type libraryHostFixture struct {
	host          *Host
	producer      *fixturerenderer.Fixture
	session       auth.Credentials
	grant         string
	http          *http.Client
	boundaryClock *advancingClock
}

func startLibraryFixture(t *testing.T, bulk bool, beforeReply func(context.Context) bool) libraryHostFixture {
	t.Helper()
	scratch, err := os.MkdirTemp("/tmp", "gul-library-host-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(scratch) })
	root, err := filepath.EvalSymlinks(scratch)
	if err != nil {
		t.Fatal(err)
	}
	f, registration, err := fixturerenderer.StartProducer(root, bulk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	f.BeforeOpenReply = beforeReply
	config := config(t)
	config.LibraryPort = -1
	record := settingsconfig.Record{Schema: settingsconfig.Schema, Revision: 1, Port: config.Port,
		DolgoraeEnabled: new(false), DolgoraeAutoStart: new(false),
		Tools: map[domain.ToolID]domain.ToolRegistration{domain.ToolHaeryong: registration.Tool}}
	config.SettingsInitial, config.SettingsEffective = &record, record
	config.CockpitServices = map[domain.ToolID]CockpitService{domain.ToolHaeryong: platformLibraryBinding(registration)}
	bc := &advancingClock{}
	config.BoundaryClock = bc.Now
	h := started(t, config)
	f.Wire(h.LibraryOrigin(), "", [2]string{renderer, ""}, [2]string{alternateRenderer, ""})
	ap := h.Boundary.Accounts
	setup, err := ap.GrantLocalSetup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	subject, err := ap.FirstRunSetup(t.Context(), setup, []byte("fixture library password"))
	if err != nil {
		t.Fatal(err)
	}
	session, err := h.Boundary.Sessions.Issue(t.Context(), subject)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)
	return libraryHostFixture{h, f, session, libraryGrantFor(t, h, session), &http.Client{Transport: transport, Timeout: 6 * time.Second}, bc}
}

func platformLibraryBinding(registration serviceclient.Registration) CockpitService {
	return CockpitService{PrincipalService: PrincipalService{
		Registration: registration, CloseOperation: fixturerenderer.CloseOperation,
		CloseHandleParam: "session_id", LostOpenLease: fixturerenderer.Lease,
	}, Policies: router.HaeryongLibraryPolicies(), Events: HaeryongLibraryEvents()}
}

func libraryGrantFor(t *testing.T, h *Host, session auth.Credentials) string {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, h.Origin()+api.LibraryPrefix+"Grant", strings.NewReader("{}"))
	req.Header.Set("Origin", h.Origin())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.BrowserHeader, "1")
	browserFetchMetadata(req.Header)
	req.Header.Set(api.DesktopHeader, h.Boundary.GrantNativeDesktop())
	req.Header.Set(api.CSRFHeader, session.CSRF)
	req.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: session.Token})
	resp, err := client(t, h).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var issue struct{ Grant string }
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&issue) != nil || !auth.ValidSecret(issue.Grant) {
		t.Fatalf("grant response %d", resp.StatusCode)
	}
	return issue.Grant
}

func (f libraryHostFixture) request(ctx context.Context, method, path, body string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, f.host.LibraryOrigin()+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set(api.LibraryGrantHeader, f.grant)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", f.host.LibraryOrigin())
	}
	return f.http.Do(req)
}

const fixtureLibraryView = contracts.LibraryViewPath + "?document_id=" + fixturerenderer.DocumentID + "&version_id=" + fixturerenderer.VersionID + "&page=index.html"

func (f libraryHostFixture) openPayload(t *testing.T) string {
	t.Helper()
	response, err := f.request(t.Context(), http.MethodGet, fixtureLibraryView, "")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	page, err := io.ReadAll(response.Body)
	_, meta, found := strings.Cut(string(page), `<meta name="gul-library-origins" content="`)
	key, _, _ := strings.Cut(meta, `"`)
	if err != nil || response.StatusCode != 200 || !found || key == "" {
		t.Fatalf("viewer policy missing: status=%d error=%v", response.StatusCode, err)
	}
	raw, _ := json.Marshal(router.RenderRequest{Version: fixturerenderer.VersionID, Document: fixturerenderer.DocumentID,
		Page: "index.html", Origins: key})
	return string(raw)
}

func TestLibraryHostRenderLifecycle(t *testing.T) {
	for _, bulk := range []bool{true, false} {
		name := "tuple fallback"
		if bulk {
			name = "principal end"
		}
		t.Run(name, func(t *testing.T) {
			f := startLibraryFixture(t, bulk, nil)
			if !strings.HasPrefix(f.host.LibraryOrigin(), "http://127.0.0.1:") {
				t.Fatal("Library listener is not IPv4 loopback")
			}
			call := func(method, path, payload string, want int) ([]byte, http.Header) {
				t.Helper()
				res, err := f.request(t.Context(), method, path, payload)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				raw, err := io.ReadAll(res.Body)
				if err != nil || res.StatusCode != want {
					t.Fatalf("%s %s status=%d err=%v body=%s", method, path, res.StatusCode, err, raw)
				}
				return raw, res.Header
			}
			_, headers := call("GET", fixtureLibraryView, "", 200)
			if !strings.Contains(headers.Get("Content-Security-Policy"), "frame-src 'self'") || f.producer.Counts().Opens != 0 {
				t.Fatal("document policy or passive Open")
			}
			payload := f.openPayload(t)
			f.producer.RotateOrigins()
			call("POST", api.LibraryPrefix+"Open", payload, 409)
			_, headers = call("GET", fixtureLibraryView, "", 200)
			if csp := headers.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-src 'self'") || f.producer.Counts().Opens != 0 {
				t.Fatal("document lost single-gateway CSP or preopened a session")
			}
			raw, headers := call("POST", api.LibraryPrefix+"Open", f.openPayload(t), 201)
			var opened router.RenderSession
			if json.Unmarshal(raw, &opened) != nil || opened.Session == "" || opened.EntryURL == "" || opened.SessionProof == "" ||
				headers.Get("Cache-Control") != "no-store" || strings.Contains(string(raw), "producer_only") {
				t.Fatal("Open did not emit the typed no-store DTO")
			}
			position := map[string]any{"version_id": opened.Version, "session_id": opened.Session, "workspace": "",
				"document_id": fixturerenderer.DocumentID, "page": "index.html"}
			readPosition, _ := json.Marshal(position)
			call("POST", api.LibraryPrefix+"ReadPagePosition", string(readPosition), 200)
			position["position"] = map[string]int{"scroll_x": 0, "scroll_y": 320}
			position["if_none_match"] = "*"
			position["key"] = "10000000-0000-0000-0000-000000000081"
			savePosition, _ := json.Marshal(position)
			// The two Open attempts spend the session's initial mutation budget.
			f.boundaryClock.Advance(time.Second)
			for range 2 {
				got, _ := call("POST", api.LibraryPrefix+"SavePagePosition", string(savePosition), 200)
				if !bytes.Contains(got, []byte(`"scroll_y":320`)) {
					t.Fatal("page-position did not retain the exact coordinates")
				}
			}
			if f.producer.Counts().ScrollWrites != 1 {
				t.Fatal("same page-position intent wrote more than once")
			}
			tuple, _ := json.Marshal(router.RenderRequest{Version: opened.Version, Session: opened.Session})
			renewal, _ := call("POST", api.LibraryPrefix+"Renew", string(tuple), 200)
			var renewed struct {
				Session string `json:"session_id"`
				State   string `json:"state"`
			}
			if json.Unmarshal(renewal, &renewed) != nil || renewed.Session != opened.Session || renewed.State != "active" ||
				!strings.Contains(string(renewal), "lease_expires_at") {
				t.Fatal("Renew did not publish the lease expiry")
			}
			call("POST", api.LibraryPrefix+"Renew", `{"version_id":"other","session_id":"`+opened.Session+`"}`, 403)
			call("GET", "/settings", "", 404)
			call("GET", "/assets/../index.html", "", 404)
			if err := f.host.Boundary.Sessions.Revoke(t.Context(), f.session.Token); err != nil {
				t.Fatal(err)
			}
			call("GET", contracts.LibraryViewPath, "", 401)
			call("POST", api.LibraryPrefix+"Renew", string(tuple), 401)
			if err := f.host.principalTools.sessions.ProcessCleanup(t.Context(), f.host.store.Auth(), f.host.principalTools); err != nil {
				t.Fatal(err)
			}
			got := f.producer.Counts()
			if got.Active != 0 || bulk && got.Ends == 0 || !bulk && got.Closes != 1 {
				t.Fatalf("principal cleanup failed: %+v", got)
			}
		})
	}
}

func TestLibraryHostOpenRacingPrincipalEnd(t *testing.T) {
	for _, lost := range []bool{false, true} {
		name := "confirmed late"
		if lost {
			name = "lost response"
		}
		t.Run(name, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			f := startLibraryFixture(t, false, func(ctx context.Context) bool {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
				}
				return !lost
			})
			completed := make(chan error, 1)
			go func() {
				res, err := f.request(t.Context(), http.MethodPost, api.LibraryPrefix+"Open", f.openPayload(t))
				if err == nil {
					defer res.Body.Close()
					raw, _ := io.ReadAll(res.Body)
					if res.StatusCode == http.StatusCreated || strings.Contains(string(raw), "handoff") {
						err = auth.ErrUnavailable
					}
				}
				completed <- err
			}()
			select {
			case <-entered:
			case <-time.After(4 * time.Second):
				t.Fatal("producer never saw Open")
			}
			err := f.host.Boundary.Sessions.Revoke(t.Context(), f.session.Token)
			close(release)
			if err != nil {
				t.Fatal(err)
			}
			if err := <-completed; err != nil {
				t.Fatalf("late handoff escaped: %v", err)
			}
			repository := f.host.store.Auth()
			if err := f.host.principalTools.sessions.ProcessCleanup(t.Context(), repository, f.host.principalTools); err != nil {
				t.Fatal(err)
			}
			if !lost {
				if f.producer.Counts().Closes != 1 {
					t.Fatal("late confirmed tuple did not reach fallback cleanup")
				}
				return
			}
			due, err := repository.DuePrincipalCleanup(t.Context(), time.Now().Add(fixturerenderer.Lease+5*time.Second), 10)
			if err != nil || len(due) != 1 || due[0].Mode != auth.CleanupLease || due[0].HandleID != "" || f.producer.Counts().Closes != 0 {
				t.Fatalf("unconfirmed open did not defer to the lease: %+v %v", due, err)
			}
		})
	}
}

func TestOccupiedLibraryPortKeepsHTTPSAvailable(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	cfg := config(t)
	cfg.LibraryPort = listener.Addr().(*net.TCPAddr).Port
	h := started(t, cfg)
	attachment, err := Attach(t.Context(), cfg.DataDirectory)
	if err != nil || attachment.Origin != h.Origin() || attachment.LibraryOrigin != "" || h.LibraryOrigin() != "" {
		t.Fatalf("HTTPS attachment did not survive an occupied Library port: %v", err)
	}
	res, err := client(t, h).Get(h.Origin())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("HTTPS host status %d", res.StatusCode)
	}
}

func TestLibraryHostSharedWatchAndPrincipalRetry(t *testing.T) {
	first := startLibraryFixture(t, true, nil)
	first.producer.FailFirstPrincipalEnd()
	second := first
	session, err := first.host.Boundary.Sessions.Issue(t.Context(), first.session.Session.SubjectID)
	if err != nil {
		t.Fatal(err)
	}
	second.session, second.grant = session, libraryGrantFor(t, first.host, session)
	open := func(f libraryHostFixture) string {
		t.Helper()
		response, err := f.request(t.Context(), http.MethodPost, api.LibraryPrefix+"Open", f.openPayload(t))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var session router.RenderSession
		if response.StatusCode != 201 || json.NewDecoder(response.Body).Decode(&session) != nil || session.Session == "" {
			t.Fatalf("Open HTTP %d", response.StatusCode)
		}
		tuple, _ := json.Marshal(router.RenderRequest{Version: session.Version, Session: session.Session})
		return string(tuple)
	}
	firstTuple, secondTuple := open(first), open(second)
	watch := func(f libraryHostFixture, tuple string) *http.Response {
		t.Helper()
		response, err := f.request(t.Context(), http.MethodPost, api.LibraryWatchPath, tuple)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = response.Body.Close() })
		if response.StatusCode != 200 {
			t.Fatalf("watch HTTP %d", response.StatusCode)
		}
		return response
	}
	firstWatch, secondWatch := watch(first, firstTuple), watch(second, secondTuple)
	for _, response := range []*http.Response{firstWatch, secondWatch} {
		var event string
		if err := json.NewDecoder(response.Body).Decode(&event); err != nil || event != "ready" {
			t.Fatalf("watch: %q %v", event, err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for first.producer.Counts().Watches == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if count := first.producer.Counts().Watches; count != 1 {
		t.Fatalf("upstream watches: %d", count)
	}
	if err := first.host.Boundary.Sessions.Revoke(t.Context(), first.session.Token); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		counts := first.producer.Counts()
		if counts.Ends >= 2 && counts.Active == 1 {
			if counts.Closes != 0 || counts.Watches != 1 {
				t.Fatalf("cleanup or shared watch was bypassed: %+v", counts)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("principal cleanup retry did not settle: %+v", counts)
		}
		time.Sleep(20 * time.Millisecond)
	}
	response, err := second.request(t.Context(), http.MethodPost, api.LibraryPrefix+"Renew", secondTuple)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatalf("other principal renew: HTTP %d", response.StatusCode)
	}
}

func TestLibraryHostResyncDiscardsHaeryongPayloadAndReplay(t *testing.T) {
	f := startLibraryFixture(t, true, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	bound, release, err := f.host.Boundary.Sessions.Bind(ctx, f.session.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	broker := f.host.cockpitTools.events
	viewer := fanin.Viewer{Tool: domain.ToolHaeryong, Origin: fanin.Remote, PrincipalRef: f.session.Session.PrincipalRef}
	subscribe := func(after string) *fanin.Subscription {
		t.Helper()
		sub, err := broker.Subscribe(bound, viewer, fanin.Visible, after)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(sub.Close)
		return sub
	}
	next := func(sub *fanin.Subscription, kind string) string {
		t.Helper()
		frame, err := sub.Next()
		if err != nil || frame.Type != kind || frame.Tool != domain.ToolHaeryong ||
			frame.Source != "library" || frame.Data != nil || strings.Contains(frame.Cursor, "fixture-epoch") {
			t.Fatalf("expected content-free %s: %+v, %v", kind, frame, err)
		}
		return frame.Cursor
	}
	sub := subscribe("")
	cursor := next(sub, "snapshot")
	if cursor == "" {
		t.Fatal("initial snapshot had no Gul cursor")
	}
	f.producer.Change("library.invalidated")
	lastEvent := next(sub, "event")
	replay := subscribe(cursor)
	if got := next(replay, "event"); got != lastEvent {
		t.Fatalf("replayed event cursor %q, want %q", got, lastEvent)
	}
	f.producer.Change("resync.required")
	next(sub, "resync")
	next(sub, "snapshot")
	stale := subscribe(lastEvent)
	next(stale, "resync")
	next(stale, "snapshot")
}

func TestLibraryHostContextStreamingBackpressureAndClose(t *testing.T) {
	f := startLibraryFixture(t, true, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	openedResponse, err := f.request(ctx, http.MethodPost, api.LibraryPrefix+"Open", f.openPayload(t))
	if err != nil {
		t.Fatal(err)
	}
	var opened router.RenderSession
	err = json.NewDecoder(openedResponse.Body).Decode(&opened)
	_ = openedResponse.Body.Close()
	if err != nil || openedResponse.StatusCode != http.StatusCreated || opened.Session == "" {
		t.Fatalf("open: %d, %v", openedResponse.StatusCode, err)
	}
	target, err := f.host.cockpitTools.resolveLibrary(ctx, domain.ToolHaeryong, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Service.CloseIdleConnections()
	binding, _, err := f.host.cockpitTools.binding(target.Registration)
	if err != nil {
		t.Fatal(err)
	}
	owner := f.session.Session.PrincipalRef
	cleanupTarget := binding.clientTarget(target.Service)
	handle := serviceclient.RenderHandle(opened.Version, opened.Session)
	checkHandle := func(want bool) {
		t.Helper()
		tracked, err := f.host.store.Auth().OwnsPrincipalHandle(ctx, owner, cleanupTarget, handle)
		if err != nil || tracked != want {
			t.Fatalf("tracked handle = %v, want %v, err %v", tracked, want, err)
		}
	}
	checkHandle(true)

	observed, release := make(chan struct{}), make(chan struct{})
	f.producer.PauseContextAfterPrefix(func(ctx context.Context) {
		close(observed)
		select {
		case <-release:
		case <-ctx.Done():
		}
	})
	payload := bytes.Repeat([]byte{'a'}, 9<<20)
	payload[0], payload[len(payload)-1] = '"', '"'
	sum := sha256.Sum256(payload)
	input := router.LibraryContextRequest{RenderRequest: router.RenderRequest{Version: opened.Version, Session: opened.Session},
		Document: fixturerenderer.DocumentID, Page: "페이지.html", Instance: "fixture-render-instance", Digest: hex.EncodeToString(sum[:])}
	stage := func(body io.Reader) (*http.Response, error) {
		metadata, _ := json.Marshal(input)
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, f.host.LibraryOrigin()+api.LibraryPrefix+"ContextStage", body)
		if err != nil {
			return nil, err
		}
		request.Header.Set(api.LibraryGrantHeader, f.grant)
		request.Header.Set("Origin", f.host.LibraryOrigin())
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set(api.LibraryContextHeader, url.PathEscape(string(metadata)))
		return f.http.Do(request)
	}
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	type outcome struct {
		ref    string
		digest string
		status int
		err    error
	}
	result := make(chan outcome, 1)
	go func() {
		response, err := stage(reader)
		if err != nil {
			result <- outcome{err: err}
			return
		}
		defer response.Body.Close()
		var receipt struct {
			Ref    string `json:"context_ref"`
			Digest string `json:"bytes_sha256"`
		}
		err = json.NewDecoder(response.Body).Decode(&receipt)
		result <- outcome{receipt.Ref, receipt.Digest, response.StatusCode, err}
	}()
	wrote := make(chan error, 1)
	go func() {
		_, err := writer.Write(payload[:1])
		wrote <- err
	}()
	select {
	case <-observed: // The UDS receiver got one byte while the rest was still withheld.
	case premature := <-result:
		t.Fatalf("upload ended before reaching producer: %+v", premature)
	case <-ctx.Done():
		t.Fatal("producer waited for the entire upload")
	}
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	go func() {
		_, err := writer.Write(payload[1:])
		_ = writer.CloseWithError(err)
		wrote <- err
	}()
	select {
	case err := <-wrote:
		t.Fatalf("upload bypassed slow producer backpressure: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	receipt := <-result
	if receipt.err != nil || receipt.status != http.StatusCreated || receipt.ref == "" || receipt.digest != input.Digest {
		t.Fatalf("streamed upload: %+v", receipt)
	}
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	f.producer.PauseContextAfterPrefix(nil)
	call := func(operation string, input any, want int) {
		t.Helper()
		raw, _ := json.Marshal(input)
		response, err := f.request(ctx, http.MethodPost, api.LibraryPrefix+operation, string(raw))
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("%s = %d, want %d", operation, response.StatusCode, want)
		}
	}
	proof := input
	proof.Ref = receipt.ref
	call("Context", proof, http.StatusNotModified)
	call("Close", input.RenderRequest, http.StatusNoContent)
	checkHandle(false)
	oldBusiness := f.producer.Counts().Business
	call("Context", proof, http.StatusForbidden)
	// Allow the 2/s session mutation budget to refill after ContextStage #1 so
	// the closed-session check tests router 403 rather than rate limiting.
	f.boundaryClock.Advance(600 * time.Millisecond)
	response, err := stage(bytes.NewReader(payload[:2]))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusForbidden || f.producer.Counts().Business != oldBusiness {
		t.Fatalf("closed render could stage or prove Context: %d, producer requests %d -> %d",
			response.StatusCode, oldBusiness, f.producer.Counts().Business)
	}
}

func TestLibraryHostConsoleLoopback(t *testing.T) {
	f := startLibraryFixture(t, true, nil)
	path := "/api/v1/versions/" + fixturerenderer.VersionID + "/reading-position"
	invoke := func(endpoint string, payload any, expected int) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		resp, err := f.request(t.Context(), http.MethodPost, endpoint, string(raw))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != expected {
			t.Fatalf("%s: HTTP %d, want %d", endpoint, resp.StatusCode, expected)
		}
	}
	before := f.producer.Counts()
	for _, endpoint := range []string{api.LibraryConsoleIdentityPath, api.LibraryConsoleEventsPath} {
		invoke(endpoint, map[string]any{}, 403)
	}
	invoke(api.LibraryConsolePath, router.ConsoleRequest{Method: "GET", Path: "/api/v1/jobs"}, 403)
	invoke(api.LibraryConsolePath, router.ConsoleRequest{Method: "GET", Path: path, Workspace: "wrong-workspace"}, 403)
	invoke(api.LibraryConsolePath, router.ConsoleRequest{Method: "PUT", Path: path}, 403)
	if f.producer.Counts().Business != before.Business {
		t.Fatal("denied console request reached producer")
	}
	for _, passive := range []bool{false, true} {
		invoke(api.LibraryConsolePath, router.ConsoleRequest{Method: "GET", Path: path, Passive: passive}, 200)
	}
	count := f.producer.Counts()
	if count.PassiveReads != before.PassiveReads+2 {
		t.Fatal("logical read lost its server-owned passive marker")
	}
	invoke(api.LibrarySavePositionPath, router.SaveReadingPosition{Version: fixturerenderer.VersionID, Page: "index.html",
		Key: "10000000-0000-0000-0000-000000000001", IfNoneMatch: "*"}, 200)
	if f.producer.Counts().PositionWrites != before.PositionWrites+1 {
		t.Fatal("typed save missed producer")
	}
}

func TestLibraryHostProxyUsesPrincipalOwnershipWithoutAuthCookie(t *testing.T) {
	f := startLibraryFixture(t, false, nil)
	contentSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get(api.LibraryGrantHeader) != "" {
			http.Error(w, "leaked credentials", http.StatusBadRequest)
			return
		}
		if r.Header.Get("Aquarium-Origin") != "local" || r.Header.Get("Aquarium-Shell-Origin") != f.host.LibraryOrigin() {
			http.Error(w, "missing aquarium origin", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/__haeryong/loader.js" {
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = io.WriteString(w, "/* loader */")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<html>fixture page</html>")
	}))
	defer contentSrv.Close()
	f.producer.Wire(f.host.LibraryOrigin(), "", [2]string{contentSrv.URL, ""}, [2]string{contentSrv.URL, ""})

	sandboxClient := &http.Client{Timeout: 5 * time.Second}
	fetchSandbox := func(targetURL string) (int, http.Header) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, targetURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", "null")
		req.Header.Set("Sec-Fetch-Dest", "iframe")
		resp, err := sandboxClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, resp.Header
	}

	// Prior to Open, unauthenticated /__haeryong/loader.js must fail closed (403).
	if status, _ := fetchSandbox(f.host.LibraryOrigin() + "/__haeryong/loader.js"); status != http.StatusForbidden {
		t.Fatalf("tokenless loader authorized before open: status=%d", status)
	}

	res, err := f.request(t.Context(), http.MethodPost, api.LibraryPrefix+"Open", f.openPayload(t))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil || res.StatusCode != http.StatusCreated {
		t.Fatalf("open status=%d err=%v body=%s", res.StatusCode, err, raw)
	}
	var opened router.RenderSession
	if err := json.Unmarshal(raw, &opened); err != nil || opened.ContentBaseURL == "" {
		t.Fatalf("decode open: %v body=%s", err, raw)
	}

	// Unauthenticated iframe subrequests on the real Host (no cookies or
	// X-Gul-Library-Grant) must still resolve UDS binding & principal ownership.
	if status, hdr := fetchSandbox(f.host.LibraryOrigin() + opened.EntryURL); status != http.StatusOK ||
		hdr.Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(hdr.Get("Content-Security-Policy"), "sandbox ") {
		t.Fatalf("real-host render proxy failed: status=%d headers=%v", status, hdr)
	}
	if status, _ := fetchSandbox(f.host.LibraryOrigin() + "/__haeryong/loader.js"); status != http.StatusOK {
		t.Fatalf("real-host loader proxy failed: status=%d", status)
	}

	// Revoking the owning Gul session immediately invalidates proxy and loader ownership.
	if err := f.host.Boundary.Sessions.Revoke(t.Context(), f.session.Token); err != nil {
		t.Fatal(err)
	}
	if status, _ := fetchSandbox(f.host.LibraryOrigin() + opened.EntryURL); status != http.StatusForbidden {
		t.Fatalf("revoked session still authorized proxy: status=%d", status)
	}
	if status, _ := fetchSandbox(f.host.LibraryOrigin() + "/__haeryong/loader.js"); status != http.StatusForbidden {
		t.Fatalf("revoked session still authorized loader: status=%d", status)
	}
}

func TestValidLibraryViewQueryAllowsDraftIDExclusive(t *testing.T) {
	const id = "10000000-0000-0000-0000-000000000001"
	const id2 = "10000000-0000-0000-0000-000000000002"
	if !validLibraryViewQuery(url.Values{"draft_id": {id}, "page": {"index.html"}}) {
		t.Fatal("valid draft_id query rejected")
	}
	if validLibraryViewQuery(url.Values{"draft_id": {id}, "version_id": {id2}, "document_id": {id}}) {
		t.Fatal("mixed draft_id and version_id query accepted")
	}
}
