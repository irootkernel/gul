// Command fixture supplies disposable providers and TLS for the INIT-03 campaign.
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
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/rootkernel/gul/internal/host"
	fixturerenderer "github.com/rootkernel/gul/test/acceptance/library/fixture-renderer"
	"github.com/rootkernel/gul/test/acceptance/v2/mockdolgorae"
)

const remoteName = "gul-init03.fixture.ts.net"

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
	server := &http.Server{Handler: mock.Handler(), ReadHeaderTimeout: 3 * time.Second}
	defer server.Close()
	go func() { _ = server.Serve(listener) }()
	if err := out.Encode(map[string]bool{"ready": true}); err != nil {
		return err
	}

	// Control stays on the companion's stdin, outside Gul's transport.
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
			sessions, counts := mock.Stats()
			if command != "stats" {
				if len(sessions) == 0 {
					return errors.New("no Dolgorae fixture session")
				}
				id := sessions[len(sessions)-1]
				switch command {
				case "approval":
					err = mock.InjectCard(id, "command")
				case "complete":
					err = mock.CompleteTurn(id, "INIT-03 fixture turn completed")
				default:
					err = errors.New("unknown Dolgorae fixture command")
				}
				if err != nil {
					return err
				}
			}
			if err := out.Encode(counts); err != nil {
				return err
			}
		}
	}
}

func library(ctx context.Context, root string, port, libraryPort int, leaf string, out *json.Encoder) error {
	fixture, reg, err := fixturerenderer.StartProducer(filepath.Join(root, "haeryong"), true)
	if err != nil {
		return err
	}
	defer fixture.Close()
	local, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer local.Close()
	remote, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer remote.Close()
	shell := fmt.Sprintf("https://%s:%d", remoteName, port)
	desktop := fmt.Sprintf("http://127.0.0.1:%d", libraryPort)
	origins := [2]string{"http://" + local.Addr().String(),
		fmt.Sprintf("https://%s:%d", remoteName, remote.Addr().(*net.TCPAddr).Port)}
	fixture.Wire(desktop, shell, origins, origins)
	localServer := &http.Server{Handler: fixture.Renderer(origins[0], desktop), ReadHeaderTimeout: 3 * time.Second}
	remoteServer := &http.Server{Handler: fixture.Renderer(origins[1], shell), ReadHeaderTimeout: 3 * time.Second}
	defer localServer.Close()
	defer remoteServer.Close()
	errs := make(chan error, 2)
	go func() { errs <- localServer.Serve(local) }()
	go func() { errs <- remoteServer.ServeTLS(remote, leaf, leaf) }()
	if err := out.Encode(map[string]string{"root": reg.Tool.Locator.Path, "profile": reg.Tool.Locator.Profile,
		"pin": reg.Tool.Pin.Value, "socket": reg.Endpoint.SocketPath, "origin": origins[1]}); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-errs:
		return err
	}
}

func run() error {
	root := flag.String("root", "", "private physical scratch directory")
	role := flag.String("role", "", "cert, attach, dolgorae or library")
	port := flag.Int("port", 0, "Gul HTTPS port")
	libraryPort := flag.Int("library-port", 0, "Gul Library listener port")
	flag.Parse()
	if flag.NArg() != 0 || !validRoot(*root) {
		return errors.New("invalid INIT-03 fixture arguments")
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
	case "library":
		if *port <= 0 || *port > 65535 || *libraryPort <= 0 || *libraryPort > 65535 {
			return errors.New("invalid fixture ports")
		}
		return library(ctx, *root, *port, *libraryPort, leaf, out)
	default:
		return errors.New("unknown INIT-03 fixture role")
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
