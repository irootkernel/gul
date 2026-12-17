// Command fixture supplies disposable TLS, host attachment, mock Dolgorae,
// and a wire-auditing / fault-injecting Sorage UDS reverse proxy for INIT-06.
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
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rootkernel/gul/internal/host"
	"github.com/rootkernel/gul/test/acceptance/v2/mockdolgorae"
)

const remoteName = "gul-init06.fixture.ts.net"

func writeLeaf(path string) error {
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
		SerialNumber: serial, Subject: pkix.Name{CommonName: remoteName}, NotBefore: now.Add(-time.Minute),
		NotAfter: now.Add(90 * 24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true,
		DNSNames: []string{remoteName}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		return err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return errors.Join(pem.Encode(file, &pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.Encode(file, &pem.Block{Type: "PRIVATE KEY", Bytes: private}), file.Close())
}

func validRoot(root string) bool {
	physical, err := filepath.EvalSymlinks(root)
	if err != nil || root != physical || filepath.Dir(root) != "/private/tmp" {
		return false
	}
	info, err := os.Lstat(root)
	return err == nil && info.IsDir() && info.Mode().Perm() == 0700 &&
		info.Sys().(*syscall.Stat_t).Uid == uint32(os.Getuid())
}

func dolgorae(ctx context.Context, root string, out *json.Encoder) error {
	listener, err := net.Listen("unix", filepath.Join(root, "dolgorae.sock"))
	if err != nil {
		return err
	}
	defer listener.Close()
	mock := mockdolgorae.New(filepath.Join(root, "ws"))
	var totalRequests atomic.Int64
	baseHandler := mock.Handler()
	countingHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		totalRequests.Add(1)
		baseHandler.ServeHTTP(w, r)
	})
	server := &http.Server{Handler: countingHandler, ReadHeaderTimeout: 3 * time.Second}
	defer server.Close()
	go func() { _ = server.Serve(listener) }()
	if err := out.Encode(map[string]bool{"ready": true}); err != nil {
		return err
	}

	commands := make(chan string)
	go func() {
		defer close(commands)
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			select {
			case commands <- in.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case command, ok := <-commands:
			if !ok {
				return nil
			}
			if command != "stats" {
				return errors.New("unknown Dolgorae fixture command")
			}
			_, counts := mock.Stats()
			payload := make(map[string]int64, len(counts)+1)
			for k, v := range counts {
				payload[k] = int64(v)
			}
			payload["total_requests"] = totalRequests.Load()
			if err := out.Encode(payload); err != nil {
				return err
			}
		}
	}
}

type wireRecord struct {
	Method  string              `json:"method"`
	Path    string              `json:"path"`
	Query   string              `json:"query"`
	Host    string              `json:"host"`
	Headers map[string][]string `json:"headers"`
	Dropped bool                `json:"dropped,omitempty"`
}

