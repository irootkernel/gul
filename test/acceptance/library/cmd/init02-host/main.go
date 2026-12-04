// init02-host runs an isolated production Gul host or an INIT-02 relay.
package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/host"
)

const tailnet = fixtureHost + ":24443"

type inspector struct{}

func (inspector) Inspect(context.Context) (host.ServeEvidence, error) {
	status := `{"TCP":{"24443":{"HTTPS":true}},"Web":{"` + tailnet + `":{"Handlers":{"/":{"Proxy":"https+insecure://127.0.0.1:24443"}}}}}`
	return host.ServeEvidence{Status: []byte(status), Complete: true, NodeAddresses: []netip.Addr{netip.MustParseAddr("100.64.0.1")}}, nil
}

type picker struct{ root string }

func (p picker) PickLibraryFolder(context.Context) (string, error) {
	return filepath.Join(p.root, "intake"), nil
}

func (p picker) PickLibrarySave(context.Context, string) (string, error) {
	return filepath.Join(p.root, "download"), nil
}

func privateRoot(root string) error {
	physical, realErr := filepath.EvalSymlinks(root)
	temp, tempErr := filepath.EvalSymlinks("/tmp")
	info, statErr := os.Lstat(root)
	if errors.Join(realErr, tempErr, statErr) != nil || physical != root || filepath.Dir(root) != temp ||
		!strings.HasPrefix(filepath.Base(root), "gul-e21-") || !info.IsDir() || info.Mode().Perm() != 0o700 ||
		info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return errors.New("init02-host needs its physical owner-only campaign directory")
	}
	return nil
}

func run() error {
	root := flag.String("root", "", "private physical campaign directory")
	role := flag.String("role", "", "seed, attach, host, uds, provider, cert, renderer-cert or renderer")
	track := flag.String("track", "", "A or B")
	mode := flag.String("dolgorae-mode", "disabled", "disabled, manual, absent or external")
	flag.Parse()
	if flag.NArg() != 0 || (*track != "A" && *track != "B") {
		return errors.New("invalid INIT-02 companion arguments")
	}
	if err := privateRoot(*root); err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	out := json.NewEncoder(os.Stdout)
	data := filepath.Join(*root, "gul")
	switch *role {
	case "cert":
		return writeLeaf(filepath.Join(data, "localhost.pem"))
	case "renderer-cert":
		return writeLeaf(filepath.Join(*root, "renderer.pem"))
	case "uds":
		upstream, err := serviceclient.HaeryongSocketPath(filepath.Join(*root, "k2"))
		if err != nil || len(upstream) > 103 {
			return errors.New("invalid K2 campaign socket")
		}
		transport := serviceclient.NewUnixTransport(upstream)
		defer transport.CloseIdleConnections()
		proxy, err := newK2Relay(*track, transport)
		if err != nil {
			return err
		}
		endpoint, err := serviceclient.HaeryongSocketPath(filepath.Join(*root, "proxy"))
		if err != nil {
			return err
		}
		listener, err := unixListener(endpoint)
		if err != nil {
			return err
		}
		return runRelay(ctx, listener, proxy, "", func(command string) error {
			if command == "position-principal" {
				return proxy.principal(os.Stdout)
			}
			if command != "counts" {
				return errors.New("unknown K2 relay command")
			}
			return proxy.snapshot(os.Stdout)
		})
	case "renderer":
		if *track != "B" {
			return errors.New("renderer relay requires Track B")
		}
		listener, err := net.Listen("tcp4", "127.0.0.1:24444")
		if err != nil {
			return err
		}
		transport := &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext}
		defer transport.CloseIdleConnections()
		return runRelay(ctx, listener, rendererRelay(transport), filepath.Join(*root, "renderer.pem"), nil)
	case "provider":
		socket := filepath.Join(*root, "dolgorae-home", "run", "dolgorae.sock")
		if err := serviceclient.VerifySocketPath(socket); err != nil {
			return err
		}
		transport := serviceclient.NewUnixTransport(socket)
		defer transport.CloseIdleConnections()
		var calls atomic.Int64
		upstream := &httputil.ReverseProxy{Transport: transport, Rewrite: func(req *httputil.ProxyRequest) {
			req.SetURL(&url.URL{Scheme: "http", Host: "localhost"})
		}}
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Host != "localhost" || r.Method != http.MethodGet || !strings.HasPrefix(r.URL.Path, "/v2/") {
				http.Error(w, "outside isolated provider read policy", http.StatusForbidden)
				return
			}
			upstream.ServeHTTP(w, r)
		})
		listener, err := unixListener(filepath.Join(*root, "d-relay.sock"))
		if err != nil {
			return err
		}
		return runRelay(ctx, listener, handler, "", func(command string) error {
			if command != "counts" {
				return errors.New("unknown provider relay command")
			}
			return out.Encode(map[string]int64{"calls": calls.Load()})
		})
	case "seed":
		record, err := settings(*root, *mode)
		if err != nil {
			return err
		}
		_, err = config.Open(data, record)
		return err
	case "attach":
		attachment, err := host.Attach(ctx, data)
		if err != nil {
			return err
		}
		return out.Encode(attachment)
	case "host":
		return runHost(ctx, *root, *mode, out)
	default:
		return errors.New("unknown INIT-02 companion role")
	}
}

