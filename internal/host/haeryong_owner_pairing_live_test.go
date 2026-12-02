package host

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
)

const haeryongLiveProfile = "gul-e20-t3"
const haeryongLiveLabel = "Gul E20-T3 live test"

type haeryongLiveIdentity struct {
	LibraryID    string `json:"library_id"`
	ProfileID    string `json:"profile_id"`
	Endpoint     string `json:"endpoint"`
	ControlReady bool   `json:"control_ready"`
	Storage      struct {
		Ready bool   `json:"ready"`
		State string `json:"state"`
	} `json:"storage"`
}

type haeryongLiveSession struct {
	ID        string `json:"session_id"`
	LibraryID string `json:"library_id"`
	LastSeen  string `json:"last_seen_at"`
	Revision  int64  `json:"revision"`
	Scope     struct {
		Kind string `json:"kind"`
	} `json:"scope"`
}

func TestHaeryongOwnerPairingLive(t *testing.T) {
	source := os.Getenv("GUL_HAERYONG_SOURCE")
	if source == "" {
		t.Skip("set GUL_HAERYONG_SOURCE to the checkout at the E20-T3 Haeryong pin")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	checkHead := func() {
		t.Helper()
		head, err := exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", source, "rev-parse", "HEAD").Output()
		if err != nil || strings.TrimSpace(string(head)) != serviceclient.HaeryongOwnerPairingSource {
			t.Fatal("Haeryong source HEAD does not match the E20-T3 pin")
		}
	}
	checkHead()

	t.Setenv("TMPDIR", "/tmp")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	binary, env := buildHaeryongLive(t, ctx, source, root)
	checkHead()
	profileDir := filepath.Join(root, "profile")
	run := func(input []byte, output any, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, append(args, "--profile", haeryongLiveProfile,
			"--data-dir", profileDir, "--json", "--no-input")...)
		cmd.Dir, cmd.Env, cmd.Stdin = root, env, bytes.NewReader(input)
		raw, err := cmd.Output()
		if err != nil {
			t.Fatalf("isolated Haeryong CLI %s failed: %v", args[0], err)
		}
		decodeHaeryongLive(t, raw, output)
	}
	var initialized haeryongLiveIdentity
	run(nil, &initialized, "init")
	if !contracts.LibraryID(initialized.LibraryID) || !contracts.LibraryID(initialized.ProfileID) {
		t.Fatal("isolated Haeryong init did not return Library/profile identities")
	}
	origin, ready := startHaeryongLive(t, ctx, binary, root, profileDir, env)
	if !ready.ControlReady || !ready.Storage.Ready || ready.Storage.State != "ready" ||
		ready.LibraryID != initialized.LibraryID || ready.ProfileID != initialized.ProfileID || ready.Endpoint != origin {
		t.Fatal("isolated Haeryong readiness/identity mismatch")
	}

	native := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	t.Cleanup(native.CloseIdleConnections)
	nativeJSON := func(method, path, token string, input any, want int, output any) {
		t.Helper()
		raw, _ := json.Marshal(input)
		var body io.Reader
		if input != nil {
			body = bytes.NewReader(raw)
		}
		req, err := http.NewRequestWithContext(ctx, method, origin+path, body)
		if err != nil {
			t.Fatal("invalid isolated Haeryong request")
		}
		req.Header.Set("Origin", origin)
		if input != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Haeryong-Passive-Read", "1")
		}
		res, err := native.Do(req)
		if err != nil {
			t.Fatalf("isolated Haeryong %s failed: %v", method, err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("isolated Haeryong %s returned %d, expected %d", method, res.StatusCode, want)
		}
		reply, err := io.ReadAll(io.LimitReader(res.Body, serviceclient.MaxControlBytes))
		if err != nil {
			t.Fatal("could not read isolated Haeryong fixture response")
		}
		decodeHaeryongLive(t, reply, output)
	}
	type pairingRow struct {
		ID     string `json:"pairing_id"`
		Origin string `json:"origin"`
		Label  string `json:"device_label"`
		ETag   string `json:"etag"`
		State  string `json:"state"`
	}
	var created struct {
		pairingRow
		Code   string `json:"code"`
		Secret string `json:"polling_secret"`
	}
	nativeJSON(http.MethodPost, "/api/v1/auth/pairings", "", map[string]string{"device_label": haeryongLiveLabel}, http.StatusCreated, &created)
	if !contracts.LibraryID(created.ID) || created.Code == "" || created.Secret == "" || created.Origin != origin {
		t.Fatal("isolated Haeryong did not issue the expected pairing")
	}
	var pending []pairingRow
	run(nil, &pending, "auth", "pairings")
	if len(pending) != 1 || pending[0].ID != created.ID || pending[0].Label != haeryongLiveLabel ||
		pending[0].Origin != origin || pending[0].ETag == "" || pending[0].ETag != created.ETag || pending[0].State != "pending" {
		t.Fatal("protected Haeryong pairing queue differs from the isolated creation")
	}
	var uuid [16]byte
	_, _ = rand.Read(uuid[:])
	uuid[6], uuid[8] = uuid[6]&15|64, uuid[8]&63|128
	operationID := fmt.Sprintf("%x-%x-%x-%x-%x", uuid[:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:])
	approval, _ := json.Marshal(map[string]string{"code": created.Code, "origin": origin, "etag": pending[0].ETag, "operation_id": operationID})
	var approved json.RawMessage
	run(approval, &approved, "auth", "approve", created.ID)

	var pairing struct {
		State   string              `json:"state"`
		Token   string              `json:"token"`
		Session haeryongLiveSession `json:"session"`
	}
	nativeJSON(http.MethodPost, "/api/v1/auth/pairings/"+created.ID+"/poll", "",
		map[string]string{"polling_secret": created.Secret}, http.StatusOK, &pairing)
	if pairing.State != "approved" || pairing.Token == "" || pairing.Session.LibraryID != ready.LibraryID ||
		pairing.Session.Scope.Kind != "owner" || pairing.Session.ID == "" {
		t.Fatal("isolated Haeryong did not issue the expected owner scope")
	}
	tokenFile := filepath.Join(root, "owner")
	if err := os.WriteFile(tokenFile, []byte(pairing.Token), 0o600); err != nil {
		t.Fatal(err)
	}
	type state struct {
		projects, documents json.RawMessage
		epoch, head         string
		session             haeryongLiveSession
	}
	snapshot := func() state {
		t.Helper()
		var current state
		nativeJSON(http.MethodGet, "/api/v1/projects", pairing.Token, nil, http.StatusOK, &current.projects)
		nativeJSON(http.MethodGet, "/api/v1/documents", pairing.Token, nil, http.StatusOK, &current.documents)
		var events struct {
			Epoch string `json:"stream_epoch"`
			Head  string `json:"head"`
		}
		nativeJSON(http.MethodGet, "/api/v1/events?transport=poll", pairing.Token, nil, http.StatusOK, &events)
		nativeJSON(http.MethodGet, "/api/v1/session", pairing.Token, nil, http.StatusOK, &current.session)
		current.epoch, current.head = events.Epoch, events.Head
		if current.epoch == "" || current.head == "" || current.session.LastSeen == "" ||
			current.session.ID != pairing.Session.ID || current.session.Revision <= 0 ||
			len(current.projects) == 0 || len(current.documents) == 0 {
			t.Fatal("isolated snapshot omitted state needed to evaluate D18")
		}
		return current
	}
	before := snapshot()

	cfg := config(t)
	cfg.LibraryPort = -1
	row := domain.ToolRegistration{ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: profileDir, Profile: haeryongLiveProfile},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.RawDigest([]byte(serviceclient.HaeryongOwnerPairingSource))}}
	record := settingsconfig.Record{Schema: settingsconfig.Schema, Revision: 1, Port: cfg.Port, SetupComplete: true,
		DolgoraeEnabled: new(false), DolgoraeAutoStart: new(false), Tools: map[domain.ToolID]domain.ToolRegistration{row.ID: row},
		HaeryongOwnerPairing: &settingsconfig.HaeryongOwnerPairing{Profile: haeryongLiveProfile, Origin: origin, LibraryID: ready.LibraryID,
			CredentialFile: tokenFile, TokenFingerprint: contracts.RawDigest([]byte(pairing.Token))}}
	cfg.SettingsInitial, cfg.SettingsEffective = &record, record
	h := started(t, cfg)
	setup, err := h.Boundary.Accounts.GrantLocalSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	subject, err := h.Boundary.Accounts.FirstRunSetup(ctx, setup, []byte("isolated Haeryong fixture password"))
	if err != nil {
		t.Fatal(err)
	}
	session, err := h.Boundary.Sessions.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}

	// Trace the actual Host handler's outbound HTTP transport, including any
	// compatibility request. Invoke the handler in-process to carry the trace.
	var sent, passive atomic.Int64
	trace := &httptrace.ClientTrace{
		WroteRequest: func(httptrace.WroteRequestInfo) { sent.Add(1) },
		WroteHeaderField: func(name string, values []string) {
			if strings.EqualFold(name, "Haeryong-Passive-Read") && len(values) == 1 && values[0] == "1" {
				passive.Add(1)
			}
		},
	}
	desktop := h.Boundary.GrantNativeDesktop()
	setHostHeaders := func(req *http.Request, origin string) {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set(api.BrowserHeader, "1")
		req.Header.Set(api.DesktopHeader, desktop)
		req.Header.Set(api.CSRFHeader, session.CSRF)
		req.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: session.Token})
		browserFetchMetadata(req.Header)
	}
	hostRequest := func(callCtx context.Context, origin, path string, input any) *http.Request {
		raw, _ := json.Marshal(input)
		req := httptest.NewRequestWithContext(callCtx, http.MethodPost, origin+path, bytes.NewReader(raw))
		req.RemoteAddr = "127.0.0.1:42425"
		setHostHeaders(req, origin)
		return req
	}
	traced := httptrace.WithClientTrace(ctx, trace)
	invoke := func(operation string, args router.Arguments) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.server.Handler.ServeHTTP(w, hostRequest(traced, h.Origin(), "/gul.v2.Cockpit/Invoke",
			router.Request{Tool: row.ID, Operation: operation, Arguments: args}))
		return w
	}
	refuse := func() {
		t.Helper()
		for _, operation := range []string{"project-create", "uploads-create", "annotation-create", "review-put", "document-delete",
			"render-open", "admin-config-read", "session-list", "unregistered-operation"} {
			if got := invoke(operation, router.Arguments{}); got.Code != http.StatusForbidden {
				t.Fatalf("D18 refused %s with HTTP %d", operation, got.Code)
			}
		}
		if got := invoke("library-projects", router.Arguments{Body: json.RawMessage(`{"name":"not a read"}`)}); got.Code != http.StatusForbidden {
			t.Fatalf("D18 accepted a body on a read: %d", got.Code)
		}
		grantReply := httptest.NewRecorder()
		h.server.Handler.ServeHTTP(grantReply, hostRequest(traced, h.Origin(), api.LibraryPrefix+"Grant", map[string]any{}))
		var grant struct {
			Grant string `json:"grant"`
		}
		if grantReply.Code != http.StatusOK || json.Unmarshal(grantReply.Body.Bytes(), &grant) != nil || grant.Grant == "" {
			t.Fatal("Gul did not issue the fixture desktop grant")
		}
		w := httptest.NewRecorder()
		req := hostRequest(traced, h.LibraryOrigin(), api.LibraryPrefix+"Open", router.RenderRequest{Version: "fixture-version"})
		req.Header.Set(api.LibraryGrantHeader, grant.Grant)
		h.library.Handler.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden || !bytes.Contains(w.Body.Bytes(), []byte(`"code":"denied"`)) {
			t.Fatalf("D18 render router refusal returned HTTP %d", w.Code)
		}
	}

	refuse()
	if n := sent.Load(); n != 0 {
		t.Fatalf("blocked cold-cache D18 requests sent %d upstream calls", n)
	}
	entry := h.cockpitTools.registered[row.ID]
	entry.mu.Lock()
	cold := entry.service == nil && entry.generation == 0
	entry.mu.Unlock()
	if !cold {
		t.Fatal("D18 refusals unexpectedly resolved the cold binding")
	}
	for _, op := range []string{"library-status", "library-capabilities", "library-projects", "library-documents", "library-search", "library-projects-head"} {
		args := router.Arguments{}
		if op == "library-search" {
			args.Query = map[string]string{"q": haeryongLiveProfile}
		}
		got := invoke(op, args)
		if op == "library-projects-head" {
			if got.Code != http.StatusNoContent || got.Body.Len() != 0 {
				t.Fatal("D18 HEAD did not complete with an empty body")
			}
			continue
		}
		var reply router.Result
		if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &reply) != nil || len(reply.Data) == 0 ||
			bytes.Contains(got.Body.Bytes(), []byte(origin)) || bytes.Contains(got.Body.Bytes(), []byte(pairing.Token)) {
			t.Fatalf("D18 %s returned an invalid Gul DTO (HTTP %d)", op, got.Code)
		}
		var data map[string]json.RawMessage
		if json.Unmarshal(reply.Data, &data) != nil {
			t.Fatalf("D18 %s DTO is not an object", op)
		}
		switch op {
		case "library-status":
			if !bytes.Contains(data["storage"], []byte(`"state":"ready"`)) {
				t.Fatal("D18 status did not project ready storage")
			}
		case "library-capabilities":
			if string(data["library_id"]) != strconv.Quote(ready.LibraryID) || data["features"] == nil ||
				reply.Library == nil || reply.Library.Viewer || !reply.Library.Events || reply.Library.Operations["library-search"].Cost {
				t.Fatal("D18 capabilities did not preserve the Library and Gul gates")
			}
		default:
			if data["items"] == nil || data["next_cursor"] == nil {
				t.Fatalf("D18 %s did not preserve the list envelope", op)
			}
		}
	}
	entry.mu.Lock()
	upstream := entry.service
	entry.mu.Unlock()
	if upstream == nil {
		t.Fatal("successful D18 reads did not populate the Host binding")
	}
	streamCtx, stopStream := context.WithTimeout(traced, 5*time.Second)
	sse, err := upstream.OpenSSE(streamCtx, 0, serviceclient.Request{}, "fixture-invalid-cursor")
	if err != nil {
		stopStream()
		t.Fatalf("D18 SSE request failed: %v", err)
	}
	event, err := sse.Next()
	_ = sse.Close()
	stopStream()
	if err != nil || !event.Resync {
		t.Fatal("D18 SSE did not receive the upstream resync signal")
	}
	if n := sent.Load(); n != 8 || passive.Load() != n {
		t.Fatalf("expected discovery, six GET/HEAD reads and SSE, all passive; sent=%d passive=%d", n, passive.Load())
	}

	watchCtx, stopWatch := context.WithTimeout(ctx, 5*time.Second)
	defer stopWatch()
	req, err := http.NewRequestWithContext(watchCtx, http.MethodPost, h.Origin()+"/gul.v2.Cockpit/Watch",
		strings.NewReader(`{"tool":"haeryong"}`))
	if err != nil {
		t.Fatal(err)
	}
	setHostHeaders(req, h.Origin())
	res, err := client(t, h).Do(req)
	if err != nil {
		t.Fatalf("Gul Library Watch failed: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("Gul Library Watch returned HTTP %d", res.StatusCode)
	}
	brokerCursor := regexp.MustCompile(`^[A-Z2-7]+\.[1-9][0-9]*$`)
	scanner := bufio.NewScanner(res.Body)
	watched := false
	for scanner.Scan() {
		var frame struct {
			Type, Tool, Source, Cursor string
			Data                       json.RawMessage
		}
		if json.Unmarshal(scanner.Bytes(), &frame) != nil {
			break
		}
		// A cached initial snapshot has seq == 0 and can omit its cursor.
		if frame.Cursor != "" && (!brokerCursor.MatchString(frame.Cursor) || strings.Contains(frame.Cursor, before.epoch)) {
			t.Fatal("Gul Library Watch exposed a cursor outside the broker format")
		}
		if frame.Type == "snapshot" && frame.Tool == "haeryong" && frame.Source == "library" && frame.Data == nil {
			watched = true
			break
		}
	}
	stopWatch()
	_ = res.Body.Close()
	if !watched {
		t.Fatal("Gul Library Watch did not emit the content-free broker snapshot")
	}

	prior := sent.Load()
	refuse()
	if sent.Load() != prior {
		t.Fatal("blocked warm-cache D18 requests reached Haeryong")
	}
	after := snapshot()
	if !bytes.Equal(before.projects, after.projects) || !bytes.Equal(before.documents, after.documents) ||
		before.epoch != after.epoch || before.head != after.head || before.session != after.session ||
		before.session.LastSeen != pairing.Session.LastSeen || before.session.Revision != pairing.Session.Revision {
		t.Fatal("D18 changed isolated projects, documents, event position or owner session")
	}
	checkHead()
}

