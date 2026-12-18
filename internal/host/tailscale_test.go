package host

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/logging"
	"github.com/rootkernel/gul/internal/storage"
)

const qualifiedVersion = `{"majorMinorPatch":"1.102.4","gitCommit":"3caf7d9e7dcaba589cfc58beda596929733e4fea","long":"1.102.4-t3caf7d9e7-g084ee3b64","daemonLong":"1.102.4-t3caf7d9e7-g084ee3b64"}`

func TestInspectorRequiresCompleteSnapshotVersion(t *testing.T) {
	for _, version := range []string{qualifiedVersion, "null", "{}", qualifiedVersion + " {}", strings.Replace(qualifiedVersion, "1.102.4", "1.100.0", 1), strings.Replace(qualifiedVersion, "3caf7d9e7dcaba589cfc58beda596929733e4fea", "unknown", 1), strings.Replace(qualifiedVersion, `"daemonLong":"1.102.4-t3caf7d9e7-g084ee3b64"`, `"daemonLong":"1.100.0"`, 1)} {
		var calls []string
		read := func(_ context.Context, args ...string) ([]byte, error) {
			command := strings.Join(args, " ")
			calls = append(calls, command)
			switch command {
			case "version --daemon --json":
				return []byte(version), nil
			case "status --json":
				return []byte(`{"BackendState":"Running","Self":{"Online":true,"DNSName":"gul.tail123.ts.net.","TailscaleIPs":["100.64.0.1","fd7a:115c:a1e0::1"]}}`), nil
			case "serve status --json":
				return serveSnapshot(18443, false), nil
			default:
				return nil, errors.New("unexpected mutation")
			}
		}
		evidence, err := (TailscaleInspector{HostPort: "gul.tail123.ts.net:443"}).inspect(t.Context(), read)
		status, proof := evidence.Status, evidence.Complete
		if version == qualifiedVersion {
			if err != nil || !proof || len(status) == 0 || strings.Join(calls, ";") != "version --daemon --json;status --json;serve status --json" {
				t.Fatalf("qualified snapshot: %v %v %v", proof, calls, err)
			}
		} else if err == nil || proof || len(status) != 0 || len(calls) != 1 {
			t.Fatalf("unknown source admitted: %v %v %v", proof, calls, err)
		}
	}
}

func TestTailnetDiagnosticBindsVerifiedOwnerAndSnapshot(t *testing.T) {
	c := config(t)
	h := started(t, c)
	for _, test := range []struct {
		name      string
		port      int
		proof     bool
		wantError bool
	}{
		{"matching", c.Port, true, false},
		{"misroute", c.Port + 1, true, true},
		{"unknown snapshot source", c.Port, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			inspector := &fixtureServe{status: serveSnapshot(test.port, false), source: test.proof}
			err := checkTailnet(t.Context(), c.DataDirectory, "gul.tail123.ts.net:443", inspector)
			if (err != nil) != test.wantError || inspector.calls != 1 {
				t.Fatalf("diagnostic: %v, inspections %d", err, inspector.calls)
			}
		})
	}
	if err := h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	inspector := &fixtureServe{status: serveSnapshot(c.Port, false), source: true}
	if err := checkTailnet(t.Context(), c.DataDirectory, "gul.tail123.ts.net:443", inspector); !errors.Is(err, ErrUnverifiedOwner) || inspector.calls != 0 {
		t.Fatalf("unverified owner reached remote diagnostic: %v", err)
	}
}

func TestTailscaleInspectorCatchesStaleServeWhenDisabled(t *testing.T) {
	c := config(t)
	h := started(t, c)
	t.Cleanup(func() { _ = h.Stop(t.Context()) })

	// Clean disabled state (empty Serve config) passes disabled_clean.
	cleanInspector := &fixtureServe{status: []byte(`{"TCP":{},"Web":{}}`), source: true}
	diag := checkTailnetState(t.Context(), c.DataDirectory, "", uint16(c.Port), cleanInspector)
	if diag.Status != "disabled_clean" || diag.Err != nil || cleanInspector.calls != 1 {
		t.Fatalf("clean disabled = %+v (calls=%d)", diag, cleanInspector.calls)
	}

	// Unavailable Tailscale daemon while disabled degrades cleanly to not_tested.
	unavailable := &fixtureServe{err: ErrTailscaleUnavailable}
	diag = checkTailnetState(t.Context(), c.DataDirectory, "", uint16(c.Port), unavailable)
	if diag.Status != "not_tested" || diag.Reason != "tailscale_unavailable" || diag.Err != nil {
		t.Fatalf("unavailable disabled = %+v", diag)
	}

	// Stale Serve still targeting Gul's loopback port while tailnet_host == "" MUST fail!
	staleInspector := &fixtureServe{status: serveSnapshot(c.Port, false), source: true}
	diag = checkTailnetState(t.Context(), c.DataDirectory, "", uint16(c.Port), staleInspector)
	if diag.Status != "failed" || diag.Err == nil || !errors.Is(diag.Err, errUnsafeServe) {
		t.Fatalf("stale Serve while disabled was not caught: %+v", diag)
	}
}

