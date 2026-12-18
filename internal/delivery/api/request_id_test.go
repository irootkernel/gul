package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/logging"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/storage"
)

func readLogRecords(t *testing.T, dir string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "gul.log"))
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("invalid json log line %q: %v", line, err)
		}
		out = append(out, entry)
	}
	return out
}

func TestObserveHTTPMintingAndHTTPRejectedCorrelation(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	logDir := filepath.Join(base, "logs")
	logger, err := logging.Open(logDir)
	if err != nil {
		t.Fatal(err)
	}
	statuses := []int{401, 403, 404, 409, 410, 429, 503}

	var seenInnerIDs []string
	inner := ObserveHTTP(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := RequestID(r.Context())
		seenInnerIDs = append(seenInnerIDs, id)
		status := 404
		for _, candidate := range statuses {
			if strings.Contains(r.URL.Path, strconv.Itoa(candidate)) {
				status = candidate
				break
			}
		}
		switch status {
		case 401:
			ObserveRejection(r.Context(), "session_required", "session_missing", "remote")
		case 403:
			ObserveRejection(r.Context(), "permission_denied", "forbidden_ingress", "local")
		case 404:
			ObserveRejection(r.Context(), "not_found", "missing_target", "desktop_library")
		case 409:
			ObserveRejection(r.Context(), "conflict", "stale_revision", "remote")
		case 410:
			ObserveRejection(r.Context(), "gone", "ticket_expired", "remote")
		case 429:
			ObserveRejection(r.Context(), "rate_limited", "budget_exceeded", "remote")
		case 503:
			ObserveRejection(r.Context(), "unavailable", "provider_offline", "local")
		}
		w.WriteHeader(status)
	}))
	outer := ObserveHTTP(logger, inner)

	headerIDs := make([]string, len(statuses))
	for i, status := range statuses {
		req := httptest.NewRequest(http.MethodPost, "/private/"+strconv.Itoa(status)+"?token=top-secret-canary&cookie=bad", nil)
		req.Host = "evil-host.example.ts.net:8443"
		rec := httptest.NewRecorder()
		outer.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("status=%d got %d", status, rec.Code)
		}
		reqID := rec.Header().Get(RequestIDHeader)
		if reqID == "" {
			t.Fatalf("missing %s on status %d", RequestIDHeader, status)
		}
		if seenInnerIDs[i] != reqID {
			t.Fatalf("nested ObserveHTTP reminted id: outer=%s inner=%s", reqID, seenInnerIDs[i])
		}
		headerIDs[i] = reqID
	}

	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(logDir, "gul.log"))
	if err != nil {
		t.Fatal(err)
	}
	rawText := string(raw)
	for _, forbidden := range []string{"top-secret-canary", "cookie=bad", "evil-host.example.ts.net", "/private/"} {
		if strings.Contains(rawText, forbidden) {
			t.Fatalf("http.rejected leaked %q: %s", forbidden, rawText)
		}
	}

	entries := readLogRecords(t, logDir)
	if len(entries) != len(statuses) {
		t.Fatalf("expected %d http.rejected records, got %d: %v", len(statuses), len(entries), entries)
	}
	for i, entry := range entries {
		if entry["event"] != string(logging.HTTPRejected) {
			t.Fatalf("unexpected event: %v", entry)
		}
		if int(entry["status"].(float64)) != statuses[i] {
			t.Fatalf("status mismatch at %d: %v", i, entry["status"])
		}
		if entry["request_id"] != headerIDs[i] {
			t.Fatalf("request_id mismatch at %d: header=%s log=%v", i, headerIDs[i], entry["request_id"])
		}
		if entry["route_pattern"] != "/unmatched" {
			t.Fatalf("unexpected route_pattern: %v", entry["route_pattern"])
		}
	}
}

