package v2fixture

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

func createPublic(t *testing.T, f *Fixture, c *credentials, workspace, name string, mode v2.SessionMode) *v2.CreateSessionResponse {
	t.Helper()
	r, err := gulv2connect.NewSessionServiceClient(f.HTTP, f.Host.Origin()).CreateSession(t.Context(), authorized(f, c, connect.NewRequest(&v2.CreateSessionRequest{WorkspaceId: workspace, Name: name, Mode: mode, InitialPrompt: "ordinary-content-" + name, ClientAttemptId: "create-" + name}), true))
	if err != nil || r.Msg.Session == nil || r.Msg.InitialSubmit == nil || r.Msg.InitialSubmit.Status != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
		t.Fatalf("public creation failed: %v %v", r, err)
	}
	return r.Msg
}

func TestPublicCreationUsesExactSettingsCapture(t *testing.T) {
	f, workspace := prepared(t)
	c := login(t, f)
	client := gulv2connect.NewSessionServiceClient(f.HTTP, f.Host.Origin())
	mode := v2.SessionMode_SESSION_MODE_CAN_EDIT
	options, err := client.GetCreationOptions(t.Context(), authorized(f, c, connect.NewRequest(&v2.GetCreationOptionsRequest{WorkspaceId: workspace, Mode: mode}), false))
	if err != nil {
		t.Fatal(err)
	}
	if got := options.Msg.Options; len(got) != 3 {
		t.Fatalf("got %d exact options, want 3", len(got))
	}
	wantOptions := map[[2]string]bool{{"fixture-model", "low"}: true, {"fixture-model", "high"}: true, {"fixture-alternate", "high"}: true}
	for _, option := range options.Msg.Options {
		pair := [2]string{option.Model, option.Effort}
		if option.Profile != "fixture" || !wantOptions[pair] {
			t.Fatal("an unlisted or duplicate combination reached the public response", option)
		}
		delete(wantOptions, pair)
	}
	input := &v2.CreateSessionRequest{WorkspaceId: workspace, Mode: mode, Name: "create admission", ClientAttemptId: "admission", Model: "fixture-model", Effort: "medium", ExpectedProfile: "fixture"}
	requireRefused := func() {
		t.Helper()
		_, err := client.CreateSession(t.Context(), authorized(f, c, connect.NewRequest(input), true))
		var failure *connect.Error
		if !errors.As(err, &failure) || failure.Code() != connect.CodeFailedPrecondition {
			t.Fatalf("expected refusal before dispatch, got %v", err)
		}
		for _, detail := range failure.Details() {
			if value, err := detail.Value(); err == nil {
				if info, ok := value.(*v2.DomainError); ok && info.CreationPreflightRejected {
					return
				}
			}
		}
		t.Fatalf("no definitive preflight marker in %v", err)
	}
	requireRefused()
	input.Effort, input.ExpectedProfile = "low", "previous-profile"
	requireRefused()
	if n := len(f.Provider.IDs()); n != 0 {
		t.Fatalf("preflight refusal reached StartRun, got %d Runs", n)
	}
	input.ExpectedProfile = "fixture"
	result, err := client.CreateSession(t.Context(), authorized(f, c, connect.NewRequest(input), true))
	if err != nil || result.Msg.Session == nil || len(f.Provider.IDs()) != 1 {
		t.Fatalf("matching capture after refusal: %v, %v", result, err)
	}
}
func pendingPublic(t *testing.T, f *Fixture, c *credentials, id string) *v2.OperatorCard {
	t.Helper()
	client := gulv2connect.NewOperatorServiceClient(f.HTTP, f.Host.Origin())
	deadline := time.Now().Add(3 * time.Second)
	for {
		r, err := client.ListInteractions(t.Context(), authorized(f, c, connect.NewRequest(&v2.ListInteractionsRequest{SessionId: id}), false))
		if err == nil {
			for _, card := range r.Msg.Cards {
				if card.State == v2.InteractionState_INTERACTION_STATE_PENDING {
					detail, e := client.GetInteraction(t.Context(), authorized(f, c, connect.NewRequest(&v2.GetInteractionRequest{SessionId: id, InteractionId: card.InteractionId}), false))
					if e == nil && detail.Msg.Card != nil && detail.Msg.Card.Supported {
						return detail.Msg.Card
					}
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("generated v2 card did not become actionable: %v %v", r, err)
		}
		time.Sleep(30 * time.Millisecond)
	}
}
func TestPublicTypedCardsProtectedAnswerLostReplyAndConsentedClose(t *testing.T) {
	f, workspace := prepared(t)
	c := login(t, f)
	created := createPublic(t, f, c, workspace, "typed", v2.SessionMode_SESSION_MODE_CAN_EDIT)
	id := created.Session.SessionId
	run := f.Provider.IDs()[0]
	client := gulv2connect.NewOperatorServiceClient(f.HTTP, f.Host.Origin())
	secret := "protected-canary-only-in-provider-memory-81851"
	for i, kind := range []string{"command", "file", "permission", "mcp", "input"} {
		if err := f.Provider.OpenCard(run, kind, kind == "input"); err != nil {
			t.Fatal(err)
		}
		card := pendingPublic(t, f, c, id)
		if card.TurnRef == "" || card.InteractionRevision == 0 || card.RunRevision == 0 {
			t.Fatal("missing immutable fences")
		}
		decision := v2.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE
		q := &v2.ResolveInteractionRequest{SessionId: id, InteractionId: card.InteractionId, ClientAttemptId: "answer-" + strconv.Itoa(i), InteractionRevision: card.InteractionRevision, RunRevision: card.RunRevision, ThreadGeneration: card.ThreadGeneration, TurnRef: card.TurnRef, Decision: decision}
		if kind == "input" {
			q.Decision = v2.InteractionDecision_INTERACTION_DECISION_ANSWER
			q.Answers = []*v2.InteractionAnswer{{QuestionId: "q", Values: []string{secret}}}
			f.Provider.LoseNext("ResolveInteraction")
		}
		if kind == "mcp" {
			q.Answers = []*v2.InteractionAnswer{{QuestionId: "q", Values: []string{"ordinary answer"}}}
		}
		if kind == "permission" {
			q.GrantedPermissions = append([]string(nil), card.GetPermission().RequestedPermissions...)
		}
		before := f.Provider.Stats()
		r, err := client.ResolveInteraction(t.Context(), authorized(f, c, connect.NewRequest(q), true))
		if err != nil || r.Msg.Attempt == nil {
			t.Fatalf("%s public resolve: %v %v", kind, r, err)
		}
		if r.Msg.Attempt.Status != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
			recovered, e := client.RecoverInteraction(t.Context(), authorized(f, c, connect.NewRequest(&v2.RecoverInteractionRequest{SessionId: id, AttemptId: r.Msg.Attempt.AttemptId, Action: v2.InteractionRecoveryAction_INTERACTION_RECOVERY_ACTION_CHECK_STATUS}), true))
			if e != nil || recovered.Msg.Attempt.Status != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
				t.Fatalf("original key lookup: %v %v", recovered, e)
			}
		}
		after := f.Provider.Stats()
		if after.Resolves != before.Resolves+1 {
			t.Fatal("answer duplicated", after)
		}
		if kind == "input" && after.Calls["LookupOperation"] <= before.Calls["LookupOperation"] {
			t.Fatal("lost reply did not use original operation lookup")
		}
		// Accepted receipt acknowledges the answer; the enclosing Turn is still running.
		current, err := client.GetOperatorState(t.Context(), authorized(f, c, connect.NewRequest(&v2.GetOperatorStateRequest{SessionId: id}), false))
		if err != nil || !current.Msg.CanInterrupt || current.Msg.TurnRef != card.TurnRef {
			t.Fatal("answer incorrectly terminated Turn", current, err)
		}
	}
	beforeState := f.Provider.Stats()
	before := beforeState.Closes
	denied, err := client.Close(t.Context(), authorized(f, c, connect.NewRequest(&v2.CloseRequest{SessionId: id, ClientRequestId: "no-consent", Confirmed: true}), true))
	var rejected *connect.Error
	conflict := false
	if errors.As(err, &rejected) && rejected.Code() == connect.CodeFailedPrecondition {
		for _, detail := range rejected.Details() {
			value, e := detail.Value()
			if domain, ok := value.(*v2.DomainError); e == nil && ok && domain.Code == v2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT {
				conflict = true
			}
		}
	}
	if !conflict {
		t.Fatal("active close omitted typed consent conflict", denied, err)
	}
	deniedState := f.Provider.Stats()
	if deniedState.Closes != before || deniedState.Calls["CloseRun"] != beforeState.Calls["CloseRun"] || deniedState.Calls["InterruptTurn"] != beforeState.Calls["InterruptTurn"] {
		t.Fatal("unconsented close reached provider")
	}
	closed, err := client.Close(t.Context(), authorized(f, c, connect.NewRequest(&v2.CloseRequest{SessionId: id, ClientRequestId: "with-consent", Confirmed: true, InterruptConsent: true}), true))
	deadline := time.Now().Add(3 * time.Second)
	for err == nil && closed.Msg.Status != v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED && time.Now().Before(deadline) {
		time.Sleep(30 * time.Millisecond)
		closed, err = client.Close(t.Context(), authorized(f, c, connect.NewRequest(&v2.CloseRequest{SessionId: id, ClientRequestId: "with-consent", Confirmed: true, InterruptConsent: true}), true))
	}
	if err != nil || closed.Msg.Status != v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED {
		t.Fatalf("consented close did not confirm terminal proof: %v %v", closed, err)
	}
	session, err := gulv2connect.NewSessionServiceClient(f.HTTP, f.Host.Origin()).GetSession(t.Context(), authorized(f, c, connect.NewRequest(&v2.GetSessionRequest{SessionId: id}), false))
	if err != nil || session.Msg.Session.State != v2.SessionState_SESSION_STATE_CLOSED {
		t.Fatalf("confirmed close was not durable: %v %v", session, err)
	}
	if f.Provider.Stats().Closes != before+1 {
		t.Fatal("whole-session close was not dispatched exactly once")
	}
	// Scan only Gul persistence. Provider scripts, carrier credentials and test inputs
	// are deliberately outside this root and are different data classes.
	hash := sha256.Sum256([]byte(secret))
	canaries := [][]byte{[]byte(secret), []byte(hex.EncodeToString(hash[:])), []byte(base64.StdEncoding.EncodeToString([]byte(secret)))}
	err = filepath.WalkDir(f.Data, func(path string, entry os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if entry.IsDir() {
			return nil
		}
		body, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		for _, canary := range canaries {
			if bytes.Contains(body, canary) {
				t.Errorf("protected input or digest persisted in %s", filepath.Base(path))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPublicHistoryPagingOversizedOriginalAndIsolatedHistoryFailure(t *testing.T) {
	f, workspace := prepared(t)
	c := login(t, f)
	created := createPublic(t, f, c, workspace, "history", v2.SessionMode_SESSION_MODE_READ_ONLY)
	id := created.Session.SessionId
	run := f.Provider.IDs()[0]
	if err := f.Provider.AppendHistory(run, 260, strings.Repeat("large original ", 7000)); err != nil {
		t.Fatal(err)
	}
	client := gulv2connect.NewConversationServiceClient(f.HTTP, f.Host.Origin())
	var r *connect.Response[v2.ListConversationResponse]
	var err error
	deadline := time.Now().Add(5 * time.Second)
	for {
		r, err = client.ListConversation(t.Context(), authorized(f, c, connect.NewRequest(&v2.ListConversationRequest{SessionId: id, Limit: 100}), false))
		if err == nil && len(r.Msg.Items) > 0 && r.Msg.Items[0].HasOriginal {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("latest page did not converge: count=%d err=%v", len(r.Msg.GetItems()), err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(r.Msg.Items) > 100 {
		t.Fatal("unbounded page")
	}
	var original *v2.ConversationItem
	for _, item := range r.Msg.Items {
		if item.HasOriginal {
			original = item
		}
	}
	if original == nil {
		t.Fatal("oversized original was discarded")
	}
	if err = f.Provider.SetFault(run, "history", true); err != nil {
		t.Fatal(err)
	}
	// Current operator state remains usable while only the history source fails.
	if err = f.Provider.OpenCard(run, "command", false); err != nil {
		t.Fatal(err)
	}
	_ = pendingPublic(t, f, c, id)
	sessions := gulv2connect.NewSessionServiceClient(f.HTTP, f.Host.Origin())
	deadline = time.Now().Add(5 * time.Second)
	for {
		current, err := sessions.GetSession(t.Context(), authorized(f, c, connect.NewRequest(&v2.GetSessionRequest{SessionId: id}), false))
		if err == nil && current.Msg.GetSession().GetHistoryStatus() == "degraded" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("history did not become degraded while the operator card was available", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(r.Msg.Items) < 3 {
		t.Fatal("retained page has too few items to exercise both paging directions")
	}
	pivot := r.Msg.Items[len(r.Msg.Items)/2].Cursor
	for _, req := range []*v2.ListConversationRequest{
		{SessionId: id, Limit: 10},
		{SessionId: id, Before: pivot, Limit: 10},
		{SessionId: id, After: pivot, Limit: 10},
	} {
		page, err := client.ListConversation(t.Context(), authorized(f, c, connect.NewRequest(req), false))
		if err != nil || len(page.Msg.Items) == 0 || len(page.Msg.Items) > 10 {
			t.Fatalf("bounded page unavailable during history degradation: %v, %v", req, err)
		}
	}
	full, err := client.ReadOriginal(t.Context(), authorized(f, c, connect.NewRequest(&v2.ReadOriginalRequest{SessionId: id, Cursor: original.Cursor}), false))
	if err != nil || !bytes.Equal(full.Msg.Data, []byte(strings.Repeat("large original ", 7000))) {
		t.Fatal("original content unavailable during history degradation", err)
	}
}
