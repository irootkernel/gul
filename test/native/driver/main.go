// The native driver launches the actual Gul executable and uses only its
// generated protected public API for functional lifecycle operations.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/gateway"
	"github.com/rootkernel/gul/internal/host"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type image struct {
	Path   string
	SHA256 string
}
type request struct {
	Schema                    string            `json:"schema"`
	Home                      string            `json:"home"`
	CodexHome                 string            `json:"codex_home"`
	ObserverCodexHome         string            `json:"observer_codex_home"`
	AccountEnvironment        map[string]string `json:"account_environment"`
	Data                      string            `json:"data"`
	Workspace                 string            `json:"workspace"`
	PoolWorkspaces            []string          `json:"pool_workspaces"`
	ProvisioningFile          string            `json:"provisioning_file"`
	PreviousGulSourceCommit   string            `json:"previous_gul_source_commit"`
	PolicyFile                string            `json:"policy_file"`
	QualifiedProfileServerKey string            `json:"qualified_profile_server_key"`
	PrimaryProfileServerKey   string            `json:"primary_profile_server_key,omitempty"`
	Images                    map[string]image  `json:"images"`
	Ports                     map[string]int    `json:"ports"`
}
type runner struct {
	developmentCandidate           string
	collaborationConsent           bool
	input                          request
	command                        *exec.Cmd
	done                           chan error
	http                           *http.Client
	origin, cookie, csrf, password string
	browserCookie                  *http.Cookie
	sessions                       []string
	lastTurn                       map[string]string
	closes                         map[string]*closeProgress
	preexistingNative              map[int]string
	next                           time.Time
	evidence                       *os.File
}

