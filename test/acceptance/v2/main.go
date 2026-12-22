// Isolated Dolgorae v2 mock UDS + real Gul HTTPS host harness for local browser E2E campaigns.
// Never linked into the production binary; requires explicit GUL_RUN_V2_ACCEPTANCE=1 opt-in.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	gulv2connect "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/host"
	"github.com/rootkernel/gul/test/acceptance/v2/mockdolgorae"
)

type command struct {
	Action     string
	Run        string
	Kind       string
	Text       string
	Secret     bool
	PrivateKey []byte
	Auth       []byte
	PushStatus int
}

func main() {
	if os.Getenv("GUL_RUN_V2_ACCEPTANCE") != "1" {
		panic("v2 acceptance requires explicit GUL_RUN_V2_ACCEPTANCE=1 opt-in")
	}
	args := os.Args[1:]
	uninitialized := false
	if len(args) > 0 && args[0] == "--uninitialized" {
		uninitialized = true
		args = args[1:]
	}
	if len(args) != 4 && len(args) != 5 {
		panic("usage: v2-acceptance [--uninitialized] DATA WORKSPACE PROVIDER_HOME PORT [TAILNET_HOST]")
	}
	dataDir, wsDir, providerHome := args[0], args[1], args[2]
	port, err := strconv.Atoi(args[3])
	if err != nil {
		panic(err)
	}
	for _, d := range []string{dataDir, wsDir, providerHome} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			panic(err)
		}
	}
	rolesDir := filepath.Join(wsDir, ".dolgorae", "roles")
	if err := os.MkdirAll(rolesDir, 0o700); err != nil {
		panic(err)
	}
	roleFile := filepath.Join(rolesDir, "live-reviewer.md")
	if _, err := os.Stat(roleFile); os.IsNotExist(err) {
		_ = os.WriteFile(roleFile, []byte("---\nname: \"live-reviewer\"\ndriver: \"codex-app\"\naccess: \"read_only\"\napproval_policy: \"interactive\"\n---\n\n# Live Reviewer\nInspect changes carefully.\n"), 0o600)
	}

	sockDir, err := os.MkdirTemp("/tmp", "gulacc-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(sockDir)
	sockPath := filepath.Join(sockDir, "dolgorae.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		panic(err)
	}
	mock := mockdolgorae.New(wsDir)
	udsSrv := &http.Server{Handler: mock.Handler()}
	go func() { _ = udsSrv.Serve(ln) }()
	defer func() { _ = udsSrv.Close(); _ = ln.Close() }()

	pushCapture := NewPushCapture()
	savedCfg := settingsconfig.Record{
		Schema:         settingsconfig.Schema,
		Revision:       1,
		Port:           port,
		DolgoraeSocket: sockPath,
		WorkspaceRoots: []string{wsDir},
		SetupComplete:  !uninitialized,
	}
	gulHost := host.New(host.Config{
		SettingsInitial:   &savedCfg,
		SettingsEffective: savedCfg,
		DataDirectory:     dataDir,
		Port:              port,
		DolgoraeSocket:    sockPath,
		ProviderHome:      providerHome,
		WorkspaceRoots:    []string{wsDir},
		PushTransport:     pushCapture,
	})
	ctx := context.Background()
	if err := gulHost.Start(ctx); err != nil {
		panic(err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = gulHost.Stop(stopCtx)
	}()

	out := json.NewEncoder(os.Stdout)
	_ = out.Encode(map[string]any{"ok": true, "origin": gulHost.Origin()})

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		var cmd command
		if err := json.Unmarshal(scanner.Bytes(), &cmd); err != nil {
			_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			continue
		}
		switch cmd.Action {
		case "stop":
			_ = out.Encode(map[string]any{"ok": true})
			return
		case "attach":
			if att, err := host.Attach(ctx, dataDir); err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{
					"ok":                true,
					"setupCredential":   att.SetupCredential,
					"desktopCredential": att.DesktopCredential,
				})
			}
		case "initialize":
			if err := initializeHost(ctx, gulHost, dataDir); err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true})
			}
		case "push-receiver":
			if err := pushCapture.Receiver(cmd.PrivateKey, cmd.Auth); err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true})
			}
		case "push-status":
			if err := pushCapture.SetStatus(cmd.PushStatus); err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true})
			}
		case "push-outcomes":
			outcomes, err := readPushOutcomes(ctx, dataDir)
			if err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true, "outcomes": outcomes})
			}
		case "card":
			if err := mock.InjectCard(cmd.Run, cmd.Kind); err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true})
			}
		case "complete":
			if err := mock.CompleteTurn(cmd.Run, cmd.Text); err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true})
			}
		case "spawn-child":
			cid, err := mock.SpawnChild(cmd.Run)
			if err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true, "child_id": cid})
			}
		case "stats":
			runs, stats := mock.Stats()
			_ = out.Encode(map[string]any{"ok": true, "runs": runs, "stats": stats, "push": pushCapture.State()})
		default:
			_ = out.Encode(map[string]any{"ok": false, "error": "unknown action: " + cmd.Action})
		}
	}
}

func initializeHost(ctx context.Context, h *host.Host, dataDir string) error {
	att, err := host.Attach(ctx, dataDir)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(h.CertificateDER())
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	jar, _ := cookiejar.New(nil)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	defer tr.CloseIdleConnections()
	hc := &http.Client{Transport: tr, Jar: jar, Timeout: 15 * time.Second}
	setHdr := func(hdr http.Header, csrf string) {
		hdr.Set("Origin", h.Origin())
		hdr.Set(api.BrowserHeader, "1")
		hdr.Set("Sec-Fetch-Site", "same-origin")
		hdr.Set("Sec-Fetch-Mode", "cors")
		hdr.Set("Sec-Fetch-Dest", "empty")
		hdr.Set(api.DesktopHeader, att.DesktopCredential)
		if csrf != "" {
			hdr.Set(api.CSRFHeader, csrf)
		}
	}
	password := []byte("isolated v2 acceptance password 2026")
	authRPC := gulv2connect.NewAuthServiceClient(hc, h.Origin())
	setupReq := connect.NewRequest(&gulv2.FirstRunSetupRequest{Password: password})
	setHdr(setupReq.Header(), "")
	setupReq.Header().Set(api.SetupHeader, att.SetupCredential)
	if _, err := authRPC.FirstRunSetup(ctx, setupReq); err != nil {
		return err
	}
	loginReq := connect.NewRequest(&gulv2.LoginRequest{Password: password})
	setHdr(loginReq.Header(), "")
	loginResp, err := authRPC.Login(ctx, loginReq)
	if err != nil {
		return err
	}
	csrf := loginResp.Msg.Session.CsrfToken
	wsRPC := gulv2connect.NewWorkspaceServiceClient(hc, h.Origin())
	rootsReq := connect.NewRequest(&gulv2.WorkspaceServiceListRootsRequest{})
	setHdr(rootsReq.Header(), csrf)
	rootsResp, err := wsRPC.ListRoots(ctx, rootsReq)
	if err != nil || len(rootsResp.Msg.Roots) == 0 {
		return fmt.Errorf("list roots: %v", err)
	}
	regReq := connect.NewRequest(&gulv2.WorkspaceServiceRegisterRequest{
		RootId:       rootsResp.Msg.Roots[0].RootId,
		RelativePath: ".",
	})
	setHdr(regReq.Header(), csrf)
	if _, err := wsRPC.Register(ctx, regReq); err != nil {
		return err
	}
	return nil
}
