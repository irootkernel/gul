package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"golang.org/x/sys/unix"
)

const haeryongBinaryPin = "sha256:9e9e92272a10fef2dfcb1c363b7c1a4f3c83687ab5fc18202dc9b51c5804f98d"

// TestHaeryongK2UDSSmoke runs only profile-scoped calls. K2 resolves renderer
// origin state through getpwuid; a temporary profile does not isolate it.
func TestHaeryongK2UDSSmoke(t *testing.T) {
	delivery := os.Getenv("GUL_HAERYONG_K2_ROOT")
	if delivery == "" {
		t.Skip("set GUL_HAERYONG_K2_ROOT to the immutable K2 delivery")
	}
	if !filepath.IsAbs(delivery) {
		t.Fatal("K2 delivery must be an absolute path")
	}
	binary := filepath.Join(delivery, "bin", "haeryong")
	for path, pin := range map[string]string{
		binary: haeryongBinaryPin,
		filepath.Join(delivery, "deliverables/tests/contracts/schema.json"):             contracts.HaeryongSchemaPin,
		filepath.Join(delivery, "deliverables/tests/contracts/operation-manifest.json"): contracts.HaeryongManifestPin,
	} {
		raw, err := os.ReadFile(path)
		if err != nil || contracts.RawDigest(raw) != pin {
			t.Fatalf("K2 artifact pin mismatch for %s: %v", filepath.Base(path), err)
		}
	}
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	originState := filepath.Join(account.HomeDir, "Library/Application Support/Haeryong/origin-state")
	before := originStateMetadata(t, originState)
	t.Cleanup(func() {
		if after := originStateMetadata(t, originState); !reflect.DeepEqual(after, before) {
			t.Error("real K2 origin-state metadata changed")
		} else {
			t.Log("origin-state metadata unchanged")
		}
	})

	profile, err := os.MkdirTemp("/tmp", "gul-e21-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(profile); err != nil {
			t.Error(err)
		}
	})
	profile, err = filepath.EvalSymlinks(profile)
	if err != nil {
		t.Fatal(err)
	}
	socket, err := serviceclient.HaeryongSocketPath(profile)
	if err != nil || len(socket) > 103 {
		t.Fatalf("invalid test socket length %d: %v", len(socket), err)
	}
	runCtx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(runCtx, binary, append(args, "--profile", "e21", "--data-dir", profile, "--json", "--no-input")...)
		cmd.Dir = profile
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + profile, "TMPDIR=" + profile}
		return cmd
	}
	if raw, err := command("init").CombinedOutput(); err != nil {
		t.Fatalf("isolated K2 init: %v (%s)", err, raw)
	}
	port, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := port.Addr().(*net.TCPAddr).Port
	_ = port.Close()
	log, err := os.Create(filepath.Join(profile, "daemon.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	daemon := command("daemon", "run", "--port", strconv.Itoa(address))
	daemon.Stdout, daemon.Stderr = log, log
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- daemon.Wait() }()
	stopDaemon := sync.OnceFunc(func() {
		_ = daemon.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = daemon.Process.Kill()
			<-done
		}
	})
	t.Cleanup(stopDaemon)
	for {
		if info, err := os.Lstat(socket); err == nil && info.Mode()&os.ModeSocket != 0 {
			break
		}
		select {
		case <-runCtx.Done():
			raw, _ := os.ReadFile(log.Name())
			t.Fatalf("K2 socket did not become ready: %v (%s)", runCtx.Err(), raw)
		case <-time.After(25 * time.Millisecond):
		}
	}

	tool := domain.ToolRegistration{ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: profile, Profile: "e21"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin}}
	reg, err := serviceclient.HaeryongK2Registration(tool)
	if err != nil {
		t.Fatal(err)
	}
	guard := newK2SmokeGuard(t)
	reg.RequestGuard = guard.check
	client, err := serviceclient.Connect(runCtx, reg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	principal := "gul-session:isolated-k2-smoke-principal"
	trusted := http.Header{"Aquarium-Principal-Ref": {principal}, "Aquarium-Origin": {"local"},
		"Aquarium-Client": {"gul/0.2.0"}, "Aquarium-Actor": {"user"}, "Aquarium-Actor-Via": {"gul"},
		"Aquarium-Auth-Strength": {"session"}, "Aquarium-Request-Id": {"isolated-k2-smoke-request"}}
	call := func(id string, input serviceclient.Request, output any, statuses ...int) http.Header {
		t.Helper()
		switch id {
		case "get-configuration", "head-configuration", "get-uploads-id", "library-capabilities",
			"library-documents", "library-file", "library-projects", "library-versions",
			"post-imports", "post-uploads", "post-uploads-id-complete", "upload-entry-put", "get-uploads-id-ranges":
		default:
			t.Fatalf("operation outside profile smoke allowlist: %s", id)
		}
		headers := trusted.Clone()
		for name, values := range input.TrustedHeader {
			headers[name] = values
		}
		input.TrustedHeader = headers
		res, err := client.Do(runCtx, id, input)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(res.Body, serviceclient.MaxControlBytes+1))
		if err != nil || !slices.Contains(statuses, res.StatusCode) {
			rejection, _ := client.ClassifyError(res.StatusCode, raw)
			t.Fatalf("%s: HTTP %d, code %s, error %v", id, res.StatusCode, rejection.Code, err)
		}
		if id == "library-file" && res.StatusCode == http.StatusPartialContent && string(raw) != "Gul" {
			t.Fatalf("incorrect K2 byte range payload %q", raw)
		}
		if output != nil {
			if err := contracts.DecodeHaeryongData(res.StatusCode, raw, output); err != nil {
				t.Fatalf("%s: %v", id, err)
			}
		}
		return res.Header
	}
	jsonRequest := func(body any, id string) serviceclient.Request {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		request := serviceclient.Request{Body: io.NopCloser(bytes.NewReader(raw)),
			ContentLength: new(int64(len(raw))), TrustedHeader: http.Header{
				"Content-Type": {"application/json"}, "Idempotency-Key": {uuid.NewString()},
			}}
		if id != "" {
			request.Params = map[string]string{"id": id}
		}
		return request
	}

	var caps struct {
		Unfiled string `json:"unfiled_project_id"`
	}
	call("library-capabilities", serviceclient.Request{}, &caps, http.StatusOK)
	if !contracts.LibraryID(caps.Unfiled) {
		t.Fatal("isolated profile did not expose the Unfiled project")
	}
	call("library-projects", serviceclient.Request{}, new(map[string]any), http.StatusOK)
	call("get-configuration", serviceclient.Request{}, new(map[string]any), http.StatusOK)
	call("head-configuration", serviceclient.Request{}, nil, http.StatusOK)

	// Import one static HTML file to the isolated profile. This exercises the
	// same published data plane as the shipped client without render state.
	const path = "index.html"
	const body = "Gul K2 isolated smoke <p>Reading location</p>\n"
	var upload struct {
		ID             string `json:"upload_id"`
		TransportEntry string `json:"transport_entry"`
	}
	call("post-uploads", jsonRequest(map[string]any{"purpose": "result", "input_mode": "file", "selection_name": path,
		"target": map[string]any{"project_id": caps.Unfiled, "document_id": nil}}, ""), &upload, http.StatusCreated)
	if !contracts.LibraryID(upload.ID) || !contracts.LibraryPage(upload.TransportEntry) {
		t.Fatal("missing isolated upload ID")
	}
	call("upload-entry-put", serviceclient.Request{
		Params: map[string]string{"id": upload.ID}, Query: url.Values{"path": {upload.TransportEntry}, "kind": {"file"}},
		TrustedHeader: http.Header{"Content-Type": {"application/octet-stream"}},
		Header: http.Header{"Haeryong-Upload-Offset": {"0"}, "Haeryong-Upload-Chunk-SHA256": {strings.TrimPrefix(contracts.RawDigest([]byte(body)), "sha256:")},
			"Haeryong-Upload-Length": {strconv.Itoa(len(body))}, "Haeryong-Upload-Final": {"true"}},
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: new(int64(len(body))),
	}, new(map[string]any), http.StatusOK, http.StatusCreated)
	var uploaded struct {
		Checkpoint struct {
			Generation uint64 `json:"generation"`
			Inventory  string `json:"inventory_sha256"`
			Accepted   string `json:"accepted_bytes"`
			Complete   bool   `json:"complete_input"`
		} `json:"checkpoint"`
		State string `json:"state"`
	}
	uploadParams := serviceclient.Request{Params: map[string]string{"id": upload.ID}}
	call("get-uploads-id", uploadParams, &uploaded, http.StatusOK)
	call("get-uploads-id-ranges", serviceclient.Request{Params: uploadParams.Params,
		Query: url.Values{"path": {upload.TransportEntry}}}, new(map[string]any), http.StatusOK)
	uploaded.Checkpoint.Generation++
	uploaded.Checkpoint.Complete = true
	call("post-uploads-id-complete", jsonRequest(map[string]any{"checkpoint": uploaded.Checkpoint}, upload.ID),
		new(map[string]any), http.StatusOK, http.StatusAccepted)
	for uploaded.State != "sealed" {
		select {
		case <-runCtx.Done():
			t.Fatalf("upload stayed %s", uploaded.State)
		case <-time.After(25 * time.Millisecond):
		}
		call("get-uploads-id", uploadParams, &uploaded, http.StatusOK)
	}
	call("post-imports", jsonRequest(map[string]any{"upload_id": upload.ID, "document_id": nil,
		"metadata": map[string]any{"document": map[string]string{"title": "Gul K2 Smoke"}}}, ""),
		new(map[string]any), http.StatusOK, http.StatusCreated, http.StatusAccepted)
	var documents struct {
		Items []struct {
			ID      string `json:"document_id"`
			Version string `json:"latest_version_id"`
		} `json:"items"`
	}
	for len(documents.Items) == 0 {
		call("library-documents", serviceclient.Request{}, &documents, http.StatusOK)
		if len(documents.Items) != 0 {
			break
		}
		select {
		case <-runCtx.Done():
			t.Fatal("published smoke document unavailable")
		case <-time.After(25 * time.Millisecond):
		}
	}
	doc := documents.Items[0]
	if !contracts.LibraryID(doc.ID) || !contracts.LibraryID(doc.Version) {
		t.Fatal("invalid staged smoke document identity")
	}
	call("library-versions", serviceclient.Request{Params: map[string]string{"id": doc.ID}}, new(map[string]any), http.StatusOK)
	file := serviceclient.Request{Params: map[string]string{"id": doc.Version}, Query: url.Values{"path": {path}},
		Header: http.Header{"Range": {"bytes=0-2"}}}
	fileHeaders := call("library-file", file, nil, http.StatusPartialContent)
	if fileHeaders.Get("ETag") == "" || fileHeaders.Get("Content-Range") != fmt.Sprintf("bytes 0-2/%d", len(body)) {
		t.Fatal("K2 file range or ETag missing")
	}
	file.Header = http.Header{"If-None-Match": {fileHeaders.Get("ETag")}}
	call("library-file", file, nil, http.StatusNotModified)
	file.Header = nil
	fullFile := call("library-file", file, nil, http.StatusOK)
	if !strings.HasPrefix(fullFile.Get("Accept-Ranges"), "bytes") {
		t.Fatal("profile file did not support byte ranges")
	}

	t.Run("console", func(t *testing.T) {
		routes := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
			return router.Target{Registration: tool, Service: client, Policies: router.HaeryongLibraryPolicies()}, nil
		})
		access := router.Access{Ingress: router.Desktop, ShellOrigin: "https://gul.invalid",
			Current: func(context.Context) (router.Identity, error) {
				return router.Identity{PrincipalRef: principal, SubjectID: "isolated-owner"}, nil
			}}
		invoke := func(in router.ConsoleRequest, want int) map[string]any {
			t.Helper()
			call, failure := router.ParseConsole(in, access.Ingress)
			if failure != nil {
				t.Fatalf("parse %s: %+v", in.Path, failure)
			}
			result, failure := routes.Console(runCtx, access, call)
			if failure != nil {
				if failure.Status == want && want >= 400 {
					return nil
				}
				t.Fatalf("%s %s: %+v", in.Method, in.Path, failure)
			}
			if result.Status != want {
				t.Fatalf("%s %s returned %d, want %d", in.Method, in.Path, result.Status, want)
			}
			data, err := contracts.RequestObject(result.Data)
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
		identity, failure := routes.ConsoleIdentity(runCtx, access, "")
		if failure != nil || identity.Principal == "" || identity.Library == "" {
			t.Fatalf("console identity: %+v", failure)
		}
		v := "/api/v1/versions/" + doc.Version
		d := "/api/v1/documents/" + doc.ID
		read := func(path string) map[string]any {
			t.Helper()
			return invoke(router.ConsoleRequest{Method: "GET", Path: path}, 200)
		}
		write := func(method, path string, body map[string]any, match string, want int) map[string]any {
			t.Helper()
			headers := map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString()}
			if match == "*" {
				headers["If-None-Match"] = "*"
			} else if match != "" {
				headers["If-Match"] = match
			}
			raw, _ := json.Marshal(body)
			return invoke(router.ConsoleRequest{Method: method, Path: path, Headers: headers, Body: raw}, want)
		}
		read("/api/v1/status")
		read("/api/v1/projects")
		read("/api/v1/documents")
		read(d)
		read(d + "/versions")
		read(v)
		read(v + "/files")
		bootstrap := read(v + "/render-bootstrap?page_path=" + url.QueryEscape(path))
		if bootstrap["renderer_available"] != false {
			t.Fatal("console exposed renderer")
		}
		invoke(router.ConsoleRequest{Method: "GET", Path: v + "/metadata?kind=supplied"}, 404)
		read(v + "/references")
		read(v + "/backlinks")
		read(v + "/review")
		write("PUT", v+"/review", map[string]any{"action": "start", "state": "reviewing"}, "*", 200)
		read(v + "/review/history")
		read(d + "/revisit")
		write("PUT", d+"/revisit", map[string]any{"flag": true}, "*", 200)
		read(v + "/reader-preference")
		read(v + "/reading-position")
		call, failure := router.ConsoleSave(router.SaveReadingPosition{Version: doc.Version, Page: path, Key: uuid.NewString(), IfNoneMatch: "*"}, access.Ingress)
		if failure != nil {
			t.Fatal(failure)
		}
		if result, failure := routes.Console(runCtx, access, call); failure != nil || result.Status != 200 {
			t.Fatalf("position save: status %d, %+v", result.Status, failure)
		}
		if read(v + "/reading-position")["exists"] != true {
			t.Fatal("position was not saved")
		}
		read(v + "/page-position?page=" + url.QueryEscape(path))
		plain := map[string]any{"body": "[literal](mailto:smoke@example.test)", "selected_text": nil, "body_ref": nil, "context": nil, "context_ref": nil}
		create := map[string]any{"page_path": nil, "page_query": "", "page_fragment": "", "region_id": nil}
		for field, value := range plain {
			create[field] = value
		}
		note := write("POST", v+"/annotations", create, "", 201)
		noteID, _ := note["annotation_id"].(string)
		detail := read("/api/v1/annotations/" + noteID)
		tag, _ := detail["etag"].(string)
		if detail["editability"] != "editable" || tag == "" {
			t.Fatal("inline Note did not project editability and revision")
		}
		plain["action"], plain["body"] = "edit", "<b>Gul smoke edit</b>"
		write("PATCH", "/api/v1/annotations/"+noteID, plain, tag, 200)
		read("/api/v1/annotations/" + noteID + "/history")
		read(v + "/annotations")
		jobs := read("/api/v1/jobs")
		rows, _ := jobs["items"].([]any)
		if len(rows) > 0 {
			first, _ := rows[0].(map[string]any)
			id, _ := first["job_id"].(string)
			read("/api/v1/jobs/" + id)
		}
		t.Log("profile-only console shapes passed; deterministic cancel covered by isolated fixture")
	})

	if end, err := client.PrincipalEndOperation(); err != nil || end != "render-principal-end" {
		t.Fatalf("K2 principal end: %q, %v", end, err)
	}

	// Trigger K2's resync frame against the isolated event stream.
	streamCtx, stop := context.WithTimeout(runCtx, 5*time.Second)
	defer stop()
	stream, err := client.OpenSSE(streamCtx, 0, serviceclient.Request{}, "old-epoch:0")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	event, err := stream.Next()
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := serviceclient.HaeryongResyncCursor(event)
	if err != nil {
		t.Fatalf("K2 resync wire did not match: %+v: %v", event, err)
	}

	epoch, _, _ := strings.Cut(cursor, ":")
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	replay, err := client.OpenSSE(streamCtx, 0, serviceclient.Request{}, epoch+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer replay.Close()
	profileEvent, err := replay.Next()
	if err != nil || profileEvent.Resync || !profileEvent.HasID || !strings.HasPrefix(profileEvent.ID, epoch+":") {
		t.Fatalf("no profile event replay: %+v (%v)", profileEvent, err)
	}

	routes := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		t.Fatal("remote configuration reached resolver")
		return router.Target{}, nil
	})
	access := router.Access{Ingress: router.Remote, ShellOrigin: "https://gul.invalid",
		Current: func(context.Context) (router.Identity, error) { return router.Identity{PrincipalRef: principal}, nil }}
	for _, id := range []string{"get-configuration", "head-configuration", "get-contexts-id", "context-create"} {
		if _, failure := routes.Invoke(runCtx, access, router.Input{Request: router.Request{Tool: tool.ID, Operation: id}}); failure == nil ||
			failure.Status != http.StatusForbidden {
			t.Fatalf("remote %s: %+v", id, failure)
		}
	}
	haeryongPanelSmoke(t, runCtx, profile, reg, caps.Unfiled)
	haeryongMappingSmoke(t, runCtx, command, profile, reg, doc.Version, address)
	guard.verify(t)
	t.Log("profile-only operation allowlist exercised with 0 render Open calls")
	stopDaemon()
	if health, _ := serviceclient.CheckHealth(runCtx, reg); health != domain.ToolUnavailable {
		t.Fatalf("stopped K2 Library health: %s", health)
	}

}