func decodeHaeryongLive(t *testing.T, raw []byte, output any) {
	t.Helper()
	var envelope struct {
		Data  json.RawMessage `json:"data"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(raw, &envelope) != nil || len(envelope.Data) == 0 ||
		len(envelope.Error) != 0 && string(envelope.Error) != "null" || json.Unmarshal(envelope.Data, output) != nil {
		t.Fatal("isolated Haeryong returned an invalid envelope")
	}
}

func buildHaeryongLive(t *testing.T, ctx context.Context, source, root string) (string, []string) {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	version, err := exec.CommandContext(ctx, goTool, "version").Output()
	if err != nil || !strings.HasPrefix(string(version), "go version go1.27.1 ") {
		t.Fatal("run the live test with the Gul Go 1.27.1 wrapper")
	}
	moduleCache, err := exec.CommandContext(ctx, goTool, "env", "GOMODCACHE").Output()
	modules := strings.TrimSpace(string(moduleCache))
	if err != nil || !filepath.IsAbs(modules) {
		t.Fatal("host Go module cache is unavailable")
	}
	moduleProxy := (&url.URL{Scheme: "file", Path: filepath.Join(modules, "cache", "download")}).String()
	archived := filepath.Join(root, "src")
	for _, dir := range []string{"src", "home", "cache", "modcache", "xdg-cache", "xdg-config", "xdg-data", "xdg-state", "xdg-runtime", "tmp"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	modcache := filepath.Join(root, "modcache")
	t.Cleanup(func() {
		if err := filepath.WalkDir(modcache, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.Type()&os.ModeSymlink != 0 {
				return err
			}
			if entry.IsDir() {
				return os.Chmod(path, 0o700)
			}
			return os.Chmod(path, 0o600)
		}); err != nil {
			t.Errorf("restore temporary Haeryong module cache permissions: %v", err)
		}
	})
	archive := filepath.Join(root, "source.tar")
	git := exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", source, "archive", "--format=tar",
		"--output="+archive, serviceclient.HaeryongOwnerPairingSource)
	if err := git.Run(); err != nil {
		t.Fatalf("archive pinned Haeryong tree: %v", err)
	}
	if err := exec.CommandContext(ctx, "tar", "-xf", archive, "-C", archived).Run(); err != nil {
		t.Fatalf("extract pinned Haeryong tree: %v", err)
	}
	env := []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(root, "home"), "TMPDIR=" + filepath.Join(root, "tmp"),
		"XDG_CACHE_HOME=" + filepath.Join(root, "xdg-cache"), "XDG_CONFIG_HOME=" + filepath.Join(root, "xdg-config"),
		"XDG_DATA_HOME=" + filepath.Join(root, "xdg-data"), "XDG_STATE_HOME=" + filepath.Join(root, "xdg-state"),
		"XDG_RUNTIME_DIR=" + filepath.Join(root, "xdg-runtime"),
	}
	binary := filepath.Join(root, "haeryong")
	build := exec.CommandContext(ctx, goTool, "build", "-buildvcs=false", "-o", binary, "./cmd/haeryong")
	build.Dir = archived
	build.Env = append(append([]string(nil), env...), "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY="+moduleProxy, "GOSUMDB=off",
		"GOFLAGS=-mod=readonly", "GOMODCACHE="+modcache, "GOCACHE="+filepath.Join(root, "cache"))
	t.Log("building archived Haeryong fd7823b with the pinned Go toolchain")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build pinned Haeryong: %v\n%s", err, output)
	}
	return binary, env
}

func startHaeryongLive(t *testing.T, ctx context.Context, binary, root, profile string, env []string) (string, haeryongLiveIdentity) {
	t.Helper()
	for attempt := range 2 {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
		_ = listener.Close()
		stdout, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		diagnostics, err := os.CreateTemp(root, "daemon-stderr-")
		if err != nil {
			_ = stdout.Close()
			_ = writer.Close()
			t.Fatal(err)
		}
		cmd := exec.Command(binary, "daemon", "run", "--profile", haeryongLiveProfile, "--data-dir", profile,
			"--port", port, "--json", "--no-input")
		cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = root, env, writer, diagnostics
		err = cmd.Start()
		_ = writer.Close()
		_ = diagnostics.Close()
		if err != nil {
			_ = stdout.Close()
			t.Fatalf("start isolated Haeryong: %v", err)
		}
		line, done := make(chan []byte, 1), make(chan struct{})
		go func() {
			reader := bufio.NewReader(stdout)
			first, _ := reader.ReadBytes('\n')
			line <- first
			_, _ = io.Copy(io.Discard, reader)
			_ = stdout.Close()
		}()
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
		t.Cleanup(func() {
			select {
			case <-done:
				return
			default:
			}
			_ = cmd.Process.Signal(os.Interrupt)
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				_ = cmd.Process.Kill()
				<-done
				t.Error("isolated Haeryong did not exit gracefully")
			}
		})
		var first []byte
		select {
		case first = <-line:
		case <-ctx.Done():
			t.Fatal("timed out waiting for isolated Haeryong readiness")
		case <-time.After(30 * time.Second):
			t.Fatal("isolated Haeryong did not announce readiness")
		}
		var envelope struct {
			Error json.RawMessage `json:"error"`
		}
		_ = json.Unmarshal(first, &envelope)
		if len(first) == 0 || len(envelope.Error) != 0 && string(envelope.Error) != "null" {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("isolated Haeryong startup error did not exit")
			}
			diagnostic, _ := os.ReadFile(diagnostics.Name())
			if attempt == 0 && bytes.Contains(bytes.ToLower(diagnostic), []byte("address already in use")) {
				continue
			}
			t.Fatal("isolated Haeryong failed to announce readiness")
		}
		var ready haeryongLiveIdentity
		decodeHaeryongLive(t, first, &ready)
		return "http://127.0.0.1:" + port, ready
	}
	t.Fatal("unable to select an isolated Haeryong port")
	return "", haeryongLiveIdentity{}
}