func writeLeaf(filename string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	now := time.Now()
	leaf := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: fixtureHost},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(45 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, DNSNames: []string{fixtureHost}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		return err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return errors.Join(pem.Encode(file, &pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.Encode(file, &pem.Block{Type: "PRIVATE KEY", Bytes: private}), file.Close())
}

func settings(root, mode string) (config.Record, error) {
	workspaces := filepath.Join(root, "workspaces")
	if err := os.MkdirAll(filepath.Join(workspaces, "library"), 0o700); err != nil {
		return config.Record{}, err
	}
	reg := domain.ToolRegistration{
		ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: filepath.Join(root, "proxy"), Profile: "e21"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
	}
	record := config.Record{Schema: config.Schema, Revision: 1, Port: 24443, TailnetHost: tailnet,
		WorkspaceRoots: []string{workspaces}, Tools: map[domain.ToolID]domain.ToolRegistration{reg.ID: reg}}
	switch mode {
	case "disabled":
		record.DolgoraeEnabled, record.DolgoraeAutoStart = new(false), new(true)
	case "manual":
		record.DolgoraeEnabled, record.DolgoraeAutoStart = new(true), new(false)
	case "absent":
		// Let the real manager resolve the default provider socket.
	case "external":
		record.DolgoraeEnabled, record.DolgoraeAutoStart = new(true), new(false)
		record.DolgoraeSocket = filepath.Join(root, "d-relay.sock")
	default:
		return config.Record{}, errors.New("unknown Dolgorae case")
	}
	return record, nil
}

func runHost(ctx context.Context, root, mode string, out *json.Encoder) (result error) {
	record, err := settings(root, mode)
	if err != nil {
		return err
	}
	data := filepath.Join(root, "gul")
	start := time.Now()
	var skew atomic.Int64
	h := host.New(host.Config{DataDirectory: data, Port: record.Port, LibraryPort: 17425,
		TailnetHost: tailnet, ServeInspector: inspector{}, SettingsInitial: &record, SettingsEffective: record,
		DolgoraeSocket: record.DolgoraeSocket, WorkspaceRoots: record.WorkspaceRoots,
		ProviderHome:        filepath.Join(root, "dolgorae-home"),
		SessionClock:        func() time.Time { return start.Add(time.Duration(skew.Load())) },
		LibraryImportPicker: picker{root}, LibrarySavePicker: picker{root},
	})
	if err := h.Start(ctx); err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		result = errors.Join(result, h.Stop(ctx))
	}()
	if err := out.Encode(map[string]string{"origin": h.Origin(), "library": h.LibraryOrigin()}); err != nil {
		return err
	}
	return commands(ctx, func(command string) error {
		amount, ok := strings.CutPrefix(command, "clock ")
		delta, err := time.ParseDuration(amount)
		if !ok || err != nil || delta < 0 || delta > 10*time.Minute {
			return errors.New("unknown or invalid host control")
		}
		skew.Store(int64(delta))
		return out.Encode(map[string]bool{"ok": true})
	})
}

func runRelay(ctx context.Context, listener net.Listener, handler http.Handler, pem string, command func(string) error) error {
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 16 << 10}
	defer server.Close()
	done := make(chan error, 1)
	go func() {
		if pem != "" {
			done <- server.ServeTLS(listener, pem, pem)
		} else {
			done <- server.Serve(listener)
		}
	}()
	defer listener.Close()
	if err := json.NewEncoder(os.Stdout).Encode(map[string]bool{"ready": true}); err != nil {
		return err
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	control := make(chan error, 1)
	go func() { control <- commands(child, command) }()
	select {
	case err := <-done:
		return err
	case err := <-control:
		return err
	case <-ctx.Done():
		return nil
	}
}

func commands(ctx context.Context, action func(string) error) error {
	done := make(chan error, 1)
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			if in.Text() == "stop" {
				break
			}
			if action == nil {
				done <- errors.New("unexpected control input")
				return
			}
			if err := action(in.Text()); err != nil {
				done <- err
				return
			}
		}
		done <- in.Err()
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return nil
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