func must(err error) {
	if err != nil {
		var failure *connect.Error
		if errors.As(err, &failure) {
			for _, detail := range failure.Details() {
				if value, decodeErr := detail.Value(); decodeErr == nil {
					if domain, ok := value.(*v2.DomainError); ok {
						fmt.Fprintf(os.Stderr, "public DomainError: code=%s action=%s\n", domain.Code, domain.Action)
					}
				}
			}
		}
		panic(err)
	}
}
func digestFile(path string) string {
	body, e := os.ReadFile(path)
	must(e)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
func (r *runner) record(kind string, message proto.Message) {
	body, e := protojson.Marshal(message)
	must(e)
	must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": kind, "observed_at": time.Now().UTC(), "public_response": json.RawMessage(body)}))
}
func verifyApprovedRequest(body []byte, expected string) error {
	sum := sha256.Sum256(body)
	if len(expected) != 64 || hex.EncodeToString(sum[:]) != expected {
		return errors.New("native request changed after its approved effect packet")
	}
	return nil
}
func (r *runner) start() error { return r.startWithAttachment(host.Attach) }

func (r *runner) startWithAttachment(attach func(context.Context, string) (host.Attachment, error)) error {
	args := []string{"serve", "--data-directory", r.input.Data, "--port", fmt.Sprint(r.input.Ports["gul"]), "--workspace-root", r.input.Workspace}
	for _, ws := range r.input.PoolWorkspaces {
		if strings.TrimSpace(ws) != "" && ws != r.input.Workspace {
			args = append(args, "--workspace-root", ws)
		}
	}
	candidate := gateway.FixedH3Candidate
	if r.developmentCandidate != "" {
		candidate = r.developmentCandidate
	}
	args = append(args, "--dolgorae-executable", r.input.Images["h3"].Path, "--development-provider-candidate", candidate, "--provider-home", r.input.Home, "--policy", "gul-native-gate-b")
	r.command = exec.Command(r.input.Images["gul"].Path, args...)
	r.command.Env = gulEnvironment(os.Environ())
	r.command.Dir = r.input.Workspace
	// Runtime logs stay in the private driver HOME and outside Gul persistence.
	log, e := os.OpenFile(filepath.Join(r.input.Home, "gate-b-gul-process.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	r.command.Stdout = log
	r.command.Stderr = log
	if e = r.command.Start(); e != nil {
		log.Close()
		return e
	}
	r.done = make(chan error, 1)
	go func() { r.done <- r.command.Wait(); log.Close() }()
	deadline := time.Now().Add(120 * time.Second)
	for {
		attachment, e := attach(context.Background(), r.input.Data)
		if e == nil {
			cert, e := x509.ParseCertificate(attachment.CertificateDER)
			if e != nil {
				return e
			}
			pool := x509.NewCertPool()
			pool.AddCert(cert)
			r.http = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}}, Timeout: 30 * time.Second}
			r.origin = attachment.Origin
			if r.password == "" {
				r.password = "isolated native accountless Gul password 2026"
				q := connect.NewRequest(&v2.FirstRunSetupRequest{Password: []byte(r.password)})
				q.Header().Set("Origin", r.origin)
				q.Header().Set(api.BrowserHeader, "1")
				q.Header().Set(api.SetupHeader, attachment.SetupCredential)
				_, e = gulv2connect.NewAuthServiceClient(r.http, r.origin).FirstRunSetup(context.Background(), q)
				if e != nil {
					return e
				}
			}
			q := connect.NewRequest(&v2.LoginRequest{Password: []byte(r.password)})
			q.Header().Set("Origin", r.origin)
			q.Header().Set(api.BrowserHeader, "1")
			login, e := gulv2connect.NewAuthServiceClient(r.http, r.origin).Login(context.Background(), q)
			if e != nil {
				return e
			}
			r.cookie = strings.Split(login.Header().Get("Set-Cookie"), ";")[0]
			for _, cookie := range (&http.Response{Header: login.Header()}).Cookies() {
				if cookie.Name == "__Host-gul-session" {
					r.browserCookie = cookie
				}
			}
			r.csrf = login.Msg.Session.CsrfToken
			return nil
		}
		select {
		case err := <-r.done:
			return fmt.Errorf("actual Gul exited before attachment: %w", err)
		default:
		}
		if time.Now().After(deadline) {
			return errors.New("actual Gul attachment exceeded 120s operation bound")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
func (r *runner) stop() error {
	if r.command == nil {
		return nil
	}
	if e := r.command.Process.Signal(os.Interrupt); e != nil && !errors.Is(e, os.ErrProcessDone) {
		return e
	}
	select {
	case e := <-r.done:
		r.command = nil
		if r.http != nil {
			r.http.CloseIdleConnections()
		}
		return e
	case <-time.After(30 * time.Second):
		return errors.New("owned actual Gul did not settle within Stop budget")
	}
}
func auth[T any](r *runner, body *T, mutation bool) *connect.Request[T] {
	if mutation {
		if wait := time.Until(r.next); wait > 0 {
			time.Sleep(wait)
		}
		r.next = time.Now().Add(510 * time.Millisecond)
	}
	q := connect.NewRequest(body)
	q.Header().Set("Origin", r.origin)
	q.Header().Set(api.BrowserHeader, "1")
	q.Header().Set("Cookie", r.cookie)
	q.Header().Set(api.CSRFHeader, r.csrf)
	return q
}
func (r *runner) sessionClient() gulv2connect.SessionServiceClient {
	return gulv2connect.NewSessionServiceClient(r.http, r.origin)
}

// Creation can include StartRun (30s), lookup (5s), and first SubmitTurn (20s).
func (r *runner) mutationSessionClient() gulv2connect.SessionServiceClient {
	client := *r.http
	client.Timeout = 90 * time.Second
	return gulv2connect.NewSessionServiceClient(&client, r.origin)
}
func (r *runner) operatorClient() gulv2connect.OperatorServiceClient {
	client := *r.http
	client.Timeout = 90 * time.Second
	return gulv2connect.NewOperatorServiceClient(&client, r.origin)
}
func (r *runner) readyWorkspace() string {
	client := gulv2connect.NewWorkspaceServiceClient(r.http, r.origin)
	deadline := time.Now().Add(120 * time.Second)
	var lastError error
	diagnosed := false
	for {
		listed, e := r.sessionClient().ListSessions(context.Background(), auth(r, &v2.ListSessionsRequest{Limit: 1}, false))
		if e != nil {
			lastError = e
		}
		if e == nil && len(listed.Msg.Workspaces) > 0 {
			return listed.Msg.Workspaces[0].WorkspaceId
		}
		if e == nil {
			registered, e := client.Register(context.Background(), auth(r, &v2.WorkspaceServiceRegisterRequest{RootId: "root-1", RelativePath: "."}, true))
			if e == nil && registered.Msg.Workspace != nil {
				return registered.Msg.Workspace.WorkspaceId
			}
			if e != nil {
				lastError = e
			}
		}
		if lastError != nil && !diagnosed {
			diagnostics, err := gulv2connect.NewDiagnosticsServiceClient(r.http, r.origin).GetSummary(context.Background(), auth(r, &v2.GetSummaryRequest{}, false))
			if err == nil {
				r.record("runtime-readiness", diagnostics.Msg)
				health := diagnostics.Msg.ProviderHealth
				if health == "incompatible" || health == "restart_exhausted" || health == "collision" {
					panic("actual runtime readiness refused: " + health)
				}
			}
			diagnosed = true
		}
		if time.Now().After(deadline) {
			panic("actual runtime/workspace readiness exceeded 120s operation bound; last public code: " + connect.CodeOf(lastError).String())
		}
		time.Sleep(200 * time.Millisecond)
	}
}
func (r *runner) create(workspace, name, prompt string) *v2.CreateSessionResponse {
	return r.createMode(workspace, name, prompt, v2.SessionMode_SESSION_MODE_CAN_EDIT)
}
func (r *runner) createMode(workspace, name, prompt string, mode v2.SessionMode) *v2.CreateSessionResponse {
	response, e := r.mutationSessionClient().CreateSession(context.Background(), auth(r, &v2.CreateSessionRequest{WorkspaceId: workspace, Name: name, Mode: mode, InitialPrompt: prompt, ClientAttemptId: "native-create-" + name}, true))
	must(e)
	r.record("create-"+name, response.Msg)
	recovered := response.Msg.Creation != nil && response.Msg.Creation.Status == v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN
	if recovered {
		response.Msg = r.recoverCreation(response.Msg)
	}
	if response.Msg.Session == nil || response.Msg.Creation.Status != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
		panic("actual modern creation not accepted")
	}
	r.sessions = append(r.sessions, response.Msg.Session.SessionId)
	if response.Msg.InitialSubmit != nil {
		r.lastTurn[response.Msg.Session.SessionId] = response.Msg.InitialSubmit.AcceptedTurnId
	} else if recovered && prompt != "" {
		// UNKNOWN creation precedes initial admission; recovery retains its draft.
		r.send(response.Msg.Session.SessionId, prompt, "native-recovered-initial-"+name)
	}
	return response.Msg
}
func (r *runner) save(id, text string) *v2.GetDraftResponse {
	current, e := r.sessionClient().GetDraft(context.Background(), auth(r, &v2.GetDraftRequest{SessionId: id}, false))
	must(e)
	saved, e := r.sessionClient().SaveDraft(context.Background(), auth(r, &v2.SaveDraftRequest{SessionId: id, ExpectedRevision: current.Msg.Revision, Content: text}, true))
	must(e)
	r.record("save-draft", saved.Msg)
	if saved.Msg.Conflict {
		panic("native driver draft CAS conflicted")
	}
	return &v2.GetDraftResponse{Revision: saved.Msg.Revision, Content: saved.Msg.Content, Attachments: saved.Msg.Attachments}
}
func (r *runner) send(id, text, key string) *v2.SubmitAttemptSummary {
	saved := r.save(id, text)
	request := &v2.SubmitRequest{SessionId: id, ConsumedDraftRevision: saved.Revision, ClientAttemptId: key}
	r.waitSendEligible(id)
	response, e := r.mutationSessionClient().Submit(context.Background(), auth(r, request, true))
	for refresh := 0; refresh < 2 && refreshConflict(e); refresh++ {
		must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "submit-refresh-required", "client_attempt_id": key, "consumed_draft_revision": saved.Revision}))
		r.waitSendEligible(id)
		response, e = r.mutationSessionClient().Submit(context.Background(), auth(r, request, true))
	}
	must(e)
	r.record("submit-"+key, response.Msg)
	if response.Msg.GetAttempt().GetStatus() == v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		response.Msg.Attempt, e = r.checkUnknownSubmit(ctx, id, response.Msg.Attempt)
		must(e)
	}
	if response.Msg.Attempt == nil || response.Msg.Attempt.Status != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
		panic("actual submit not accepted")
	}
	r.lastTurn[id] = response.Msg.Attempt.AcceptedTurnId
	return response.Msg.Attempt
}
func (r *runner) final(id string) {
	deadline := time.Now().Add(120 * time.Second)
	for {
		state, e := r.sessionClient().GetSession(context.Background(), auth(r, &v2.GetSessionRequest{SessionId: id}, false))
		if e == nil && state.Msg.SendEligible {
			page, e := gulv2connect.NewConversationServiceClient(r.http, r.origin).ListConversation(context.Background(), auth(r, &v2.ListConversationRequest{SessionId: id, Limit: 10}, false))
			if e == nil {
				for _, item := range page.Msg.Items {
					if r.lastTurn[id] != "" && item.TurnId == r.lastTurn[id] && item.Kind == v2.ConversationKind_CONVERSATION_KIND_ASSISTANT && strings.Contains(item.Text, "GUL_GATE_B_FINAL") {
						r.record("final-conversation", page.Msg)
						return
					}
				}
			}
		}
		if time.Now().After(deadline) {
			panic("native final/Turn settlement exceeded 120s operation bound")
		}
		time.Sleep(100 * time.Millisecond)
	}
}
func (r *runner) answer(id string, protected bool, secret string) {
	deadline := time.Now().Add(120 * time.Second)
	for {
		listed, e := r.operatorClient().ListInteractions(context.Background(), auth(r, &v2.ListInteractionsRequest{SessionId: id}, false))
		if e == nil {
			for _, summary := range listed.Msg.Cards {
				detail, e := r.operatorClient().GetInteraction(context.Background(), auth(r, &v2.GetInteractionRequest{SessionId: id, InteractionId: summary.InteractionId}, false))
				if e != nil || detail.Msg.Card == nil || !detail.Msg.Card.Supported || detail.Msg.Card.State != v2.InteractionState_INTERACTION_STATE_PENDING {
					continue
				}
				card := detail.Msg.Card
				if protected && !card.ContainsProtectedInput {
					panic("native protected-input case lacks protected classification")
				}
				r.record("native-typed-card", detail.Msg)
				q := &v2.ResolveInteractionRequest{SessionId: id, InteractionId: card.InteractionId, ClientAttemptId: "native-answer-" + card.InteractionId, InteractionRevision: card.InteractionRevision, RunRevision: card.RunRevision, ThreadGeneration: card.ThreadGeneration, TurnRef: card.TurnRef, Decision: v2.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE}
				if card.Kind == v2.InteractionKind_INTERACTION_KIND_INPUT {
					q.Decision = v2.InteractionDecision_INTERACTION_DECISION_ANSWER
				}
				if permission := card.GetPermission(); permission != nil {
					q.GrantedPermissions = append([]string(nil), permission.RequestedPermissions...)
				}
				if input := card.GetInput(); input != nil {
					for _, question := range input.Questions {
						q.Answers = append(q.Answers, &v2.InteractionAnswer{QuestionId: question.QuestionId, Values: []string{secret}})
					}
				}
				if mcp := card.GetMcp(); mcp != nil {
					for _, question := range mcp.Questions {
						q.Answers = append(q.Answers, &v2.InteractionAnswer{QuestionId: question.QuestionId, Values: []string{secret}})
					}
				}
				response, e := r.operatorClient().ResolveInteraction(context.Background(), auth(r, q, true))
				must(e)
				r.record("native-answer-receipt", response.Msg)
				for _, answer := range q.Answers {
					clear(answer.Values)
				}
				if response.Msg.Attempt == nil || response.Msg.Attempt.Status != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
					panic("actual native typed decision not accepted")
				}
				return
			}
		}
		if time.Now().After(deadline) {
			panic("native typed Interaction exceeded 120s operation bound")
		}
		time.Sleep(100 * time.Millisecond)
	}
}
func (r *runner) close(id, key string) error {
	if r.closes == nil {
		r.closes = make(map[string]*closeProgress)
	}
	progress, existing := r.closes[id]
	if !existing {
		progress = &closeProgress{Key: key, BaseKey: key}
		r.closes[id] = progress
	}
	if progress.ObservedClosed {
		return nil
	}
	if progress.RecoveryObservationOnly {
		return r.settleClose(id, progress)
	}
	if !progress.Dispatched {
		if err := r.waitCloseEligible(id); err != nil {
			return err
		}
	}
	key = progress.Key
	progress.Status = v2.RunActionStatus_RUN_ACTION_STATUS_UNKNOWN
	progress.Dispatched = true
	response, e := r.operatorClient().Close(context.Background(), auth(r, &v2.CloseRequest{SessionId: id, ClientRequestId: key, Confirmed: true, InterruptConsent: true}, true))
	if e != nil {
		return e
	}
	r.record("consented-close", response.Msg)
	progress.Status = response.Msg.Status
	for progress.Refreshes < 2 && response.Msg.Status == v2.RunActionStatus_RUN_ACTION_STATUS_REJECTED && response.Msg.Action == v2.OperatorAction_OPERATOR_ACTION_REFRESH {
		if err := r.waitCloseEligible(id); err != nil {
			return err
		}
		progress.Refreshes++
		progress.Key = fmt.Sprintf("%s-refresh-%d", progress.BaseKey, progress.Refreshes)
		progress.Status = v2.RunActionStatus_RUN_ACTION_STATUS_UNKNOWN
		response, e = r.operatorClient().Close(context.Background(), auth(r, &v2.CloseRequest{SessionId: id, ClientRequestId: progress.Key, Confirmed: true, InterruptConsent: true}, true))
		if e != nil {
			return e
		}
		r.record("refreshed-consented-close", response.Msg)
		progress.Status = response.Msg.Status
	}
	if response.Msg.Status == v2.RunActionStatus_RUN_ACTION_STATUS_REJECTED {
		return errors.New("public Gul Close rejected: " + response.Msg.Action.String())
	}
	return r.settleClose(id, progress)
}
func gulEnvironment(environment []string) []string {
	out := make([]string, 0, len(environment))
	for _, value := range environment {
		if !strings.HasPrefix(value, "GUL_NATIVE_APPROVED_REQUEST=") && !strings.HasPrefix(value, "GUL_NATIVE_APPROVED_PACKET=") && !strings.HasPrefix(value, "GUL_NATIVE_APPROVED_REQUEST_SHA256=") {
			out = append(out, value)
		}
	}
	return out
}

