package main

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/gateway"
	"github.com/rootkernel/gul/internal/host"
)

const browserRequestSchema = "gul.native-browser-request/v1"
const browserFirst = "GUL_UI_FIRST"
const browserSecond = "GUL_UI_SECOND"
const freshBrowserCase = "fresh-session"

func browserCandidate(schema string, cases []string, candidate, commit string, images map[string]image) error {
	if schema != browserRequestSchema || len(cases) != 1 || (cases[0] != "existing-session" && cases[0] != publicationCase && cases[0] != freshBrowserCase) {
		return errors.New("closed existing-Session browser tuple required")
	}
	if cases[0] == freshBrowserCase {
		if candidate != gateway.Codex169Candidate || len(images) != 5 {
			return errors.New("fresh browser requires exact Codex169 tuple")
		}
		if _, err := functionalDevelopmentCandidate("core", candidate, commit, images); err != nil {
			return err
		}
		for _, name := range []string{"gul", "h3", "codex", "companion", "driver"} {
			if images[name].Path == "" || len(images[name].SHA256) != 64 {
				return errors.New("fresh browser image inventory differs")
			}
		}
		return nil
	}
	return specialistImageTuple(candidate, commit, images)
}

func specialistImageTuple(candidate, commit string, images map[string]image) error {
	if candidate != gateway.NativeSpecialistCandidate || commit != gateway.NativeSpecialistCommit || len(images) != 5 {
		return errors.New("closed native qualification image tuple required")
	}
	for name, digest := range map[string]string{"h3": gateway.NativeSpecialistSHA256,
		"codex":     "97bc82fd46f117cf10efb95e6ff0c81dc4784f5797bcdc2cb75093ba09e4def0",
		"companion": "45acdb759c3ac0a6b30a5107329b364b7ac1579f2cdf270997f03bc8d6365ef6"} {
		if images[name].SHA256 != digest {
			return errors.New("browser native image tuple differs")
		}
	}
	for _, name := range []string{"gul", "h3", "codex", "companion", "driver"} {
		if images[name].Path == "" || len(images[name].SHA256) != 64 {
			return errors.New("browser image inventory differs")
		}
	}
	return nil
}

func browserState(origin string, cookie *http.Cookie) (map[string]any, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Path != "" ||
		cookie == nil || cookie.Name != "__Host-gul-session" || cookie.Value == "" || cookie.Domain != "" ||
		cookie.Path != "/" || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode ||
		cookie.MaxAge <= 0 || !cookie.Expires.After(time.Now()) {
		return nil, errors.New("actual fixture Login cookie attributes or loopback origin differ")
	}
	return map[string]any{"cookies": []any{map[string]any{"name": cookie.Name, "value": cookie.Value,
		"domain": u.Hostname(), "path": cookie.Path, "expires": cookie.Expires.Unix(), "httpOnly": cookie.HttpOnly, "secure": cookie.Secure,
		"sameSite": "Strict"}}, "origins": []any{}}, nil
}

func browserMarker(root, name string) bool {
	_, err := os.Lstat(filepath.Join(root, name))
	if err != nil && !os.IsNotExist(err) {
		panic(err)
	}
	return err == nil
}

func settleBrowserFailure(root string, dispatch func(), observe func() error) error {
	if !browserMarker(root, "ui-close-started") {
		dispatch()
	}
	return observe()
}

