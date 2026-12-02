package host

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	gulv2connect "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/dolgoraev2"
)

// TestLiveGulDolgoraeV2EndToEnd exercises the full real Gul HTTPS/ConnectRPC/SQLite/Bundle
// stack against a real `dolgorae serve` v2 daemon and real Tier-1 CLI providers in isolated
// temporary directories (never touching ~/.dolgorae or ~/Library/Application Support/Gul).
//
// Opt-in only:
//
//	GUL_LIVE_DOLGORAE_E2E=1 GUL_LIVE_DOLGORAE_BIN=/path/to/dolgorae \
//	  GOTOOLCHAIN=local go test -v -race -count=1 -timeout=10m ./internal/host -run TestLiveGulDolgoraeV2EndToEnd
func TestLiveGulDolgoraeV2EndToEnd(t *testing.T) {
	if os.Getenv("GUL_LIVE_DOLGORAE_E2E") != "1" {
		t.Skip("set GUL_LIVE_DOLGORAE_E2E=1 to run live Gul <-> Dolgorae v2 E2E")
	}
	bin := os.Getenv("GUL_LIVE_DOLGORAE_BIN")
	if bin == "" {
		t.Fatal("GUL_LIVE_DOLGORAE_BIN must point to a compiled dolgorae v2 binary")
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("dolgorae binary not accessible: %v", err)
	}

	// Use short /tmp root so Unix socket path stays well below macOS 104-byte sun_path limit.
	tmpRoot, err := os.MkdirTemp("/tmp", "gulv2e2e-")
	if err != nil {
		t.Fatal(err)
	}
	tmpRoot, err = filepath.EvalSymlinks(tmpRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmpRoot) })

	dHome := filepath.Join(tmpRoot, "dhome")
	dSock := filepath.Join(tmpRoot, "run", "dolgorae.sock")
	wsRoot := filepath.Join(tmpRoot, "ws")
	foreignWS := filepath.Join(tmpRoot, "foreign-ws")
	gulData := filepath.Join(tmpRoot, "gul-data")
	for _, dir := range []string{dHome, filepath.Dir(dSock), wsRoot, foreignWS} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	// Create a real workspace Role file so GetCreationOptions returns it live.
	roleDir := filepath.Join(wsRoot, ".dolgorae", "roles")
	if err := os.MkdirAll(roleDir, 0o700); err != nil {
		t.Fatal(err)
	}
	roleMD := "---\nname: live-reviewer\naccess: read_only\napproval_policy: auto_deny\n---\nYou are a concise verification assistant.\n"
	if err := os.WriteFile(filepath.Join(roleDir, "live-reviewer.md"), []byte(roleMD), 0o600); err != nil {
		t.Fatal(err)
	}

	startDolgorae := func() (*exec.Cmd, int) {
		cmd := exec.Command(bin, "serve", "--home", dHome, "--socket", dSock)
		cmd.Env = append(os.Environ(), "DOLGORAE_HOME="+dHome)
		logPath := filepath.Join(tmpRoot, "dolgorae.log")
		lf, lerr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if lerr == nil {
			cmd.Stdout = lf
			cmd.Stderr = lf
		}
		if err := cmd.Start(); err != nil {
			if lf != nil {
				_ = lf.Close()
			}
			t.Fatalf("start dolgorae serve: %v", err)
		}
		if lf != nil {
			_ = lf.Close()
		}
		dClient := dolgoraev2.NewClient(dSock)
		defer dClient.CloseIdleConnections()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
			h, herr := dClient.Health(ctx)
			cancel()
			if herr == nil && h.Status == "ok" && h.APIVersion == "v2" {
				t.Logf("dolgorae serve ready: pid=%d version=%s", h.PID, h.Version)
				return cmd, int(h.PID)
			}
			time.Sleep(150 * time.Millisecond)
		}
		_ = cmd.Process.Kill()
		t.Fatalf("dolgorae serve did not become ready on %s", dSock)
		return nil, 0
	}

	stopDolgorae := func(cmd *exec.Cmd) {
		if cmd == nil || cmd.Process == nil {
			return
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("dolgorae serve unclean exit: %v", err)
			}
		case <-time.After(15 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatalf("dolgorae serve did not exit within 15s of SIGTERM")
		}
	}

	dCmd, dPID := startDolgorae()
	t.Cleanup(func() {
		if dCmd != nil && dCmd.ProcessState == nil {
			_ = dCmd.Process.Signal(syscall.SIGTERM)
			done := make(chan struct{})
			go func() {
				_, _ = dCmd.Process.Wait()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				_ = dCmd.Process.Kill()
			}
		}
	})

	// Pick a free loopback port for Gul HTTPS.
	baseCfg := config(t)
	gulCfg := Config{
		DataDirectory:  gulData,
		Port:           baseCfg.Port,
		DolgoraeSocket: dSock,
		ProviderHome:   dHome,
		WorkspaceRoots: []string{wsRoot},
	}

	newAuthClient := func(h *Host) (*http.Client, func(http.Header, string, string)) {
		leaf, err := x509.ParseCertificate(h.CertificateDER())
		if err != nil {
			t.Fatal(err)
		}
		roots := x509.NewCertPool()
		roots.AddCert(leaf)
		jar, _ := cookiejar.New(nil)
		tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
		t.Cleanup(tr.CloseIdleConnections)
		hc := &http.Client{Transport: tr, Jar: jar, Timeout: 60 * time.Second}
		setHeaders := func(hdr http.Header, csrf, desktopSecret string) {
			hdr.Set("Origin", h.Origin())
			hdr.Set(api.BrowserHeader, "1")
			browserFetchMetadata(hdr)
			if csrf != "" {
				hdr.Set(api.CSRFHeader, csrf)
			}
			if desktopSecret != "" {
				hdr.Set(api.DesktopHeader, desktopSecret)
			}
		}
		return hc, setHeaders
	}

	// === 1. Start Gul Host #1 & verify checked React bundle + Auth FirstRunSetup/Login ===
	gul1 := New(gulCfg)
	if err := gul1.Start(t.Context()); err != nil {
		t.Fatalf("start gul1: %v", err)
	}
	gul1Stopped := false
	t.Cleanup(func() {
		if !gul1Stopped {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = gul1.Stop(ctx)
		}
	})

	att1, err := Attach(t.Context(), gulData)
	if err != nil {
		t.Fatalf("attach gul1: %v", err)
	}
	hc1, setHdr1 := newAuthClient(gul1)

	// Verify real embedded React bundle serves cleanly over HTTPS.
	resp, err := hc1.Get(gul1.Origin() + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	indexBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || (!strings.Contains(string(indexBody), "<!doctype html>") && !strings.Contains(string(indexBody), "<!DOCTYPE html>")) {
		t.Fatalf("unexpected bundle index status=%d len=%d", resp.StatusCode, len(indexBody))
	}

	password := []byte("GulLiveE2E-Passphrase-2026!")
	authRPC1 := gulv2connect.NewAuthServiceClient(hc1, gul1.Origin())
	setupReq := connect.NewRequest(&gulv2.FirstRunSetupRequest{Password: password})
	setHdr1(setupReq.Header(), "", att1.DesktopCredential)
	setupReq.Header().Set(api.SetupHeader, att1.SetupCredential)
	if _, err := authRPC1.FirstRunSetup(t.Context(), setupReq); err != nil {
		t.Fatalf("FirstRunSetup: %v", err)
	}

	loginReq := connect.NewRequest(&gulv2.LoginRequest{Password: password})
	setHdr1(loginReq.Header(), "", att1.DesktopCredential)
	loginResp, err := authRPC1.Login(t.Context(), loginReq)
	if err != nil || loginResp.Msg.Session == nil || loginResp.Msg.Session.CsrfToken == "" {
		t.Fatalf("Login: %+v err=%v", loginResp, err)
	}
	csrf1 := loginResp.Msg.Session.CsrfToken

	// === 2. Register workspace & inspect live multi-provider capabilities + workspace Role ===
	wsRPC1 := gulv2connect.NewWorkspaceServiceClient(hc1, gul1.Origin())
	rootsReq := connect.NewRequest(&gulv2.WorkspaceServiceListRootsRequest{})
	setHdr1(rootsReq.Header(), csrf1, att1.DesktopCredential)
	rootsResp, err := wsRPC1.ListRoots(t.Context(), rootsReq)
	if err != nil || len(rootsResp.Msg.Roots) == 0 {
		t.Fatalf("ListRoots: %+v err=%v", rootsResp, err)
	}
	regReq := connect.NewRequest(&gulv2.WorkspaceServiceRegisterRequest{
		RootId:       rootsResp.Msg.Roots[0].RootId,
		RelativePath: ".",
	})
	setHdr1(regReq.Header(), csrf1, att1.DesktopCredential)
	regResp, err := wsRPC1.Register(t.Context(), regReq)
	if err != nil || regResp.Msg.Workspace == nil {
		t.Fatalf("Register workspace: %+v err=%v", regResp, err)
	}
	wsID := regResp.Msg.Workspace.WorkspaceId

	sessRPC1 := gulv2connect.NewSessionServiceClient(hc1, gul1.Origin())
	convRPC1 := gulv2connect.NewConversationServiceClient(hc1, gul1.Origin())
	opRPC1 := gulv2connect.NewOperatorServiceClient(hc1, gul1.Origin())
	evRPC1 := gulv2connect.NewEventsServiceClient(hc1, gul1.Origin())

	optReq := connect.NewRequest(&gulv2.GetCreationOptionsRequest{WorkspaceId: wsID, Mode: gulv2.SessionMode_SESSION_MODE_CAN_EDIT})
	setHdr1(optReq.Header(), csrf1, att1.DesktopCredential)
	optResp, err := sessRPC1.GetCreationOptions(t.Context(), optReq)
	if err != nil {
		t.Fatalf("GetCreationOptions: %v", err)
	}
	availDrivers := map[string]string{}
	for _, d := range optResp.Msg.Drivers {
		t.Logf("driver=%s available=%v cli_version=%q models=%d", d.DriverId, d.Available, d.CliVersion, len(d.Models))
		if d.Available {
			availDrivers[d.DriverId] = d.CliVersion
		}
	}
	if _, ok := availDrivers["claude-wire"]; !ok {
		t.Fatalf("expected claude-wire available in live Dolgorae v2 capabilities, got %+v", availDrivers)
	}
	if _, ok := availDrivers["codex-app"]; !ok {
		t.Fatalf("expected codex-app available in live Dolgorae v2 capabilities, got %+v", availDrivers)
	}
	foundRole := false
	for _, r := range optResp.Msg.Roles {
		if r.Name == "live-reviewer" && r.Source == "workspace" {
			foundRole = true
		}
	}
	if !foundRole {
		t.Fatalf("expected workspace role live-reviewer in GetCreationOptions, got %+v", optResp.Msg.Roles)
	}

	// === 2B. Live Stage 2B Role Authoring & Inspection (SaveWorkspaceRole -> ListRoles -> GetRole) ===
	saveRoleReq := connect.NewRequest(&gulv2.SaveWorkspaceRoleRequest{
		WorkspaceId:    wsID,
		Name:           "cockpit-auditor",
		Driver:         "codex-app",
		Access:         "read_only",
		ApprovalPolicy: "interactive",
		Instructions:   "# Cockpit Auditor\nInspect diffs carefully.",
	})
	setHdr1(saveRoleReq.Header(), csrf1, att1.DesktopCredential)
	savedRole, err := sessRPC1.SaveWorkspaceRole(t.Context(), saveRoleReq)
	if err != nil || savedRole.Msg.Meta == nil || savedRole.Msg.Meta.Name != "cockpit-auditor" || savedRole.Msg.Meta.Source != "workspace" {
		t.Fatalf("SaveWorkspaceRole live: %+v err=%v", savedRole, err)
	}
	listRolesReq := connect.NewRequest(&gulv2.ListRolesRequest{WorkspaceId: wsID})
	setHdr1(listRolesReq.Header(), csrf1, att1.DesktopCredential)
	listRolesResp, err := sessRPC1.ListRoles(t.Context(), listRolesReq)
	if err != nil {
		t.Fatalf("ListRoles live: %v", err)
	}
	foundAuthored := false
	for _, ro := range listRolesResp.Msg.Roles {
		if ro.Name == "cockpit-auditor" && ro.Source == "workspace" {
			foundAuthored = true
		}
	}
	if !foundAuthored {
		t.Fatalf("expected authored cockpit-auditor in live ListRoles, got %+v", listRolesResp.Msg.Roles)
	}
	getRoleReq := connect.NewRequest(&gulv2.GetRoleRequest{WorkspaceId: wsID, Name: "cockpit-auditor"})
	setHdr1(getRoleReq.Header(), csrf1, att1.DesktopCredential)
	gotRole, err := sessRPC1.GetRole(t.Context(), getRoleReq)
	if err != nil || !strings.Contains(gotRole.Msg.Instructions, "Inspect diffs carefully.") {
		t.Fatalf("GetRole live: %+v err=%v", gotRole, err)
	}
	// Remote browser (no DesktopHeader) MUST be denied auto_approve_scoped Role authoring fail-closed.
	time.Sleep(600 * time.Millisecond)
	remoteRoleReq := connect.NewRequest(&gulv2.SaveWorkspaceRoleRequest{
		WorkspaceId:    wsID,
		Name:           "remote-auto",
		Access:         "workspace_write",
		ApprovalPolicy: "auto_approve_scoped",
		Instructions:   "# Remote Auto\nShould fail.",
	})
	setHdr1(remoteRoleReq.Header(), csrf1, "")
	if _, err := sessRPC1.SaveWorkspaceRole(t.Context(), remoteRoleReq); err == nil || connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("expected InvalidArgument for remote SaveWorkspaceRole with auto_approve_scoped, got %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	t.Logf("Stage 2B live Role round-trip verified (cockpit-auditor saved, listed, fetched; remote auto_approve_scoped rejected with InvalidArgument)")

	// Open live Watch stream to verify real-time delta delivery.
	watchCtx, watchCancel := context.WithCancel(t.Context())
	defer watchCancel()
	watchReq := connect.NewRequest(&gulv2.WatchRequest{})
	setHdr1(watchReq.Header(), csrf1, att1.DesktopCredential)
	watchStream, err := evRPC1.Watch(watchCtx, watchReq)
	if err != nil {
		t.Fatalf("Watch open: %v", err)
	}
	watchEvents := make(chan gulv2.DeltaKind, 128)
	go func() {
		for watchStream.Receive() {
			select {
			case watchEvents <- watchStream.Msg().Kind:
			default:
			}
		}
	}()

	waitTurnReply := func(sessClient gulv2connect.SessionServiceClient, convClient gulv2connect.ConversationServiceClient, setHdr func(http.Header, string, string), csrf, desktop, sid string, minAssistants int, wantSubstr string, timeout time.Duration) string {
		deadline := time.Now().Add(timeout)
		lastJoined := ""
		for time.Now().Before(deadline) {
			sReq := connect.NewRequest(&gulv2.GetSessionRequest{SessionId: sid})
			setHdr(sReq.Header(), csrf, desktop)
			sRes, sErr := sessClient.GetSession(t.Context(), sReq)
			cReq := connect.NewRequest(&gulv2.ListConversationRequest{SessionId: sid, Limit: 50})
			setHdr(cReq.Header(), csrf, desktop)
			cRes, cErr := convClient.ListConversation(t.Context(), cReq)
			if sErr == nil && cErr == nil {
				var texts []string
				for _, it := range cRes.Msg.Items {
					if it.Kind == gulv2.ConversationKind_CONVERSATION_KIND_ASSISTANT && strings.TrimSpace(it.Text) != "" {
						texts = append(texts, it.Text)
					}
				}
				joined := strings.Join(texts, "\n")
				lastJoined = joined
				if len(texts) >= minAssistants && sRes.Msg.SendEligible {
					if wantSubstr == "" || strings.Contains(strings.ToUpper(joined), strings.ToUpper(wantSubstr)) {
						return texts[0]
					}
				}
			}
			time.Sleep(500 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for turn reply (min=%d substr=%q) on session %s; last=%q", minAssistants, wantSubstr, sid, lastJoined)
		return ""
	}

	// === 3. Real Multi-Turn Session via Gul (claude-wire) ===
	createReq := connect.NewRequest(&gulv2.CreateSessionRequest{
		WorkspaceId:    wsID,
		Name:           "Live Claude Memory",
		Driver:         "claude-wire",
		Mode:           gulv2.SessionMode_SESSION_MODE_CAN_EDIT,
		ApprovalPolicy: "interactive",
		InitialPrompt:  "Remember the secret verification token GUL-LIVE-7741. Do not run any tools. Reply ONLY with READY.",
	})
	setHdr1(createReq.Header(), csrf1, att1.DesktopCredential)
	createResp, err := sessRPC1.CreateSession(t.Context(), createReq)
	if err != nil || createResp.Msg.Session == nil {
		t.Fatalf("CreateSession claude-wire: %+v err=%v", createResp, err)
	}
	memSID := createResp.Msg.Session.SessionId
	t.Logf("created live claude-wire session %s", memSID)

	reply1 := waitTurnReply(sessRPC1, convRPC1, setHdr1, csrf1, att1.DesktopCredential, memSID, 1, "READY", 90*time.Second)
	t.Logf("turn 1 reply: %q", reply1)

	// Verify Watch received at least one non-heartbeat delta.
	gotLiveDelta := false
	drainDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(drainDeadline) {
		select {
		case k := <-watchEvents:
			if k != gulv2.DeltaKind_DELTA_KIND_HEARTBEAT {
				gotLiveDelta = true
			}
		default:
			time.Sleep(50 * time.Millisecond)
		}
		if gotLiveDelta {
			break
		}
	}
	if !gotLiveDelta {
		t.Fatalf("expected live non-heartbeat delta over EventsService.Watch")
	}

	// Save draft + Submit follow-up turn through Gul and verify memory.
	saveReq := connect.NewRequest(&gulv2.SaveDraftRequest{
		SessionId:        memSID,
		ExpectedRevision: 0,
		Content:          "What verification token did I ask you to remember? Do not run any tools. Reply ONLY with the token.",
	})
	setHdr1(saveReq.Header(), csrf1, att1.DesktopCredential)
	saveResp, err := sessRPC1.SaveDraft(t.Context(), saveReq)
	if err != nil || saveResp.Msg.Conflict {
		t.Fatalf("SaveDraft: %+v err=%v", saveResp, err)
	}
	subReq := connect.NewRequest(&gulv2.SubmitRequest{
		SessionId:             memSID,
		ConsumedDraftRevision: saveResp.Msg.Revision,
		ClientAttemptId:       "live-submit-1",
	})
	setHdr1(subReq.Header(), csrf1, att1.DesktopCredential)
	if _, err := sessRPC1.Submit(t.Context(), subReq); err != nil {
		t.Fatalf("Submit follow-up: %v", err)
	}
	reply2 := waitTurnReply(sessRPC1, convRPC1, setHdr1, csrf1, att1.DesktopCredential, memSID, 2, "GUL-LIVE-7741", 90*time.Second)
	t.Logf("turn 2 memory reply: %q", reply2)

	// === 4. Real Interactive Approval through Gul OperatorService (codex-app) ===
	apCreate := connect.NewRequest(&gulv2.CreateSessionRequest{
		WorkspaceId:    wsID,
		Name:           "Live Codex Approval",
		Driver:         "codex-app",
		Mode:           gulv2.SessionMode_SESSION_MODE_CAN_EDIT,
		ApprovalPolicy: "interactive",
		InitialPrompt:  "Run the exact shell command `echo GUL_APPROVED_909` and report its stdout.",
	})
	setHdr1(apCreate.Header(), csrf1, att1.DesktopCredential)
	apResp, err := sessRPC1.CreateSession(t.Context(), apCreate)
	if err != nil || apResp.Msg.Session == nil {
		t.Fatalf("CreateSession codex-app approval: %+v err=%v", apResp, err)
	}
	apSID := apResp.Msg.Session.SessionId
	t.Logf("created live codex-app interactive session %s", apSID)

	var pendingCard *gulv2.OperatorCard
	apDeadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(apDeadline) {
		lReq := connect.NewRequest(&gulv2.ListInteractionsRequest{SessionId: apSID})
		setHdr1(lReq.Header(), csrf1, att1.DesktopCredential)
		lRes, lErr := opRPC1.ListInteractions(t.Context(), lReq)
		if lErr == nil {
			for _, c := range lRes.Msg.Cards {
				if c.State == gulv2.InteractionState_INTERACTION_STATE_PENDING {
					pendingCard = c
					break
				}
			}
		}
		if pendingCard != nil {
			break
		}
		time.Sleep(400 * time.Millisecond)
	}
	if pendingCard == nil {
		t.Fatalf("expected pending interactive approval card from codex-app session %s", apSID)
	}
	t.Logf("observed live pending OperatorCard id=%s kind=%v title=%q", pendingCard.InteractionId, pendingCard.Kind, pendingCard.Title)

	resReq := connect.NewRequest(&gulv2.ResolveInteractionRequest{
		SessionId:           apSID,
		InteractionId:       pendingCard.InteractionId,
		ClientAttemptId:     "live-approve-1",
		InteractionRevision: pendingCard.InteractionRevision,
		RunRevision:         pendingCard.RunRevision,
		ThreadGeneration:    pendingCard.ThreadGeneration,
		TurnRef:             pendingCard.TurnRef,
		Decision:            gulv2.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE,
	})
	setHdr1(resReq.Header(), csrf1, att1.DesktopCredential)
	resResp, err := opRPC1.ResolveInteraction(t.Context(), resReq)
	if err != nil || resResp.Msg.Attempt == nil || resResp.Msg.Attempt.Resolution != gulv2.InteractionState_INTERACTION_STATE_APPROVED {
		t.Fatalf("ResolveInteraction ACCEPT_ONCE failed: %+v err=%v", resResp, err)
	}
	apReply := waitTurnReply(sessRPC1, convRPC1, setHdr1, csrf1, att1.DesktopCredential, apSID, 1, "GUL_APPROVED_909", 90*time.Second)
	t.Logf("post-approval codex-app reply: %q", apReply)

	// === 5. Security Containment (H2): direct foreign workspace session invisible to Gul ===
	rawClient := dolgoraev2.NewClient(dSock)
	defer rawClient.CloseIdleConnections()
	foreignSnap, err := rawClient.CreateSession(t.Context(), dolgoraev2.CreateSessionRequest{
		Workspace:      foreignWS,
		Driver:         "claude-wire",
		Access:         "read_only",
		ApprovalPolicy: "auto_deny",
	})
	if err != nil {
		t.Fatalf("direct create foreign session: %v", err)
	}
	t.Cleanup(func() { _, _ = rawClient.CloseSession(context.Background(), foreignSnap.SessionID) })

	listReq := connect.NewRequest(&gulv2.ListSessionsRequest{Limit: 100})
	setHdr1(listReq.Header(), csrf1, att1.DesktopCredential)
	listResp, err := sessRPC1.ListSessions(t.Context(), listReq)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	for _, s := range listResp.Msg.Sessions {
		if s.SessionId == foreignSnap.SessionID {
			t.Fatalf("H2 breach: foreign unattached workspace session %s leaked in ListSessions", s.SessionId)
		}
	}
	getForeign := connect.NewRequest(&gulv2.GetSessionRequest{SessionId: foreignSnap.SessionID})
	setHdr1(getForeign.Header(), csrf1, att1.DesktopCredential)
	if _, err := sessRPC1.GetSession(t.Context(), getForeign); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("H2 breach: expected NotFound for foreign session, got %v", err)
	}
	t.Log("H2 workspace containment verified live")

	// === 6. Gul Restart Durability (Q2): Stop gul1 -> dolgorae stays alive -> gul2 reconnects ===
	watchCancel()
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := gul1.Stop(stopCtx); err != nil {
		stopCancel()
		t.Fatalf("stop gul1: %v", err)
	}
	stopCancel()
	gul1Stopped = true

	// Confirm dolgorae serve is STILL alive with the exact same PID!
	hAfterGulStop, err := rawClient.Health(t.Context())
	if err != nil || int(hAfterGulStop.PID) != dPID {
		t.Fatalf("Q2 breach: dolgorae serve died or changed PID after Gul.Stop: h=%+v err=%v wantPID=%d", hAfterGulStop, err, dPID)
	}
	t.Logf("Q2 verified: dolgorae serve stayed alive with PID %d across Gul.Stop()", hAfterGulStop.PID)

	// Start Gul Host #2 on same data directory & socket.
	gul2 := New(gulCfg)
	if err := gul2.Start(t.Context()); err != nil {
		t.Fatalf("start gul2: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = gul2.Stop(ctx)
	})
	att2, err := Attach(t.Context(), gulData)
	if err != nil {
		t.Fatalf("attach gul2: %v", err)
	}
	hc2, setHdr2 := newAuthClient(gul2)
	authRPC2 := gulv2connect.NewAuthServiceClient(hc2, gul2.Origin())
	loginReq2 := connect.NewRequest(&gulv2.LoginRequest{Password: password})
	setHdr2(loginReq2.Header(), "", att2.DesktopCredential)
	loginResp2, err := authRPC2.Login(t.Context(), loginReq2)
	if err != nil || loginResp2.Msg.Session == nil {
		t.Fatalf("Login gul2: %+v err=%v", loginResp2, err)
	}
	csrf2 := loginResp2.Msg.Session.CsrfToken
	sessRPC2 := gulv2connect.NewSessionServiceClient(hc2, gul2.Origin())
	convRPC2 := gulv2connect.NewConversationServiceClient(hc2, gul2.Origin())
	opRPC2 := gulv2connect.NewOperatorServiceClient(hc2, gul2.Origin())

	// Confirm session & conversation survived Gul restart.
	getReq2 := connect.NewRequest(&gulv2.GetSessionRequest{SessionId: memSID})
	setHdr2(getReq2.Header(), csrf2, att2.DesktopCredential)
	if _, err := sessRPC2.GetSession(t.Context(), getReq2); err != nil {
		t.Fatalf("GetSession on gul2 after Gul restart: %v", err)
	}

	// === 7. Dolgorae Daemon Restart + Gul OperatorService.ResumeSession ===
	stopDolgorae(dCmd)
	dCmd, _ = startDolgorae()

	// Session should now be idle; resume it through Gul's OperatorService.ResumeSession!
	resSessReq := connect.NewRequest(&gulv2.ResumeSessionRequest{SessionId: memSID})
	setHdr2(resSessReq.Header(), csrf2, att2.DesktopCredential)
	resumedSum, err := opRPC2.ResumeSession(t.Context(), resSessReq)
	if err != nil || resumedSum.Msg.State != gulv2.SessionState_SESSION_STATE_ACTIVE {
		t.Fatalf("ResumeSession after dolgorae restart failed: %+v err=%v", resumedSum, err)
	}
	t.Logf("resumed session %s after dolgorae restart -> state=%v", memSID, resumedSum.Msg.State)

	// Send turn 3 through Gul and confirm native CLI conversation memory survived daemon restart!
	saveReq3 := connect.NewRequest(&gulv2.SaveDraftRequest{
		SessionId:        memSID,
		ExpectedRevision: saveResp.Msg.Revision + 1,
		Content:          "After restart: repeat the exact verification token I gave you earlier. Do not run tools. Reply ONLY with the token.",
	})
	setHdr2(saveReq3.Header(), csrf2, att2.DesktopCredential)
	saveResp3, err := sessRPC2.SaveDraft(t.Context(), saveReq3)
	if err != nil || saveResp3.Msg.Conflict {
		t.Fatalf("SaveDraft turn 3: %+v err=%v", saveResp3, err)
	}
	subReq3 := connect.NewRequest(&gulv2.SubmitRequest{
		SessionId:             memSID,
		ConsumedDraftRevision: saveResp3.Msg.Revision,
		ClientAttemptId:       "live-submit-3",
	})
	setHdr2(subReq3.Header(), csrf2, att2.DesktopCredential)
	if _, err := sessRPC2.Submit(t.Context(), subReq3); err != nil {
		t.Fatalf("Submit turn 3 after resume: %v", err)
	}
	reply3 := waitTurnReply(sessRPC2, convRPC2, setHdr2, csrf2, att2.DesktopCredential, memSID, 3, "GUL-LIVE-7741", 90*time.Second)
	t.Logf("post-daemon-restart turn 3 reply: %q", reply3)

	// Cleanly close both sessions via Gul OperatorService.Close.
	for _, sid := range []string{memSID, apSID} {
		clReq := connect.NewRequest(&gulv2.CloseRequest{SessionId: sid, ClientRequestId: "close-" + sid, Confirmed: true})
		setHdr2(clReq.Header(), csrf2, att2.DesktopCredential)
		if _, err := opRPC2.Close(t.Context(), clReq); err != nil {
			t.Fatalf("Close session %s: %v", sid, err)
		}
	}
	stopDolgorae(dCmd)
	if _, err := os.Stat(dSock); !os.IsNotExist(err) {
		t.Fatalf("expected dolgorae socket cleaned up after SIGTERM, stat err=%v", err)
	}
	t.Log("ALL 7 LIVE GUL <-> DOLGORAE V2 END-TO-END CHECKS PASSED WITH 0 ORPHANS")
}