func haeryongMappingSmoke(t *testing.T, ctx context.Context, command func(...string) *exec.Cmd, profile string,
	reg serviceclient.Registration, version string, managementPort int) {
	t.Helper()
	clientDir := filepath.Join(profile, "client")
	credential := filepath.Join(clientDir, "credential.json")
	endpoint := fmt.Sprintf("http://127.0.0.1:%d", managementPort)
	run := func(input []byte, out any, args ...string) (string, error) {
		if !slices.Contains([]string{"auth", "config"}, args[0]) {
			t.Fatal("command outside profile config allowlist")
		}
		if args[0] == "config" || args[1] == "connect" {
			args = append(args, "--client-dir", clientDir, "--credential", credential, "--endpoint", endpoint)
		}
		cmd := command(args...)
		cmd.Stdin = bytes.NewReader(input)
		raw, err := cmd.Output()
		var envelope struct {
			Data  json.RawMessage       `json:"data"`
			Error struct{ Code string } `json:"error"`
		}
		_ = json.Unmarshal(raw, &envelope)
		if err != nil {
			code := envelope.Error.Code
			if code != "" && !contracts.ConsoleToken(code, 96) {
				code = ""
			}
			return code, err
		}
		if out != nil {
			return "", json.Unmarshal(envelope.Data, out)
		}
		return "", nil
	}
	var pending struct {
		ID     string `json:"pairing_id"`
		Code   string `json:"code"`
		Origin string `json:"origin"`
		ETag   string `json:"etag"`
	}
	if code, err := run(nil, &pending, "auth", "connect"); err != nil || !contracts.ConsoleUUID(pending.ID) || pending.Origin != endpoint {
		t.Fatalf("isolated owner pairing creation (%s): %v", code, err)
	}
	intent, _ := json.Marshal(map[string]string{"code": pending.Code, "origin": endpoint, "etag": pending.ETag, "operation_id": uuid.NewString()})
	if code, err := run(intent, nil, "auth", "approve", pending.ID); err != nil {
		t.Fatalf("isolated owner pairing approval (%s): %v", code, err)
	}
	var paired struct{ Connected bool }
	if code, err := run(nil, &paired, "auth", "connect"); err != nil || !paired.Connected {
		t.Fatalf("isolated owner pairing redemption (%s): %v", code, err)
	}
	const shell = "https://gul-k2-smoke.ts.net:443"
	const remote = "https://gul-k2-smoke.ts.net:24443"
	port, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	upstream := "http://" + port.Addr().String()
	defer port.Close()
	number := port.Addr().(*net.TCPAddr).Port
	if number < 10000 || number == managementPort {
		t.Fatal("test upstream overlaps a reserved or management port")
	}
	apply := func(stage string, patch any) error {
		var config struct {
			Revision int64 `json:"config_revision"`
		}
		if code, err := run(nil, &config, "config", "show"); err != nil || config.Revision < 1 {
			t.Fatalf("isolated config revision for %s (%s): %v", stage, code, err)
		}
		filename := filepath.Join(profile, stage+".json")
		raw, _ := json.Marshal(patch)
		if err := os.WriteFile(filename, raw, 0600); err != nil {
			t.Fatal(err)
		}
		rev := strconv.FormatInt(config.Revision, 10)
		var plan struct {
			Result struct {
				ID string `json:"plan_id"`
			} `json:"result"`
		}
		if code, err := run(nil, &plan, "config", "plan", filename, "--expected-config-revision", rev); err != nil {
			return fmt.Errorf("isolated %s plan rejected (%s): %w", stage, code, err)
		}
		if !contracts.ConsoleUUID(plan.Result.ID) {
			t.Fatal("config plan did not return a canonical plan ID")
		}
		if code, err := run(nil, nil, "config", "apply", plan.Result.ID, "--expected-config-revision", rev, "--confirmed"); err != nil {
			return fmt.Errorf("isolated %s apply rejected (%s): %w", stage, code, err)
		}
		return nil
	}
	if err := apply("shell-origin", map[string]any{"shell_origins": []map[string]string{{"origin": shell, "scope": "remote",
		"reader_route_template": "/cockpit/library/route/{document_id}/{version_id}"}}}); err != nil {
		t.Log(err)
	}
	if err := apply("renderer-mapping", map[string]any{"network": map[string]any{"renderer_mappings": []map[string]any{{
		"version_id": version, "origin": remote, "upstream": upstream, "reassignable": false,
	}}}}); err != nil {
		t.Fatalf("live K2 renderer mapping failed: %v", err)
	}
	var client *serviceclient.Client
	for {
		var err error
		client, err = serviceclient.Connect(ctx, reg)
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("reconnect to owned profile after mapping apply: %v", err)
		case <-time.After(25 * time.Millisecond):
		}
	}
	defer client.CloseIdleConnections()
	policy, err := client.LibraryPolicy(shell, version, nil, false)
	if err != nil || !slices.Equal(policy.Origins, []string{remote}) {
		t.Fatalf("mapped Tailnet policy: %+v (%v)", policy, err)
	}
	for _, test := range []struct {
		shell, version, block string
		local                 bool
	}{
		{"https://different.ts.net", version, contracts.RendererRemoteUnmapped, false},
		{shell, uuid.NewString(), contracts.RendererRemoteUnmapped, false},
		{"http://127.0.0.1:17425", version, contracts.RendererTailnetFirst, true},
	} {
		policy, err := client.LibraryPolicy(test.shell, test.version, nil, test.local)
		if err != nil || len(policy.Origins) != 0 || policy.Block != test.block {
			t.Fatalf("expected %s: %+v (%v)", test.block, policy, err)
		}
	}
	t.Log("mapping-only owner plan/apply and fresh typed Describe passed")
}

func originStateMetadata(t *testing.T, path string) map[string]string {
	t.Helper()
	metadata := make(map[string]string)
	err := filepath.WalkDir(path, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		var stat unix.Stat_t
		if err := unix.Lstat(name, &stat); err != nil {
			return err
		}
		metadata[name] = fmt.Sprintf("%d:%d:%d:%d:%d:%d:%d:%v", stat.Dev, stat.Ino, stat.Uid, stat.Gid, info.Mode(), info.Size(), info.ModTime().UnixNano(), stat.Ctim)
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return metadata
}
