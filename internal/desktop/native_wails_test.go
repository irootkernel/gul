//go:build darwin

package desktop

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/storage"
	fixturerenderer "github.com/rootkernel/gul/test/acceptance/library/fixture-renderer"
)

type nativeInvocation struct {
	run  func() error
	done chan error
}

var nativeMain = make(chan nativeInvocation)

type nativeWailsPicker struct{ input, output string }

func (p nativeWailsPicker) PickLibraryFolder(context.Context) (string, error) { return p.input, nil }
func (p nativeWailsPicker) PickLibrarySave(context.Context, string) (string, error) {
	return p.output, nil
}

func init() {
	if os.Getenv("GUL_RUN_NATIVE_WAILS_TEST") == "1" {
		// AppKit requires the thread that launched the program. Wails's
		// application test runner likewise locks it before TestMain.
		runtime.LockOSThread()
	}
}

func TestMain(m *testing.M) {
	if os.Getenv("GUL_RUN_NATIVE_WAILS_TEST") != "1" {
		os.Exit(m.Run())
	}
	result := make(chan int, 1)
	go func() { result <- m.Run() }()
	for {
		select {
		case code := <-result:
			os.Exit(code)
		case call := <-nativeMain:
			call.done <- call.run()
		}
	}
}

func TestNativeWailsHTTPS(t *testing.T) {
	if os.Getenv("GUL_RUN_NATIVE_WAILS_TEST") != "1" {
		t.Skip("set GUL_RUN_NATIVE_WAILS_TEST=1 on an interactive macOS desktop")
	}
	if os.Getenv("GUL_NATIVE_WAILS_CHILD") == "1" {
		root, err := os.Getwd()
		tmp, tmpErr := filepath.EvalSymlinks("/tmp")
		info, statErr := os.Stat(root)
		if err != nil || tmpErr != nil || statErr != nil || filepath.Dir(root) != tmp ||
			!strings.HasPrefix(filepath.Base(root), "gul-init01-wails-") ||
			info.Mode().Perm() != 0o700 || os.Getenv("HOME") != root ||
			os.Getenv("CFFIXED_USER_HOME") != root || os.Getenv("TMPDIR") != root {
			t.Fatal("native Wails child requires its private physical scratch directory")
		}
		nativeWailsProbe(t)
		return
	}

	// Run one native application per test process. WebKit starts helper
	// processes and uses Cocoa home resolution, so isolate the child before
	// loading its first window.
	root, err := os.MkdirTemp("/tmp", "gul-init01-wails-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Error(err)
		}
	})
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	isolatedBinary := filepath.Join(root, "native-wails.test")
	src, err := os.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	dst, err := os.OpenFile(isolatedBinary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		src.Close()
		t.Fatal(err)
	}
	_, copyErr := io.Copy(dst, src)
	if err := errors.Join(copyErr, src.Close(), dst.Close()); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(isolatedBinary, "-test.run=^TestNativeWailsHTTPS$", "-test.v", "-test.timeout=45s")
	cmd.Dir = root
	cmd.Env = []string{"HOME=" + root, "CFFIXED_USER_HOME=" + root, "TMPDIR=" + root, "PATH=/usr/bin:/bin:/usr/sbin:/sbin",
		"LANG=en_US.UTF-8", "GUL_RUN_NATIVE_WAILS_TEST=1", "GUL_NATIVE_WAILS_CHILD=1"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	t.Cleanup(func() {
		if err := syscall.Kill(-cmd.Process.Pid, 0); err == nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			t.Error("native Wails process group remained after the window closed")
		} else if !errors.Is(err, syscall.ESRCH) {
			t.Error("cannot inspect native Wails process group:", err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-t", "+D", root).CombinedOutput()
			cancel()
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Error("native Wails scratch process scan was not empty")
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal("native Wails probe failed:", err)
		}
	case <-time.After(50 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		t.Fatal("native Wails child exceeded its exit deadline")
	}
}

func nativeWailsProbe(t *testing.T) {
	cert := nativeProbeCertificate(t)
	setup := auth.NewSecret()
	var desktop string
	var panels http.Handler
	rendered := make(chan struct{}, 1)
	libraryDone, rendererSeen := make(chan struct{}, 1), make(chan struct{}, 1)
	grant := auth.NewSecret()
	const renderPrefix = "/r/0123456789abcdef0123456789abcdef/"
	var documents, positionReads, positionWrites, rawReturns atomic.Int32
	var revoked atomic.Bool
	library := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if strings.HasPrefix(r.URL.Path, renderPrefix) {
			if r.Header.Get(api.LibraryGrantHeader) != "" || r.Header.Get("Cookie") != "" {
				t.Error("renderer received a Library grant or cookie")
			}
			if r.Method == http.MethodPost && r.URL.Path == renderPrefix+"renderer-seen" {
				body, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 64))
				if string(body) != "isolated" {
					t.Error("renderer received native bootstrap data")
				}
				if r.Header.Get("Origin") == "null" {
					w.Header().Set("Access-Control-Allow-Origin", "*")
				}
				select {
				case rendererSeen <- struct{}{}:
				default:
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self'")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><script>
let denied = false;
try { void parent.document.body; } catch { denied = true; }
const isolated = denied && window.origin === "null" && !window.__GUL_LIBRARY_BOOTSTRAP__ && !window.__GUL_NATIVE_BOOTSTRAP__;
window.webkit?.messageHandlers?.gulLibraryShell?.postMessage("logout");
fetch("renderer-seen", {method:"POST",body:isolated ? "isolated" : "exposed"});
</script>`)
			return
		}
		if r.Header.Get(api.LibraryGrantHeader) != grant || revoked.Load() {
			http.Error(w, "grant unavailable", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case contracts.LibraryLogicalPrefix + "doc/version":
			rawReturns.Add(1)
			http.Redirect(w, r, contracts.LibraryViewPath+"?workspace=owner-workspace", http.StatusSeeOther)
		case contracts.LibraryViewPath:
			documents.Add(1)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprintf(w, `<!doctype html><iframe sandbox="allow-scripts allow-forms allow-popups" src=%q></iframe><script>
const grant=window.__GUL_LIBRARY_BOOTSTRAP__;
delete window.__GUL_LIBRARY_BOOTSTRAP__;
addEventListener("load", () => {
  const options={method:"POST",headers:{"X-Gul-Library-Grant":grant,"Content-Type":"application/json"},
    body:JSON.stringify({workspace:"owner-workspace"})};
  fetch("/gul.v2.Library/ReadPagePosition", options)
    .then(r => r.ok && fetch("/gul.v2.Library/SavePagePosition", options))
    .then(async r => {
      const isolated = await fetch("/gul.v2.LibraryPanel/GetBootstrap", options);
      return !isolated.ok && r;
    })
    .then(r => {
      if (!r?.ok) return;
      if (!location.search) location.assign("/cockpit/library/route/doc/version");
      else window.location.reload();
    });
}, {once:true});
</script>`, renderPrefix+"index.html")
		case api.LibraryPrefix + "ReadPagePosition", api.LibraryPrefix + "SavePagePosition":
			if r.Method != http.MethodPost || r.Header.Get("Origin") != "http://"+r.Host {
				http.Error(w, "position ingress", http.StatusForbidden)
				return
			}
			var in struct{ Workspace string }
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Workspace != "owner-workspace" {
				http.NotFound(w, r)
				return
			}
			if r.URL.Path == api.LibraryPrefix+"ReadPagePosition" {
				positionReads.Add(1)
			} else if positionWrites.Add(1) == 2 {
				revoked.Store(true)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer library.Close()
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			t.Logf("native probe document request (TLS=%t)", r.TLS != nil)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = fmt.Fprintf(w, `<!doctype html><main id="probe">Gul native probe</main><script>
const native = window.webkit?.messageHandlers?.gulLibraryOpen;
async function checkPanels(boot) {
  const headers={"X-Gul-Request":"1","X-Gul-Desktop":boot.desktopCredential,"Content-Type":"application/json","Connect-Protocol-Version":"1"};
  const login=await fetch("/gul.v2.AuthService/Login",{method:"POST",headers,body:JSON.stringify({password:btoa("native Wails fixture password")})});
  const session=(await login.json()).session;
  if(!login.ok || !session?.csrfToken) throw Error("native login");
  headers["X-Gul-CSRF"]=session.csrfToken;
  const call=async (method,body)=>{
    const response=await fetch("/gul.v2.LibraryPanel/"+method,{method:"POST",headers,body:JSON.stringify(body)});
    if(!response.ok) throw Error(method+" "+response.status);
    return await response.text();
  };
  const caps=JSON.parse(await call("GetBootstrap",{}));
  if(!caps.native_import || !caps.native_save) throw Error("native capabilities");
  const imported=await call("NativeImport",{project_id:"10000000-0000-0000-0000-000000000003",title:"Native Wails"});
  const saved=await call("NativeSave",{document_id:"10000000-0000-0000-0000-000000000001",version_id:"10000000-0000-0000-0000-000000000002",path:"index.html"});
  for(const [raw,expected] of [[imported,"imported"],[saved,"saved"]]) {
    const final=JSON.parse(raw.trim().split("\n").at(-1));
    if(final.phase!==expected) throw Error(expected+" "+final.phase+" "+final.code);
  }
}
addEventListener("gul-library-refresh", () => {
  fetch("/library-revoked", {method:"POST"}).then(() => native.postMessage({unavailable:true}));
});
addEventListener("gul-library-logout", () => fetch("/unexpected-library-logout", {method:"POST"}));
document.addEventListener("DOMContentLoaded", () => {
  const node = document.querySelector("#probe");
  const boot = window.__GUL_NATIVE_BOOTSTRAP__;
  const layout = node.textContent === "Gul native probe" && node.getBoundingClientRect().height > 0;
  const headers = boot ? {"X-Probe-Setup":boot.setupCredential,"X-Gul-Desktop":boot.desktopCredential} : {};
  checkPanels(boot).then(()=>fetch("/rendered", {method:"POST", headers, body:layout ? "laid-out" : "missing-layout"}))
    .then(r => { if (r.ok) native.postMessage({origin:%q, grant:%q, path:"/cockpit/library/view"}); })
    .catch(error=>fetch("/panel-failed", {method:"POST",body:String(error)}));
}, {once:true});
</script>`, library.URL, grant)
		case "/library-revoked":
			if documents.Load() != 2 || positionReads.Load() != 2 || positionWrites.Load() != 2 || rawReturns.Load() != 1 || !revoked.Load() {
				t.Error("native Library did not bind entry, raw return, reload and the position requests")
			}
			w.WriteHeader(http.StatusNoContent)
			select {
			case libraryDone <- struct{}{}:
			default:
			}
		case "/unexpected-library-logout":
			t.Error("renderer called the native Library handler")
			w.WriteHeader(http.StatusForbidden)
		case "/panel-failed":
			body, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 256))
			t.Errorf("WebKit native transfer failed: %s", body)
			w.WriteHeader(http.StatusNoContent)
		case "/rendered":
			if r.Method != http.MethodPost || r.TLS == nil {
				t.Log("native probe callback used unexpected transport")
				http.Error(w, "probe transport mismatch", http.StatusForbidden)
				return
			}
			bootstrapOK := r.Header.Get("X-Probe-Setup") == setup && r.Header.Get("X-Gul-Desktop") == desktop
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64))
			layoutOK := err == nil && string(body) == "laid-out"
			t.Logf("native probe document callback (bootstrap=%t, layout=%t)", bootstrapOK, layoutOK)
			if !bootstrapOK || !layoutOK {
				http.Error(w, "probe bootstrap or layout mismatch", http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			select {
			case rendered <- struct{}{}:
			default:
			}
		default:
			panels.ServeHTTP(w, r)
		}
	}))
	var picker nativeWailsPicker
	panels, desktop, picker = nativeWailsPanelFixture(t, "https://"+server.Listener.Addr().String())
	server.Config.ErrorLog = log.New(os.Stderr, "native probe TLS: ", 0)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	defer server.Close()

	if !strings.HasPrefix(server.URL, "https://127.0.0.1:") {
		t.Fatal("native probe must use IPv4 loopback")
	}
	// Verify the native trust delegate rejects a different valid loopback
	// leaf even though both leaves have the required IP SAN.
	if probeNativeHTTPS(server.URL, server.URL+"/", sha256.Sum256(cert.Certificate[0]), nativeProbeCertificate(t).Certificate[0]) {
		t.Fatal("native TLS accepted a different loopback leaf")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	host := WailsHost{URL: server.URL, CertificateDER: cert.Certificate[0], SetupCredential: setup, DesktopCredential: desktop, LibraryOrigin: library.URL}
	closed, shown := make(chan struct{}), make(chan struct{})
	call := nativeInvocation{done: make(chan error, 1), run: func() error {
		return host.run(ctx, func() { close(closed) }, 20*time.Second, func() { close(shown) })
	}}
	nativeMain <- call
	var layoutResult, shownResult, libraryResult, frameResult <-chan struct{} = rendered, shown, libraryDone, rendererSeen
	renderedOK, shownOK, libraryOK, frameOK := false, false, false, false
wait:
	for !renderedOK || !shownOK || !libraryOK || !frameOK {
		select {
		case <-layoutResult:
			renderedOK = true
			layoutResult = nil
		case <-shownResult:
			shownOK = true
			shownResult = nil
			t.Log("native window shown after verified WebKit navigation")
		case <-libraryResult:
			libraryOK, libraryResult = true, nil
		case <-frameResult:
			frameOK, frameResult = true, nil
		case err := <-call.done:
			t.Fatalf("native window exited before bootstrap and show (layout=%t, shown=%t): %v", renderedOK, shownOK, err)
		case <-ctx.Done():
			t.Errorf("WebKit probe timed out (layout=%t, shown=%t, Library=%t, renderer=%t)", renderedOK, shownOK, libraryOK, frameOK)
			break wait
		}
	}
	cancel()
	select {
	case err := <-call.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("native window failed to close")
	}
	select {
	case <-closed:
	default:
		t.Fatal("native shutdown callback was not delivered")
	}
	if renderedOK && shownOK {
		data, err := os.ReadFile(picker.output)
		if err != nil || string(data) != "<p>fixture file</p>" {
			t.Fatal("injected WebKit save bytes did not match", err)
		}
		t.Log("pinned loopback HTTPS bootstrap rendered and native window closed")
	}
}

func nativeProbeCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "Gul local probe"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(fmt.Errorf("native loopback leaf: %w", err))
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func nativeWailsPanelFixture(t *testing.T, origin string) (http.Handler, string, nativeWailsPicker) {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	fixture, registration, err := fixturerenderer.StartProducer(root, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fixture.Close() })
	client, err := serviceclient.Connect(t.Context(), registration)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)
	picker := nativeWailsPicker{input: filepath.Join(root, "input"), output: filepath.Join(root, "saved.html")}
	if err := os.Mkdir(picker.input, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(picker.input, "index.html"), []byte("fixture intake"), 0600); err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(root, "auth")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(t.Context(), filepath.Join(private, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	accounts := auth.NewService(store.Auth())
	grant, err := accounts.GrantLocalSetup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.FirstRunSetup(t.Context(), grant, []byte("native Wails fixture password")); err != nil {
		t.Fatal(err)
	}
	boundary, err := api.NewBrowserBoundary(accounts, auth.NewSessions(store.Auth()), origin)
	if err != nil {
		t.Fatal(err)
	}
	routes := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		return router.Target{Registration: registration.Tool, Service: client, Policies: router.HaeryongLibraryPolicies()}, nil
	})
	handler, err := api.NewAuthenticatedRoutes(boundary, api.FeatureHandlers{Cockpit: routes, Library: routes,
		LibraryImportPicker: picker, LibrarySavePicker: picker, LibraryPrivatePaths: []string{private}})
	if err != nil {
		t.Fatal(err)
	}
	return handler, boundary.GrantNativeDesktop(), picker
}