func TestRemoteGateInitialNotTestedAndExpiredProofReason(t *testing.T) {
	disabledGate := &remoteGate{disabled: true, port: 17424}
	facts := newDiagnostics(nil, nil, tls.Certificate{}, disabledGate).HostFacts()
	if facts.Serve != pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_NOT_PRESENT || facts.ServeReason != "not_tested" {
		t.Fatalf("initial unchecked disabled Serve = (%v, %q), want not_tested", facts.Serve, facts.ServeReason)
	}

	expiredGate := &remoteGate{
		hostPort: "gul.tail123.ts.net:443",
		port:     17424,
		checked:  true,
		lastGood: time.Now().Add(-24 * time.Hour),
		reason:   "verified",
	}
	expiredFacts := newDiagnostics(nil, nil, tls.Certificate{}, expiredGate).HostFacts()
	if expiredFacts.Serve != pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_BLOCKED || expiredFacts.ServeReason != "proof_expired" {
		t.Fatalf("expired proof = (%v, %q), want (BLOCKED, proof_expired)", expiredFacts.Serve, expiredFacts.ServeReason)
	}
}

func TestObserveHTTPProtectIngressAndLibraryHandlerCorrelation(t *testing.T) {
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
	accounts := auth.NewService(db.Auth())
	boundary, err := api.NewBrowserBoundary(accounts, auth.NewSessions(db.Auth()), "https://127.0.0.1:17424", "https://gul.tail123.ts.net")
	if err != nil {
		t.Fatal(err)
	}
	boundary.ConfigureLibrary("http://127.0.0.1:17425")
	_ = app.NewCore(app.Dependencies{Authorization: boundary, Persistence: db})

	// 1. Main HTTPS listener ingress wrapper (`ObserveHTTP` -> `protectIngress`) with unverified remote gate -> 503.
	remoteUnverified := &remoteGate{hostPort: "gul.tail123.ts.net:443", port: 17424}
	mainIngress := api.ObserveHTTP(logger, protectIngress("127.0.0.1:17424", "https://gul.tail123.ts.net", remoteUnverified, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))
	mainReq := httptest.NewRequest(http.MethodPost, "https://gul.tail123.ts.net/gul.v2.SettingsService/Get", nil)
	mainReq.TLS = &tls.ConnectionState{}
	mainReq.Host = "gul.tail123.ts.net"
	mainReq.RemoteAddr = "127.0.0.1:12345"
	mainRec := httptest.NewRecorder()
	mainIngress.ServeHTTP(mainRec, mainReq)
	if mainRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("protectIngress unverified remote = %d", mainRec.Code)
	}
	mainReqID := mainRec.Header().Get(api.RequestIDHeader)
	if mainReqID == "" || mainRec.Header().Get(api.ErrorCodeHeader) != "unavailable" || mainRec.Header().Get(api.ErrorReasonHeader) != "tailnet_serve_unavailable" {
		t.Fatalf("protectIngress headers = %v", mainRec.Header())
	}

	// 2. Separate Library HTTP listener (`ObserveHTTP` -> `libraryHandler` on 17425).
	libIngress := api.ObserveHTTP(logger, libraryHandler(boundary, &router.Router{}, &router.Router{}, http.NotFoundHandler(), "127.0.0.1:17425"))
	libReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:17425/gul.v2.Library/ReadBootstrap?secret=leak", nil)
	libReq.Host = "127.0.0.1:17425"
	libReq.RemoteAddr = "127.0.0.1:12345"
	libReq.Header.Set("Origin", "http://127.0.0.1:17425")
	libRec := httptest.NewRecorder()
	libIngress.ServeHTTP(libRec, libReq)
	if libRec.Code != http.StatusForbidden {
		t.Fatalf("libraryHandler boundary deny = %d", libRec.Code)
	}
	libReqID := libRec.Header().Get(api.RequestIDHeader)
	if libReqID == "" || libRec.Header().Get(api.ErrorCodeHeader) != "permission_denied" || libRec.Header().Get(api.ErrorReasonHeader) != "library_boundary_denied" {
		t.Fatalf("libraryHandler headers = %v", libRec.Header())
	}

	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(logDir, "gul.log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret=leak") || strings.Contains(string(raw), "gul.tail123.ts.net") {
		t.Fatalf("http.rejected leaked query or host: %s", string(raw))
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 log entries, got %d: %v", len(lines), lines)
	}
	var e0, e1 map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &e0); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &e1); err != nil {
		t.Fatal(err)
	}
	if e0["request_id"] != mainReqID || e0["ingress_class"] != "remote" || e0["code"] != "unavailable" || e0["reason"] != "tailnet_serve_unavailable" || e0["route_pattern"] != "/gul.v2.SettingsService/Get" {
		t.Fatalf("unexpected main http.rejected entry: %v", e0)
	}
	if e1["request_id"] != libReqID || e1["ingress_class"] != "desktop_library" || e1["code"] != "permission_denied" || e1["route_pattern"] != "/gul.v2.Library/ReadBootstrap" {
		t.Fatalf("unexpected library http.rejected entry: %v", e1)
	}
}