func TestSettingsValidationErrorDetails(t *testing.T) {
	ctx := t.Context()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(ctx, filepath.Join(root, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Auth().CreateAccount(ctx, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	store, err := config.Open(root, config.Record{Port: 17423})
	if err != nil {
		t.Fatal(err)
	}
	localOrigin := "https://127.0.0.1:17423"
	accounts := auth.NewService(db.Auth())
	grant, err := accounts.GrantLocalSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.FirstRunSetup(ctx, grant, []byte("isolated settings validation fixture")); err != nil {
		t.Fatal(err)
	}
	boundary, err := NewBrowserBoundary(accounts, auth.NewSessions(db.Auth()), localOrigin, "https://gul.example.ts.net")
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := boundary.Sessions.Issue(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	core := app.NewCore(app.Dependencies{Authorization: boundary, Persistence: db})
	if err := core.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer core.Stop(context.Background())

	settingsHandler := &SettingsHandler{
		Core:    core,
		Service: &settings.Service{Store: store},
		ValidatePort: func(port int) (string, bool) {
			if port == 17423 || port == 17425 {
				return "reserved_port", false
			}
			return "", true
		},
	}
	routes, err := NewAuthenticatedRoutes(boundary, FeatureHandlers{Settings: settingsHandler})
	if err != nil {
		t.Fatal(err)
	}
	budgetNow := time.Now()
	boundary.now = func() time.Time { return budgetNow }
	client := gulv2connect.NewSettingsServiceClient(registryHTTPClient(func(r *http.Request) (*http.Response, error) {
		budgetNow = budgetNow.Add(time.Second)
		r.TLS = &tls.ConnectionState{}
		r.RemoteAddr = "127.0.0.1:12345"
		r.Host = r.URL.Host
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		return w.Result(), nil
	}), localOrigin)
	req := func(r connect.AnyRequest) {
		r.Header().Set("Origin", localOrigin)
		r.Header().Set(BrowserHeader, "1")
		browserFetchMetadata(r.Header())
		r.Header().Set("Cookie", SessionCookie+"="+credentials.Token)
		r.Header().Set(CSRFHeader, credentials.CSRF)
		r.Header().Set(DesktopHeader, boundary.GrantNativeDesktop())
	}

	getReq := connect.NewRequest(&pb.SettingsServiceGetRequest{})
	req(getReq)
	got, err := client.Get(ctx, getReq)
	if err != nil {
		t.Fatal(err)
	}

	updPort := connect.NewRequest(&pb.SettingsServiceUpdateRequest{
		ExpectedRevision: got.Msg.GetRevision(),
		Port:             new(uint32(70000)),
	})
	req(updPort)
	_, err = client.Update(ctx, updPort)
	assertValidationDetail(t, err, "port", "invalid_port")

	updReservedPort := connect.NewRequest(&pb.SettingsServiceUpdateRequest{
		ExpectedRevision: got.Msg.GetRevision(),
		Port:             new(uint32(17423)),
	})
	req(updReservedPort)
	_, err = client.Update(ctx, updReservedPort)
	assertValidationDetail(t, err, "port", "reserved_port")

	updHost := connect.NewRequest(&pb.SettingsServiceUpdateRequest{
		ExpectedRevision: got.Msg.GetRevision(),
		TailnetHost:      new("http://bad"),
	})
	req(updHost)
	_, err = client.Update(ctx, updHost)
	assertValidationDetail(t, err, "tailnet_host", "invalid_tailnet_host")

	longDir := filepath.Join(root, "socket-"+strings.Repeat("a", 96))
	if err := os.MkdirAll(longDir, 0700); err != nil {
		t.Fatal(err)
	}
	toolsReq := connect.NewRequest(&pb.ListToolsRequest{})
	req(toolsReq)
	toolsResp, err := client.ListTools(ctx, toolsReq)
	if err != nil {
		t.Fatal(err)
	}

	saveHaepari := connect.NewRequest(&pb.SaveToolRequest{
		ExpectedRevision: toolsResp.Msg.GetRevision(),
		Registration: &pb.ToolRegistration{
			ToolId:  string(domain.ToolHaepari),
			Enabled: true,
			Locator: &pb.ToolLocator{Kind: domain.LocatorRoot, Path: longDir},
			Pin:     &pb.ToolIdentityPin{Kind: "protocol-range", Min: "2", Max: "3", InstallationId: "installation"},
		},
	})
	req(saveHaepari)
	_, err = client.SaveTool(ctx, saveHaepari)
	assertValidationDetail(t, err, "locator.path", "haepari_socket_path_too_long")

	saveSorage := connect.NewRequest(&pb.SaveToolRequest{
		ExpectedRevision: toolsResp.Msg.GetRevision(),
		Registration: &pb.ToolRegistration{
			ToolId:  string(domain.ToolSorage),
			Enabled: true,
			Locator: &pb.ToolLocator{Kind: domain.LocatorRoot, Path: longDir},
			Pin:     &pb.ToolIdentityPin{Kind: "digest", Value: "sha256:" + strings.Repeat("a", 64)},
		},
	})
	req(saveSorage)
	_, err = client.SaveTool(ctx, saveSorage)
	assertValidationDetail(t, err, "locator.path", "sorage_socket_path_too_long")
}

func assertValidationDetail(t *testing.T, err error, wantField, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error for %s=%s, got nil", wantField, wantCode)
	}
	ce, ok := err.(*connect.Error)
	if !ok {
		t.Fatalf("expected *connect.Error, got %T (%v)", err, err)
	}
	if ce.Code() != connect.CodeInvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v (%v)", ce.Code(), ce)
	}
	for _, d := range ce.Details() {
		msg, derr := d.Value()
		if derr != nil {
			continue
		}
		if sv, ok := msg.(*pb.SettingsValidationError); ok {
			if sv.GetField() != wantField || sv.GetCode() != wantCode {
				t.Fatalf("validation detail = (%q,%q), want (%q,%q)", sv.GetField(), sv.GetCode(), wantField, wantCode)
			}
			return
		}
	}
	t.Fatalf("missing SettingsValidationError detail for %s=%s on %v", wantField, wantCode, ce)
}

func TestProtectLibraryAndCockpitWatchCorrelation(t *testing.T) {
	ctx := t.Context()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	logDir := filepath.Join(base, "logs")
	logger, err := logging.Open(logDir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(ctx, filepath.Join(base, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Auth().CreateAccount(ctx, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	accounts := auth.NewService(db.Auth())
	grant, err := accounts.GrantLocalSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.FirstRunSetup(ctx, grant, []byte("isolated library/watch correlation fixture")); err != nil {
		t.Fatal(err)
	}
	localOrigin := "https://127.0.0.1:17424"
	libraryOrigin := "http://127.0.0.1:17426"
	boundary, err := NewBrowserBoundary(accounts, auth.NewSessions(db.Auth()), localOrigin)
	if err != nil {
		t.Fatal(err)
	}
	boundary.ConfigureLibrary(libraryOrigin)
	credentials, err := boundary.Sessions.Issue(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}

	// 1. ProtectLibrary auth rejection logs ingress_class="desktop_library" (normalized from "desktop-library")
	// and exact route_pattern + request_id header.
	libHandler := ObserveHTTP(logger, boundary.ProtectLibrary(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), false))
	libReq := httptest.NewRequest(http.MethodPost, libraryOrigin+LibraryPrefix+"ReadBootstrap", strings.NewReader("{}"))
	libReq.RemoteAddr = "127.0.0.1:12345"
	libReq.Host = "127.0.0.1:17426"
	libReq.Header.Set("Origin", libraryOrigin)
	browserFetchMetadata(libReq.Header)
	libRec := httptest.NewRecorder()
	libHandler.ServeHTTP(libRec, libReq)
	if libRec.Code != http.StatusUnauthorized {
		t.Fatalf("ProtectLibrary missing grant = %d", libRec.Code)
	}
	libReqID := libRec.Header().Get(RequestIDHeader)
	if libReqID == "" || libRec.Header().Get(ErrorCodeHeader) != "unauthenticated" || libRec.Header().Get(ErrorReasonHeader) != "library_grant_unauthenticated" {
		t.Fatalf("missing Library rejection headers: %v", libRec.Header())
	}

	// 2. cockpitWatch with nil broker logs ObserveRejection code="unavailable", request_id matches header.
	routes, err := NewAuthenticatedRoutes(boundary, FeatureHandlers{})
	if err != nil {
		t.Fatal(err)
	}
	watchHandler := ObserveHTTP(logger, routes)
	watchReq := httptest.NewRequest(http.MethodPost, localOrigin+cockpitWatchPath, strings.NewReader(`{"focus":"visible"}`))
	watchReq.TLS = &tls.ConnectionState{}
	watchReq.RemoteAddr = "127.0.0.1:12345"
	watchReq.Host = "127.0.0.1:17424"
	watchReq.Header.Set("Origin", localOrigin)
	watchReq.Header.Set(BrowserHeader, "1")
	browserFetchMetadata(watchReq.Header)
	watchReq.Header.Set("Content-Type", "application/json")
	watchReq.Header.Set("Cookie", SessionCookie+"="+credentials.Token)
	watchReq.Header.Set(CSRFHeader, credentials.CSRF)
	watchRec := httptest.NewRecorder()
	watchHandler.ServeHTTP(watchRec, watchReq)
	if watchRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("cockpitWatch nil broker = %d", watchRec.Code)
	}
	watchReqID := watchRec.Header().Get(RequestIDHeader)
	if watchReqID == "" || watchRec.Header().Get(ErrorCodeHeader) != "unavailable" || watchRec.Header().Get(ErrorReasonHeader) != "unavailable" {
		t.Fatalf("missing Watch rejection headers: %v", watchRec.Header())
	}

	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	entries := readLogRecords(t, logDir)
	if len(entries) != 2 {
		t.Fatalf("expected 2 http.rejected records, got %d: %v", len(entries), entries)
	}
	if entries[0]["request_id"] != libReqID || entries[0]["ingress_class"] != "desktop_library" || entries[0]["route_pattern"] != LibraryPrefix+"ReadBootstrap" {
		t.Fatalf("unexpected Library log record: %v", entries[0])
	}
	if entries[1]["request_id"] != watchReqID || entries[1]["ingress_class"] != "local" || entries[1]["route_pattern"] != cockpitWatchPath || entries[1]["code"] != "unavailable" {
		t.Fatalf("unexpected Watch log record: %v", entries[1])
	}
}

type failingFlushWriter struct {
	httptest.ResponseRecorder
	flushErr error
}

func (w *failingFlushWriter) FlushError() error {
	return w.flushErr
}

func TestStatusRecorderFlushErrorAndBoundaryAuthAndCockpitRejections(t *testing.T) {
	// 1. R10: statusRecorder preserves FlushError() through http.ResponseController.
	wantErr := errors.New("flush failed")
	fw := &failingFlushWriter{ResponseRecorder: *httptest.NewRecorder(), flushErr: wantErr}
	h := ObserveHTTP(nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).Flush(); !errors.Is(err, wantErr) {
			t.Fatalf("FlushError lost through ObserveHTTP: got %v, want %v", err, wantErr)
		}
	}))
	h.ServeHTTP(fw, httptest.NewRequest(http.MethodGet, "/", nil))

	// 2. R14 + R15: desktop CSRF denial preserves ingress_class="desktop", closed-DB Bind preserves 503 reason,
	// and ListWorktrees/ListWorkspaceRefs call ObserveRejection on failure.
	ctx := t.Context()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	logDir := filepath.Join(base, "logs")
	logger, err := logging.Open(logDir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(ctx, filepath.Join(base, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Auth().CreateAccount(ctx, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	accounts := auth.NewService(db.Auth())
	grant, err := accounts.GrantLocalSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.FirstRunSetup(ctx, grant, []byte("isolated R14 R15 fixture")); err != nil {
		t.Fatal(err)
	}
	localOrigin := "https://127.0.0.1:17424"
	boundary, err := NewBrowserBoundary(accounts, auth.NewSessions(db.Auth()), localOrigin)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := boundary.Sessions.Issue(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	routes, err := NewAuthenticatedRoutes(boundary, FeatureHandlers{Cockpit: &router.Router{}})
	if err != nil {
		t.Fatal(err)
	}
	obs := ObserveHTTP(logger, routes)

	// R14a: desktop header present + wrong CSRF -> ingress_class="desktop"
	csrfReq := httptest.NewRequest(http.MethodPost, localOrigin+cockpitListWorktreesPath, strings.NewReader(`{}`))
	csrfReq.TLS = &tls.ConnectionState{}
	csrfReq.RemoteAddr = "127.0.0.1:12345"
	csrfReq.Host = "127.0.0.1:17424"
	csrfReq.Header.Set("Origin", localOrigin)
	csrfReq.Header.Set(BrowserHeader, "1")
	browserFetchMetadata(csrfReq.Header)
	csrfReq.Header.Set("Cookie", SessionCookie+"="+credentials.Token)
	csrfReq.Header.Set(DesktopHeader, boundary.GrantNativeDesktop())
	csrfReq.Header.Set(CSRFHeader, "wrong-csrf")
	csrfRec := httptest.NewRecorder()
	obs.ServeHTTP(csrfRec, csrfReq)
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("desktop wrong CSRF = %d", csrfRec.Code)
	}

	// R15: ListWorktrees + ListWorkspaceRefs router failure calls ObserveRejection cleanly.
	wtReq := httptest.NewRequest(http.MethodPost, localOrigin+cockpitListWorktreesPath, strings.NewReader(`{"tool":"podway","workspace":"ws"}`))
	wtReq.TLS = &tls.ConnectionState{}
	wtReq.RemoteAddr = "127.0.0.1:12345"
	wtReq.Host = "127.0.0.1:17424"
	wtReq.Header.Set("Origin", localOrigin)
	wtReq.Header.Set(BrowserHeader, "1")
	browserFetchMetadata(wtReq.Header)
	wtReq.Header.Set("Content-Type", "application/json")
	wtReq.Header.Set("Cookie", SessionCookie+"="+credentials.Token)
	wtReq.Header.Set(CSRFHeader, credentials.CSRF)
	wtRec := httptest.NewRecorder()
	obs.ServeHTTP(wtRec, wtReq)
	if wtRec.Code != http.StatusForbidden || wtRec.Header().Get(ErrorCodeHeader) != "denied" || wtRec.Header().Get(ErrorReasonHeader) != "permission_denied" {
		t.Fatalf("ListWorktrees missed ObserveRejection: status=%d headers=%v", wtRec.Code, wtRec.Header())
	}

	refsReq := httptest.NewRequest(http.MethodPost, localOrigin+cockpitListWorkspaceRefsPath, strings.NewReader(`{}`))
	refsReq.TLS = &tls.ConnectionState{}
	refsReq.RemoteAddr = "127.0.0.1:12345"
	refsReq.Host = "127.0.0.1:17424"
	refsReq.Header.Set("Origin", localOrigin)
	refsReq.Header.Set(BrowserHeader, "1")
	browserFetchMetadata(refsReq.Header)
	refsReq.Header.Set("Content-Type", "application/json")
	refsReq.Header.Set("Cookie", SessionCookie+"="+credentials.Token)
	refsReq.Header.Set(CSRFHeader, credentials.CSRF)
	refsRec := httptest.NewRecorder()
	obs.ServeHTTP(refsRec, refsReq)
	if refsRec.Code != http.StatusForbidden || refsRec.Header().Get(ErrorCodeHeader) != "denied" || refsRec.Header().Get(ErrorReasonHeader) != "permission_denied" {
		t.Fatalf("ListWorkspaceRefs missed ObserveRejection: status=%d headers=%v", refsRec.Code, refsRec.Header())
	}

	// Saturate 128 session slots and verify LibraryConsole and LibraryPanel return HTTP 503 with session_capacity_exceeded.
	capReleases := make([]func(), 0, 128)
	for i := range 128 {
		_, rel, bindErr := boundary.Sessions.Bind(ctx, credentials.Token, false)
		if bindErr != nil {
			t.Fatalf("failed saturating lease %d: %v", i, bindErr)
		}
		capReleases = append(capReleases, rel)
	}
	releaseCaps := func() {
		for _, rel := range capReleases {
			rel()
		}
		capReleases = nil
	}
	sendBrowserPost := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, localOrigin+path, strings.NewReader(`{}`))
		req.TLS = &tls.ConnectionState{}
		req.RemoteAddr = "127.0.0.1:12345"
		req.Host = "127.0.0.1:17424"
		req.Header.Set("Origin", localOrigin)
		req.Header.Set(BrowserHeader, "1")
		browserFetchMetadata(req.Header)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Cookie", SessionCookie+"="+credentials.Token)
		req.Header.Set(CSRFHeader, credentials.CSRF)
		rec := httptest.NewRecorder()
		obs.ServeHTTP(rec, req)
		return rec
	}
	consoleCapRec := sendBrowserPost(LibraryConsoleIdentityPath)
	panelCapRec := sendBrowserPost(LibraryPanelPrefix + "GetConfigurationOutcome")
	releaseCaps()
	if consoleCapRec.Code != http.StatusServiceUnavailable || consoleCapRec.Header().Get(ErrorReasonHeader) != "session_capacity_exceeded" {
		t.Fatalf("LibraryConsole capacity exceeded misclassified: status=%d headers=%v body=%s", consoleCapRec.Code, consoleCapRec.Header(), consoleCapRec.Body.String())
	}
	if panelCapRec.Code != http.StatusServiceUnavailable || panelCapRec.Header().Get(ErrorReasonHeader) != "session_capacity_exceeded" {
		t.Fatalf("LibraryPanel capacity exceeded misclassified: status=%d headers=%v body=%s", panelCapRec.Code, panelCapRec.Header(), panelCapRec.Body.String())
	}

	// R14b + R24: closing DB before Bind yields HTTP 503 with session_unavailable across Connect, LibraryConsole, and LibraryPanel.
	_ = db.Close()
	dbRec := sendBrowserPost(cockpitListWorkspaceRefsPath)
	consoleDBRec := sendBrowserPost(LibraryConsoleIdentityPath)
	panelDBRec := sendBrowserPost(LibraryPanelPrefix + "GetConfigurationOutcome")
	if dbRec.Code != http.StatusServiceUnavailable || dbRec.Header().Get(ErrorReasonHeader) != "session_unavailable" {
		t.Fatalf("Bind storage failure misclassified: status=%d headers=%v", dbRec.Code, dbRec.Header())
	}
	if consoleDBRec.Code != http.StatusServiceUnavailable || consoleDBRec.Header().Get(ErrorReasonHeader) != "session_unavailable" {
		t.Fatalf("LibraryConsole DB failure misclassified: status=%d headers=%v body=%s", consoleDBRec.Code, consoleDBRec.Header(), consoleDBRec.Body.String())
	}
	if panelDBRec.Code != http.StatusServiceUnavailable || panelDBRec.Header().Get(ErrorReasonHeader) != "session_unavailable" {
		t.Fatalf("LibraryPanel DB failure misclassified: status=%d headers=%v body=%s", panelDBRec.Code, panelDBRec.Header(), panelDBRec.Body.String())
	}

	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	entries := readLogRecords(t, logDir)
	if len(entries) != 8 {
		t.Fatalf("expected 8 log entries, got %d: %v", len(entries), entries)
	}
	if entries[0]["ingress_class"] != "desktop" || entries[0]["reason"] != "csrf_denied" {
		t.Fatalf("desktop CSRF ingress_class lost: %v", entries[0])
	}
	for _, check := range []struct {
		idx    int
		reqID  string
		reason string
	}{
		{3, consoleCapRec.Header().Get(RequestIDHeader), "session_capacity_exceeded"},
		{4, panelCapRec.Header().Get(RequestIDHeader), "session_capacity_exceeded"},
		{6, consoleDBRec.Header().Get(RequestIDHeader), "session_unavailable"},
		{7, panelDBRec.Header().Get(RequestIDHeader), "session_unavailable"},
	} {
		if entries[check.idx]["request_id"] != check.reqID || int(entries[check.idx]["status"].(float64)) != 503 || entries[check.idx]["reason"] != check.reason {
			t.Fatalf("entry %d mismatch: got %v want reqID=%s status=503 reason=%s", check.idx, entries[check.idx], check.reqID, check.reason)
		}
	}
}

func TestProtectLibraryBindGrantCapacityExceededLogs503(t *testing.T) {
	ctx := t.Context()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	logDir := filepath.Join(base, "logs")
	logger, err := logging.Open(logDir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(ctx, filepath.Join(base, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Auth().CreateAccount(ctx, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	accounts := auth.NewService(db.Auth())
	setupGrant, err := accounts.GrantLocalSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.FirstRunSetup(ctx, setupGrant, []byte("isolated capacity fixture")); err != nil {
		t.Fatal(err)
	}
	localOrigin := "https://127.0.0.1:17424"
	libraryOrigin := "http://127.0.0.1:17426"
	boundary, err := NewBrowserBoundary(accounts, auth.NewSessions(db.Auth()), localOrigin)
	if err != nil {
		t.Fatal(err)
	}
	boundary.ConfigureLibrary(libraryOrigin)
	credentials, err := boundary.Sessions.Issue(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}

	// Issue a valid desktop Library grant directly for the session.
	grantSecret := auth.NewSecret()
	grantObj, err := boundary.Sessions.Grant(context.Background())
	if err != nil {
		// Sessions.Grant requires bound context; bind once to mint grant cleanly.
		boundCtx, releaseOnce, bindErr := boundary.Sessions.Bind(ctx, credentials.Token, false)
		if bindErr != nil {
			t.Fatal(bindErr)
		}
		grantObj, err = boundary.Sessions.Grant(boundCtx)
		releaseOnce()
		if err != nil {
			t.Fatal(err)
		}
	}
	boundary.mu.Lock()
	boundary.libraryGrants = map[string]libraryGrant{
		auth.SecretDigest(grantSecret): {session: grantObj, expires: time.Now().Add(time.Minute), workspace: "ws"},
	}
	boundary.mu.Unlock()

	// Saturate all 128 active session slots so BindGrant fails with auth.ErrSessionCapacity.
	releases := make([]func(), 0, 128)
	for i := range 128 {
		_, rel, bindErr := boundary.Sessions.Bind(ctx, credentials.Token, false)
		if bindErr != nil {
			t.Fatalf("failed saturating lease %d: %v", i, bindErr)
		}
		releases = append(releases, rel)
	}
	defer func() {
		for _, rel := range releases {
			if rel != nil {
				rel()
			}
		}
	}()

	handler := ObserveHTTP(logger, boundary.ProtectLibrary(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), false))
	req := httptest.NewRequest(http.MethodPost, libraryOrigin+LibraryPrefix+"ReadBootstrap", strings.NewReader("{}"))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Host = "127.0.0.1:17426"
	req.Header.Set("Origin", libraryOrigin)
	browserFetchMetadata(req.Header)
	req.Header.Set(LibraryGrantHeader, grantSecret)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("BindGrant capacity exceeded = %d, want 503", rec.Code)
	}
	if rec.Header().Get(ErrorCodeHeader) != "unavailable" || rec.Header().Get(ErrorReasonHeader) != "session_capacity_exceeded" {
		t.Fatalf("unexpected capacity headers: %v", rec.Header())
	}
	capReqID := rec.Header().Get(RequestIDHeader)

	// R24: Free capacity slots, close storage DB, and verify BindGrant distinguishes DB failure (session_unavailable).
	releases[0]()
	releases[0] = nil
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	dbReq := httptest.NewRequest(http.MethodPost, libraryOrigin+LibraryPrefix+"ReadBootstrap", strings.NewReader("{}"))
	dbReq.RemoteAddr = "127.0.0.1:12345"
	dbReq.Host = "127.0.0.1:17426"
	dbReq.Header.Set("Origin", libraryOrigin)
	browserFetchMetadata(dbReq.Header)
	dbReq.Header.Set(LibraryGrantHeader, grantSecret)
	dbRec := httptest.NewRecorder()
	handler.ServeHTTP(dbRec, dbReq)
	if dbRec.Code != http.StatusServiceUnavailable || dbRec.Header().Get(ErrorCodeHeader) != "unavailable" || dbRec.Header().Get(ErrorReasonHeader) != "session_unavailable" {
		t.Fatalf("BindGrant DB failure misclassified: status=%d headers=%v", dbRec.Code, dbRec.Header())
	}
	dbReqID := dbRec.Header().Get(RequestIDHeader)

	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	entries := readLogRecords(t, logDir)
	if len(entries) != 2 ||
		entries[0]["request_id"] != capReqID || int(entries[0]["status"].(float64)) != 503 || entries[0]["reason"] != "session_capacity_exceeded" ||
		entries[1]["request_id"] != dbReqID || int(entries[1]["status"].(float64)) != 503 || entries[1]["reason"] != "session_unavailable" {
		t.Fatalf("unexpected http.rejected logs: %v", entries)
	}
}