func eventProgress(value *v2.WatchResponse, last uint64, id string, since time.Time) (uint64, bool, error) {
	if value.Kind == v2.DeltaKind_DELTA_KIND_HEARTBEAT {
		return last, false, nil
	}
	if value.Sequence <= last || value.Kind == v2.DeltaKind_DELTA_KIND_RESYNC {
		return last, false, errors.New("public event replay or resync during reconnect")
	}
	match := value.SessionId == id && value.Kind == v2.DeltaKind_DELTA_KIND_CONVERSATION && value.EmittedAt != nil && !value.EmittedAt.AsTime().Before(since)
	return value.Sequence, match, nil
}

func (r *runner) eventReconnect(id string) {
	client := gulv2connect.NewEventsServiceClient(r.http, r.origin)
	receive := func(after uint64, since time.Time) <-chan *v2.WatchResponse {
		result := make(chan *v2.WatchResponse, 1)
		go func() {
			var observed *v2.WatchResponse
			// Publish only after Close and cancellation settle this client stream.
			defer func() { result <- observed; close(result) }()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			stream, e := client.Watch(ctx, auth(r, &v2.WatchRequest{StreamId: "native-event-reconnect", AfterSeq: after}, false))
			if e != nil {
				return
			}
			defer stream.Close()
			last := after
			for stream.Receive() {
				value := stream.Msg()
				next, match, err := eventProgress(value, last, id, since)
				if err != nil {
					return
				}
				last = next
				if match {
					observed = proto.Clone(value).(*v2.WatchResponse)
					return
				}
			}
		}()
		return result
	}
	_, err := client.Focus(context.Background(), auth(r, &v2.FocusRequest{StreamId: "native-event-reconnect", SessionIds: []string{id}, Visible: true}, false))
	must(err)
	first := receive(0, time.Now())
	r.send(id, "GUL_GATE_B_NEXT event reconnect first", "event-first")
	r.final(id)
	received := <-first
	if received == nil {
		panic("public event stream delivered no correlated sequence")
	}
	r.record("public-event", received)
	seq := received.Sequence
	// Produce a real native Turn while disconnected, then require its retained
	// provider-derived conversation delta through the resumed public stream.
	began := time.Now()
	r.send(id, "GUL_GATE_B_NEXT event reconnect second", "event-second")
	r.final(id)
	second := receive(seq, began)
	received = <-second
	if received == nil || received.Sequence <= seq {
		panic("public event reconnect did not resume after original sequence")
	}
	r.record("public-event-reconnected", received)
}
func (r *runner) run() {
	r.runLifecycle(true)
}