// No retry, refresh, replacement Close or Recover is admitted after the UI boundary.
func (r *runner) browserClosed(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	for {
		state, err := r.sessionClient().GetSession(ctx, auth(r, &v2.GetSessionRequest{SessionId: id}, false))
		if err == nil && state.Msg.GetSession().GetState() == v2.SessionState_SESSION_STATE_CLOSED {
			r.record("authoritative-closed", state.Msg)
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("original browser Close not observed Closed within bound")
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (r *runner) browserHistory(id, first string, draftRevision uint64) string {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	for {
		state, err := r.sessionClient().GetSession(ctx, auth(r, &v2.GetSessionRequest{SessionId: id}, false))
		if err == nil && state.Msg.SendEligible {
			second := ""
			for _, attempt := range state.Msg.SubmitAttempts {
				if attempt.Status == v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED && attempt.AcceptedTurnId != "" && attempt.AcceptedTurnId != first {
					if second != "" && second != attempt.AcceptedTurnId {
						panic("more than two native browser Turns")
					}
					if attempt.ConsumedDraftRevision != draftRevision {
						panic("UI Submit consumed a different saved draft")
					}
					second = attempt.AcceptedTurnId
				}
			}
			if second != "" {
				page, e := gulv2connect.NewConversationServiceClient(r.http, r.origin).ListConversation(ctx, auth(r, &v2.ListConversationRequest{SessionId: id, Limit: 100}, false))
				if e == nil {
					firstFinal, secondFinal, secondInput := false, false, false
					for _, item := range page.Msg.Items {
						if item.Kind == v2.ConversationKind_CONVERSATION_KIND_ASSISTANT {
							if item.TurnId == first && len(item.Text) >= 16 && item.Text[:16] == "GUL_GATE_B_FINAL" {
								firstFinal = true
							}
							if item.TurnId == second && len(item.Text) >= 16 && item.Text[:16] == "GUL_GATE_B_FINAL" {
								secondFinal = true
							}
						}
						if item.TurnId == second && item.Kind == v2.ConversationKind_CONVERSATION_KIND_USER && item.Text == browserSecond {
							secondInput = true
						}
					}
					if firstFinal && secondFinal && secondInput {
						r.record("browser-two-turn-state", state.Msg)
						r.record("browser-retained-history", page.Msg)
						return second
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			panic("second UI accepted Turn/history not observed")
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func runBrowserMain(body []byte, approval string) {
	requireNativeDriverBuild()
	var input struct {
		request
		RunRoot              string   `json:"run_root"`
		Cases                []string `json:"cases"`
		DevelopmentCandidate string   `json:"development_candidate"`
		H3Commit             string   `json:"h3_commit"`
	}
	must(json.Unmarshal(body, &input))
	must(browserCandidate(input.Schema, input.Cases, input.DevelopmentCandidate, input.H3Commit, input.Images))
	for name, img := range input.Images {
		if digestFile(img.Path) != img.SHA256 {
			panic("browser image changed: " + name)
		}
	}
	evidence, err := os.OpenFile(filepath.Join(input.Home, "browser-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	defer evidence.Close()
	r := &runner{input: input.request, developmentCandidate: input.DevelopmentCandidate, evidence: evidence, lastTurn: map[string]string{},
		preexistingNative: nativeCandidates(string(nativeProcessTable()), input.Images["codex"].Path, os.Getuid(), nil)}
	id := ""
	workspace := ""
	fresh := input.Cases[0] == freshBrowserCase
	closed := false
	defer func() {
		failure := recover()
		logical := closed
		identityKnown := true
		if fresh && id == "" && r.http != nil {
			var err error
			id, err = r.freshBrowserBinding(workspace)
			identityKnown = err == nil
		}
		if !closed && id != "" && r.http != nil {
			logical = settleBrowserFailure(input.RunRoot, func() {
				_, e := r.operatorClient().Close(context.Background(), auth(r, &v2.CloseRequest{SessionId: id, ClientRequestId: "browser-failure-cleanup-" + id, Confirmed: true, InterruptConsent: true}, true))
				if e != nil {
					_ = json.NewEncoder(evidence).Encode(map[string]any{"kind": "browser-cleanup-close-error", "code": connect.CodeOf(e).String()})
				}
			}, func() error { return r.browserClosed(id) }) == nil
		}
		// Preserve the live fixture for exact recovery when public closure is unknown.
		stopped := false
		if identityKnown && (id == "" || logical) {
			stopped = r.stop() == nil
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"schema": "gul.native-browser-driver-result/v1", "functional_complete": failure == nil,
			"logical_cleanup": logical, "owned_gul_stopped": stopped, "failure": fmt.Sprint(failure), "approval_sha256": approval, "full_task_pass": false})
		if failure != nil || !logical || !stopped {
			os.Exit(1)
		}
	}()
	provisioning, err := os.ReadFile(input.ProvisioningFile)
	must(err)
	target, err := os.OpenFile(filepath.Join(input.Data, "provisioning-input.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	_, err = target.Write(provisioning)
	must(err)
	must(target.Close())
	if fresh {
		must(prepareBrowserDefaults(input.request))
	}
	must(r.start())
	firstPrompt := browserFirst
	if input.Cases[0] == publicationCase {
		firstPrompt = publicationPrimary
	}
	workspace = r.readyWorkspace()
	first := ""
	if fresh {
		unseeded, err := r.freshBrowserBinding(workspace)
		must(err)
		if unseeded != "" {
			panic("fresh browser fixture already has a Session")
		}
		settings, err := gulv2connect.NewSettingsServiceClient(r.http, r.origin).Get(context.Background(), auth(r, &v2.SettingsServiceGetRequest{}, false))
		must(err)
		r.record("browser-managed-defaults", settings.Msg)
		if settings.Msg.GetResolvedDefaults().GetProfile() == "" {
			panic("managed UI defaults unresolved")
		}
	} else {
		created := r.createMode(workspace, "browser-"+input.Cases[0], firstPrompt, v2.SessionMode_SESSION_MODE_READ_ONLY)
		id = created.Session.SessionId
		first = r.lastTurn[id]
		if first == "" {
			panic("seeded first Turn identity missing")
		}
		r.final(id)
		r.observeNativeHome()
	}
	var publication *publicationReceipt
	if input.Cases[0] == publicationCase {
		r.observeNativeCodeHome(r.input.ObserverCodexHome)
		publication = r.publicationProof(approval)
		r.publicationInventory(publication, approval, id, false)
		r.readPublication(id, publication, "before-restart")
		must(r.stop())
		must(r.start())
		r.readPublication(id, publication, "after-restart")
	}
	state, err := browserState(r.origin, r.browserCookie)
	must(err)
	must(writeM2PrivateReceiptAtomic(filepath.Join(input.RunRoot, "browser", "auth-state.json"), state))
	attachment, err := host.Attach(context.Background(), input.Data)
	must(err)
	cert, err := x509.ParseCertificate(attachment.CertificateDER)
	must(err)
	pin := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	must(writeM2PrivateReceiptAtomic(filepath.Join(input.Home, "browser-ready.json"), map[string]any{"origin": r.origin, "session_id": id, "first_turn_id": first, "fresh_creation": fresh, "spki_pin": base64.StdEncoding.EncodeToString(pin[:])}))
	deadline := time.Now().Add(600 * time.Second)
	savedRevision := uint64(0)
	second := ""
	for {
		if time.Now().After(deadline) {
			panic("bounded browser operation expired")
		}
		if fresh && id == "" && browserMarker(input.RunRoot, "observe-created") {
			id, err = r.freshBrowserBinding(workspace)
			must(err)
			if id == "" {
				panic("UI creation was not observed")
			}
			first = r.freshBrowserFirst(id)
			r.observeNativeHome()
			must(writeM2PrivateReceiptAtomic(filepath.Join(input.RunRoot, "browser-created-observed.json"), map[string]any{"session_id": id, "first_turn_id": first}))
		}
		if publication != nil {
			if browserMarker(input.RunRoot, "browser-stop") {
				if !browserMarker(input.RunRoot, "ui-close-started") {
					panic("published-result UI Close marker missing")
				}
				must(r.browserClosed(id))
				closed = true
				r.readPublication(id, publication, "after-ui-close")
				r.publicationInventory(publication, approval, id, true)
				return
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if id != "" && browserMarker(input.RunRoot, "observe-draft") && savedRevision == 0 {
			draft, e := r.sessionClient().GetDraft(context.Background(), auth(r, &v2.GetDraftRequest{SessionId: id}, false))
			must(e)
			if draft.Msg.Content != browserSecond || draft.Msg.Revision == 0 {
				panic("UI saved draft not observed")
			}
			savedRevision = draft.Msg.Revision
			r.record("browser-saved-draft", draft.Msg)
			must(writeM2PrivateReceiptAtomic(filepath.Join(input.RunRoot, "browser-draft-observed.json"), map[string]any{"revision": savedRevision, "content": browserSecond, "session_id": id}))
		}
		if id != "" && browserMarker(input.RunRoot, "observe-final") && second == "" {
			if savedRevision == 0 {
				panic("saved draft evidence precedes SECOND")
			}
			second = r.browserHistory(id, first, savedRevision)
			must(writeM2PrivateReceiptAtomic(filepath.Join(input.RunRoot, "browser-final-observed.json"), map[string]any{"first_turn_id": first, "second_turn_id": second, "session_id": id}))
		}
		if browserMarker(input.RunRoot, "browser-stop") {
			if savedRevision == 0 || second == "" || !browserMarker(input.RunRoot, "ui-close-started") {
				panic("UI observation milestones incomplete")
			}
			must(r.browserClosed(id))
			closed = true
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
