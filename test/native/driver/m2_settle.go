package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"google.golang.org/protobuf/encoding/protojson"
)

// Settlement reattaches the retained Gul database and checks the original
// operation. It never creates a Session, submits a Turn, or chooses a new key.
func runM2SettlementMain(body []byte, approval string) {
	var input m2Request
	must(json.Unmarshal(body, &input))
	for _, name := range []string{"gul", "h3", "codex", "companion"} {
		if digestFile(input.Images[name].Path) != input.Images[name].SHA256 {
			panic("settlement input image changed: " + name)
		}
	}
	source, err := os.Open(filepath.Join(input.Home, "m2-driver-events.jsonl"))
	must(err)
	scanner := bufio.NewScanner(source)
	scanner.Buffer(make([]byte, 4096), 2<<20)
	var original *v2.SubmitAttemptSummary
	var sessionIDs []string
	for scanner.Scan() {
		var event struct {
			Kind     string          `json:"kind"`
			Response json.RawMessage `json:"public_response"`
		}
		must(json.Unmarshal(scanner.Bytes(), &event))
		if strings.HasPrefix(event.Kind, "create-m2-") {
			var created v2.CreateSessionResponse
			must(protojson.Unmarshal(event.Response, &created))
			if created.GetSession().GetSessionId() != "" {
				sessionIDs = append(sessionIDs, created.GetSession().GetSessionId())
			}
		}
		if event.Kind == "m2-mid-submit-initial-outcome" {
			var submitted v2.SubmitResponse
			must(protojson.Unmarshal(event.Response, &submitted))
			original = submitted.GetAttempt()
		}
	}
	must(scanner.Err())
	must(source.Close())
	if original == nil || original.GetClientAttemptId() != "m2-mid-submit-original-key" ||
		original.GetAttemptId() == "" || original.GetSessionId() == "" ||
		original.GetStatus() != v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN || len(sessionIDs) == 0 {
		panic("settlement requires the retained original M2 Unknown Submit and Sessions")
	}
	var pending m2SubmitBoundary
	must(readM2PrivateJSON(filepath.Join(input.Home, "m2-mid-submit-pending.json"), &pending))
	if pending.Approval != approval || pending.Run == "" || pending.Key == "" {
		panic("settlement request does not match the original approved operation")
	}
	evidence, err := os.OpenFile(filepath.Join(input.Home, "m2-settlement-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	defer evidence.Close()
	r := &runner{input: input.request, evidence: evidence, lastTurn: map[string]string{},
		password: "isolated native accountless Gul password 2026", sessions: sessionIDs}
	accepted, closed := false, false
	alreadyClosed, closeDispatched := map[string]bool{}, map[string]bool{}
	closeRetained := func(id string) error {
		state, err := r.sessionClient().GetSession(context.Background(), auth(r, &v2.GetSessionRequest{SessionId: id}, false))
		stateErr := err
		if stateErr == nil && state.Msg.GetSession().GetState() == v2.SessionState_SESSION_STATE_CLOSED {
			r.record("m2-settlement-observed-closed", state.Msg)
			if !closeDispatched[id] {
				alreadyClosed[id] = true
			}
			return nil
		}
		view, err := r.operatorClient().GetOperatorState(context.Background(), auth(r, &v2.GetOperatorStateRequest{SessionId: id}, false))
		if err != nil {
			return err
		}
		r.record("m2-settlement-operator-context", view.Msg)
		if view.Msg.GetClosing() {
			r.record("m2-settlement-retained-close-context", view.Msg)
			if r.closes == nil {
				r.closes = map[string]*closeProgress{}
			}
			if r.closes[id] == nil {
				key := "m2-retained-settlement-" + id
				r.closes[id] = &closeProgress{Key: key, BaseKey: key, Dispatched: true}
			}
			return r.settleClose(id, r.closes[id])
		}
		if stateErr != nil {
			return stateErr
		}
		closeDispatched[id] = true
		return r.close(id, "m2-retained-settlement-"+id)
	}
	defer func() {
		failure := recover()
		if !closed && r.http != nil {
			closed = true
			for _, id := range sessionIDs {
				if err := closeRetained(id); err != nil {
					closed = false
					fmt.Fprintln(os.Stderr, "settlement Session Close:", id, connect.CodeOf(err))
				}
			}
		}
		stopErr := r.stop()
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"schema": "gul.native-m2-settlement/v1", "approval_sha256": approval,
			"original_submit_accepted": accepted, "session_ids": sessionIDs, "authoritative_closed": closed,
			"owned_gul_stopped": stopErr == nil, "failure": fmt.Sprint(failure),
			"already_closed_sessions": alreadyClosed, "close_dispatched_sessions": closeDispatched,
			"new_sessions": false, "new_turns": false, "submit_replay": false,
		})
		if failure != nil {
			panic(failure)
		}
		must(stopErr)
	}()
	must(r.start())
	deadline := time.Now().Add(90 * time.Second)
	for {
		response, err := r.mutationSessionClient().ResolveUnknownSubmit(context.Background(), auth(r,
			&v2.ResolveUnknownSubmitRequest{SessionId: original.SessionId, AttemptId: original.AttemptId,
				Action: v2.SubmitRecoveryAction_SUBMIT_RECOVERY_ACTION_CHECK_STATUS}, true))
		if err != nil && (connect.CodeOf(err) == connect.CodeUnavailable || connect.CodeOf(err) == connect.CodeDeadlineExceeded) && time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		must(err)
		r.record("m2-settlement-original-submit-check", response.Msg)
		current := response.Msg.GetAttempt()
		if current.GetAttemptId() != original.AttemptId || current.GetClientAttemptId() != original.ClientAttemptId {
			panic("settlement changed the original Submit identity")
		}
		if current.GetStatus() == v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
			if current.GetAcceptedTurnId() == "" {
				panic("settlement acceptance omitted the original Turn identity")
			}
			accepted = true
			break
		}
		if current.GetReplayAllowed() || time.Now().After(deadline) {
			panic("settlement has no authoritative acceptance; no replay issued")
		}
		time.Sleep(200 * time.Millisecond)
	}
	for _, id := range sessionIDs {
		must(closeRetained(id))
	}
	closed = true
}