func (r *runner) runLifecycle(injectedReplay bool) {
	must(r.start())
	workspace := r.readyWorkspace()
	first := r.create(workspace, "first", "GUL_GATE_B_WRITE first")
	if first.InitialSubmit == nil || first.InitialSubmit.Status != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
		panic("actual first WRITE was not accepted")
	}
	id := first.Session.SessionId
	r.final(id)
	r.observeAcceptedPolicy()
	r.observeNativeHome()
	r.send(id, "GUL_GATE_B_PERMISSION native decision", "permission")
	r.observeNativeHome()
	r.answer(id, false, "bounded ordinary answer")
	r.final(id)
	secret := "gate-b-protected-canary-917618"
	r.send(id, "GUL_GATE_B_SECRET native input", "secret")
	r.answer(id, true, secret)
	r.final(id)
	r.send(id, "GUL_GATE_B_NEXT explicit follow-up", "next")
	r.final(id)
	// Writable StartRun itself refuses a competing writer before allocating a
	// second Session. Exercise that definitive refusal and its original key.
	second, e := r.sessionClient().CreateSession(context.Background(), auth(r, &v2.CreateSessionRequest{WorkspaceId: workspace, Name: "second", Mode: v2.SessionMode_SESSION_MODE_CAN_EDIT, InitialPrompt: "GUL_GATE_B_WRITE retry", ClientAttemptId: "native-create-second"}, true))
	must(e)
	r.record("create-second-refused", second.Msg)
	if second.Msg.Creation == nil || second.Msg.Creation.Status != v2.AttemptStatus_ATTEMPT_STATUS_REJECTED || second.Msg.Creation.RefusalCode != "WRITER_BUSY" || second.Msg.Session != nil {
		panic("expected original typed creation writer refusal was not observed")
	}
	attempt := second.Msg.Creation.AttemptId
	retryAllowed := second.Msg.Creation.RetryAllowed
	must(r.close(id, "close-first"))
	checked, e := r.mutationSessionClient().RecoverCreation(context.Background(), auth(r, &v2.RecoverCreationRequest{ClientAttemptId: "native-create-second", Action: v2.CreationRecoveryAction_CREATION_RECOVERY_ACTION_CHECK_STATUS}, true))
	must(e)
	r.record("original-key-lookup", checked.Msg)
	if checked.Msg.Creation == nil || checked.Msg.Creation.AttemptId != attempt || checked.Msg.Creation.ClientAttemptId != "native-create-second" || checked.Msg.Creation.RetryAllowed != retryAllowed {
		panic("original creation status changed identity or retry permission")
	}
	var secondID string
	if !retryAllowed {
		if checked.Msg.Creation.Status != v2.AttemptStatus_ATTEMPT_STATUS_REJECTED || checked.Msg.Creation.Substate != v2.AttemptSubstate_ATTEMPT_SUBSTATE_NONE {
			panic("terminal writer refusal became uncertain; no fresh creation")
		}
		must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "terminal-original-creation-refusal", "original_attempt_id": attempt, "retry_permitted": false}))
		// This is a distinct lifecycle check after observed Closed, never a
		// replacement key used to resolve the refused original creation.
		fresh := r.create(workspace, "post-refusal", "GUL_GATE_B_WRITE second")
		secondID = fresh.Session.SessionId
	} else {
		retry, e := r.mutationSessionClient().RecoverCreation(context.Background(), auth(r, &v2.RecoverCreationRequest{ClientAttemptId: "native-create-second", Action: v2.CreationRecoveryAction_CREATION_RECOVERY_ACTION_RETRY_SAME_KEY}, true))
		must(e)
		r.record("permitted-original-key-retry", retry.Msg)
		if retry.Msg.Creation == nil || retry.Msg.Creation.Status != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED || retry.Msg.Creation.AttemptId != attempt || retry.Msg.Session == nil {
			panic("original creation retry changed identity or was not accepted")
		}
		secondID = retry.Msg.Session.SessionId
		r.sessions = append(r.sessions, secondID)
		r.send(secondID, "GUL_GATE_B_WRITE retry", "second-initial-after-creation-retry")
	}
	r.observeNativeHome()
	r.final(secondID)
	if injectedReplay {
		r.nativeOriginalKeyReplay(secondID)
	}
	r.save(secondID, "restart retained draft")
	must(r.stop())
	must(r.start())
	_ = r.readyWorkspace()
	draft, e := r.sessionClient().GetDraft(context.Background(), auth(r, &v2.GetDraftRequest{SessionId: secondID}, false))
	must(e)
	if draft.Msg.Content != "restart retained draft" {
		panic("gateway/Gul restart lost server draft")
	}
	r.eventReconnect(secondID)
	r.observeNativeHome()
	must(r.close(secondID, "close-second"))
	if !injectedReplay {
		_, err := gulv2connect.NewEventsServiceClient(r.http, r.origin).Focus(context.Background(), auth(r, &v2.FocusRequest{StreamId: "release-closed-view", SessionIds: []string{secondID}, Visible: true}, false))
		must(err)
		closed, err := r.sessionClient().GetSession(context.Background(), auth(r, &v2.GetSessionRequest{SessionId: secondID}, false))
		must(err)
		r.record("closed-viewed-freshness", closed.Msg)
		if closed.Msg.GetSession().GetState() != v2.SessionState_SESSION_STATE_CLOSED || closed.Msg.GetSession().GetFreshness() != "polling" {
			panic("closed viewed Session reported live stream capacity")
		}
	}
	must(r.stop())
	files, e := filepath.Glob(filepath.Join(r.input.Workspace, "gate-b-once-*.txt"))
	must(e)
	expectedWrites := 2
	if injectedReplay {
		expectedWrites++
	}
	if len(files) != expectedWrites {
		panic("native WRITE effect count differs from the selected lifecycle scope")
	}
	for _, file := range files {
		body, e := os.ReadFile(file)
		must(e)
		if string(body) != "write-once" {
			panic("native WRITE effect duplicated")
		}
	}
	sum := sha256.Sum256([]byte(secret))
	for _, canary := range [][]byte{[]byte(secret), []byte(hex.EncodeToString(sum[:])), []byte(base64.StdEncoding.EncodeToString([]byte(secret)))} {
		must(filepath.WalkDir(r.input.Data, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bytes.Contains(body, canary) {
				return errors.New("protected native answer or digest entered Gul persistence")
			}
			return nil
		}))
	}
}
func main() {
	path, approval := os.Getenv("GUL_NATIVE_APPROVED_REQUEST"), os.Getenv("GUL_NATIVE_APPROVED_PACKET")
	if path == "" || len(approval) != 64 {
		panic("native driver requires the approved live.py effect packet")
	}
	body, e := os.ReadFile(path)
	must(e)
	must(verifyApprovedRequest(body, os.Getenv("GUL_NATIVE_APPROVED_REQUEST_SHA256")))
	if len(os.Args) > 1 && os.Args[1] == "-group-fixture" {
		runGroupMain(body, approval)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-browser-fixture" {
		runBrowserMain(body, approval)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-functional" {
		runFunctionalMain(body, approval)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-release-recovery" {
		runReleaseRecoveryMain(body, approval)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-legacy-mixed" {
		runLegacyMixedMain(body, approval)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-build-handoff" {
		runBuildHandoffMain(body, approval)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-worker-recovery" {
		runWorkerRecoveryMain(body, approval)
		return
	}
	if len(os.Args) > 1 && (os.Args[1] == "-m2-independent" || os.Args[1] == "-m2-independent-history" || os.Args[1] == "-m2-independent-history-fault" || os.Args[1] == "-m2-independent-pool") {
		mode := strings.TrimPrefix(os.Args[1], "-m2-independent")
		runM2IndependentMain(body, approval, mode)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-m2-resume-history" {
		runM2ResumeHistoryMain(body, approval)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-m2-settle" {
		runM2SettlementMain(body, approval)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-m2" {
		runM2Main(body, approval)
		return
	}
	var input request
	must(json.Unmarshal(body, &input))
	for _, name := range []string{"gul", "h3", "codex", "companion", "driver"} {
		if digestFile(input.Images[name].Path) != input.Images[name].SHA256 {
			panic("image changed after preflight")
		}
	}
	evidence, e := os.OpenFile(filepath.Join(input.Home, "gate-b-driver-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(e)
	defer evidence.Close()
	r := &runner{input: input, evidence: evidence, lastTurn: map[string]string{}, preexistingNative: nativeCandidates(string(nativeProcessTable()), input.Images["codex"].Path, os.Getuid(), nil)}
	must(json.NewEncoder(evidence).Encode(map[string]any{"kind": "native-process-baseline", "excluded_pid_start_entries": len(r.preexistingNative)}))
	defer func() {
		failure := recover()
		if failure != nil {
			must(json.NewEncoder(evidence).Encode(map[string]any{"kind": "driver-failure", "failure": fmt.Sprint(failure)}))
		}
		logical := true
		if failure != nil && r.http != nil {
			for _, id := range r.sessions {
				if e := r.close(id, "failure-cleanup-"+id); e != nil {
					logical = false
					must(json.NewEncoder(evidence).Encode(map[string]any{"kind": "logical-close-failure", "session_id": id, "transport_code": connect.CodeOf(e).String()}))
				}
			}
		}
		if e := r.stop(); e != nil {
			logical = false
		}
		json.NewEncoder(os.Stdout).Encode(map[string]any{"schema": "gul.native-public-driver/v1", "logical_cleanup": logical, "functional_complete": failure == nil, "approval_sha256": approval, "failure": fmt.Sprint(failure)})
		if failure != nil || !logical {
			os.Exit(1)
		}
	}()
	provisioning, e := os.ReadFile(input.ProvisioningFile)
	must(e)
	output, e := os.OpenFile(filepath.Join(input.Data, "provisioning-input.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	must(e)
	_, e = output.Write(provisioning)
	must(e)
	must(output.Close())
	r.run()
}