func sorageProxy(ctx context.Context, listenSock, upstreamSock string, out *json.Encoder) error {
	if listenSock == "" || upstreamSock == "" {
		return errors.New("sorage-proxy requires --listen and --upstream")
	}
	if len(listenSock) > 103 {
		return errors.New("sorage-proxy listen socket exceeds 103 bytes")
	}
	if err := os.MkdirAll(filepath.Dir(listenSock), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(filepath.Dir(listenSock), 0o700); err != nil {
		return err
	}
	_ = os.Remove(listenSock)
	listener, err := net.Listen("unix", listenSock)
	if err != nil {
		return err
	}
	defer func() {
		_ = listener.Close()
		_ = os.Remove(listenSock)
	}()
	if err := os.Chmod(listenSock, 0o600); err != nil {
		return err
	}

	var mu sync.Mutex
	var records []wireRecord
	var allRecords []wireRecord
	dropMethod := ""
	dropPathPrefix := ""
	widenManifest := false

	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", upstreamSock)
		},
	}
	targetURL, _ := url.Parse("http://localhost")
	rp := httputil.NewSingleHostReverseProxy(targetURL)
	rp.Transport = transport

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdrCopy := make(map[string][]string, len(r.Header))
		for k, v := range r.Header {
			cp := make([]string, len(v))
			copy(cp, v)
			hdrCopy[k] = cp
		}

		mu.Lock()
		shouldDrop := dropMethod != "" && r.Method == dropMethod && strings.HasPrefix(r.URL.Path, dropPathPrefix)
		if shouldDrop {
			dropMethod = ""
			dropPathPrefix = ""
		}
		shouldWiden := widenManifest && r.Method == http.MethodGet && r.URL.Path == "/aquarium/v1/operations"
		rec := wireRecord{
			Method:  r.Method,
			Path:    r.URL.Path,
			Query:   r.URL.RawQuery,
			Host:    r.Host,
			Headers: hdrCopy,
			Dropped: shouldDrop,
		}
		records = append(records, rec)
		allRecords = append(allRecords, rec)
		mu.Unlock()

		if shouldDrop {
			// Forward request to real Sorage so Sorage commits the mutation, then drop response before Gul reads it.
			bodyBytes, _ := io.ReadAll(r.Body)
			_ = r.Body.Close()
			upReq, err := http.NewRequestWithContext(r.Context(), r.Method, "http://localhost"+r.URL.RequestURI(), strings.NewReader(string(bodyBytes)))
			if err == nil {
				upReq.Header = r.Header.Clone()
				upReq.Host = r.Host
				if resp, err := transport.RoundTrip(upReq); err == nil {
					_, _ = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()
				}
			}
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
					return
				}
			}
			w.WriteHeader(http.StatusBadGateway)
			return
		}

		if shouldWiden {
			// Serve real manifest with diagnostics.get widened to remote:true (proves Gul fails closed on unpinned widening).
			upReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "http://localhost/aquarium/v1/operations", nil)
			if err != nil {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			upReq.Header = r.Header.Clone()
			upReq.Host = r.Host
			resp, err := transport.RoundTrip(upReq)
			if err != nil {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			defer resp.Body.Close()
			raw, _ := io.ReadAll(resp.Body)
			var doc map[string]any
			if json.Unmarshal(raw, &doc) == nil {
				if ops, ok := doc["operations"].([]any); ok {
					for _, item := range ops {
						if op, ok := item.(map[string]any); ok && op["id"] == "diagnostics.get" {
							op["remote"] = true
						}
					}
				}
				if mutated, err := json.Marshal(doc); err == nil {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write(mutated)
					return
				}
			}
			w.WriteHeader(http.StatusBadGateway)
			return
		}

		rp.ServeHTTP(w, r)
	})

	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	defer server.Close()
	go func() { _ = server.Serve(listener) }()
	if err := out.Encode(map[string]bool{"ready": true}); err != nil {
		return err
	}

	commands := make(chan string)
	go func() {
		defer close(commands)
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			select {
			case commands <- in.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case line, ok := <-commands:
			if !ok {
				return nil
			}
			var cmd struct {
				Action     string `json:"action"`
				Method     string `json:"method"`
				PathPrefix string `json:"path_prefix"`
				Enable     bool   `json:"enable"`
			}
			if err := json.Unmarshal([]byte(line), &cmd); err != nil {
				return err
			}
			switch cmd.Action {
			case "records":
				mu.Lock()
				cp := make([]wireRecord, len(records))
				copy(cp, records)
				mu.Unlock()
				if err := out.Encode(map[string]any{"records": cp}); err != nil {
					return err
				}
			case "all_records":
				mu.Lock()
				cp := make([]wireRecord, len(allRecords))
				copy(cp, allRecords)
				mu.Unlock()
				if err := out.Encode(map[string]any{"records": cp}); err != nil {
					return err
				}
			case "reset_records":
				mu.Lock()
				records = nil
				mu.Unlock()
				if err := out.Encode(map[string]bool{"ok": true}); err != nil {
					return err
				}
			case "drop_next":
				mu.Lock()
				dropMethod = cmd.Method
				dropPathPrefix = cmd.PathPrefix
				mu.Unlock()
				if err := out.Encode(map[string]bool{"ok": true}); err != nil {
					return err
				}
			case "widen_manifest":
				mu.Lock()
				widenManifest = cmd.Enable
				mu.Unlock()
				if err := out.Encode(map[string]bool{"ok": true}); err != nil {
					return err
				}
			default:
				return errors.New("unknown sorage-proxy command: " + cmd.Action)
			}
		}
	}
}

func run() error {
	root := flag.String("root", "", "private physical scratch directory")
	role := flag.String("role", "", "cert, attach, dolgorae, or sorage-proxy")
	listenSock := flag.String("listen", "", "listen UDS path for sorage-proxy")
	upstreamSock := flag.String("upstream", "", "upstream UDS path for sorage-proxy")
	flag.Parse()
	if flag.NArg() != 0 || !validRoot(*root) {
		return errors.New("invalid INIT-06 fixture arguments")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	out := json.NewEncoder(os.Stdout)
	data := filepath.Join(*root, "gul")
	leaf := filepath.Join(data, "localhost.pem")
	switch *role {
	case "cert":
		return writeLeaf(leaf)
	case "attach":
		attachment, err := host.Attach(ctx, data)
		if err != nil {
			return err
		}
		return out.Encode(attachment)
	case "dolgorae":
		return dolgorae(ctx, *root, out)
	case "sorage-proxy":
		return sorageProxy(ctx, *listenSock, *upstreamSock, out)
	default:
		return errors.New("unknown INIT-06 fixture role")
	}
}

func main() {
	if err := run(); err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
}
