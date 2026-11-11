package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"google.golang.org/protobuf/encoding/protojson"
)

type submitStatusChecker interface {
	ResolveUnknownSubmit(context.Context, *connect.Request[v2.ResolveUnknownSubmitRequest]) (*connect.Response[v2.ResolveUnknownSubmitResponse], error)
}

func observeUnknownSubmit(ctx context.Context, port submitStatusChecker, original *v2.SubmitAttemptSummary, request func(*v2.ResolveUnknownSubmitRequest) *connect.Request[v2.ResolveUnknownSubmitRequest]) (*v2.SubmitAttemptSummary, error) {
	if original == nil || original.Status != v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN || original.AttemptId == "" || original.ClientAttemptId == "" || original.SessionId == "" {
		return nil, errors.New("unknown Submit identity is incomplete")
	}
	for {
		response, err := port.ResolveUnknownSubmit(ctx, request(&v2.ResolveUnknownSubmitRequest{
			SessionId: original.SessionId, AttemptId: original.AttemptId,
			Action: v2.SubmitRecoveryAction_SUBMIT_RECOVERY_ACTION_CHECK_STATUS,
		}))
		if err != nil {
			return nil, err
		}
		if response == nil || response.Msg == nil {
			return nil, errors.New("Submit status check omitted its response")
		}
		current := response.Msg.GetAttempt()
		if current.GetAttemptId() != original.AttemptId || current.GetClientAttemptId() != original.ClientAttemptId || current.GetSessionId() != original.SessionId {
			return nil, errors.New("Submit status check changed the original operation identity")
		}
		if current.Status == v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED && current.AcceptedTurnId != "" {
			return current, nil
		}
		if current.Status != v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN {
			return nil, fmt.Errorf("original Submit status is %s", current.Status)
		}
		// A not-found/replay-allowed result never authorizes a replay here.
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (r *runner) checkUnknownSubmit(ctx context.Context, session string, original *v2.SubmitAttemptSummary) (*v2.SubmitAttemptSummary, error) {
	if original.GetSessionId() != session {
		return nil, errors.New("Submit status check targets another Session")
	}
	current, err := observeUnknownSubmit(ctx, r.mutationSessionClient(), original, func(q *v2.ResolveUnknownSubmitRequest) *connect.Request[v2.ResolveUnknownSubmitRequest] {
		return auth(r, q, true)
	})
	if err == nil {
		r.record("m2-original-submit-status-accepted", &v2.SubmitResponse{Attempt: current})
	}
	return current, err
}

// Resume only the sealed, interrupted independent history campaign. Earlier
// Turns and the original Unknown operation are retained; Submit is never replayed.
func runM2ResumeHistoryMain(body []byte, approval string) {
	parent, err := os.ReadFile(os.Getenv("GUL_M2_PARENT_REQUEST"))
	must(err)
	must(verifyApprovedRequest(parent, os.Getenv("GUL_M2_PARENT_REQUEST_SHA256")))
	input, err := validateM2IndependentRequest(body, parent)
	must(err)
	executable, err := os.Executable()
	must(err)
	if digestFile(executable) != os.Getenv("GUL_M2_RECOVERY_DRIVER_SHA256") {
		panic("recovery driver identity changed")
	}
	for _, name := range []string{"gul", "h3", "codex", "companion"} {
		if digestFile(input.Images[name].Path) != input.Images[name].SHA256 {
			panic("history recovery input changed: " + name)
		}
	}
	source := filepath.Join(input.Data, "m2-independent-events.jsonl")
	if digestFile(source) != os.Getenv("GUL_M2_HISTORY_EVENTS_SHA256") {
		panic("retained history evidence changed")
	}
	file, err := os.Open(source)
	must(err)
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	var session string
	var original *v2.SubmitAttemptSummary
	completed := 1
	for scanner.Scan() {
		var event struct {
			Kind     string          `json:"kind"`
			Response json.RawMessage `json:"public_response"`
		}
		must(json.Unmarshal(scanner.Bytes(), &event))
		if event.Kind == "create-m2-case6-large-timeline" {
			if session != "" {
				panic("history recovery has multiple Session creations")
			}
			var created v2.CreateSessionResponse
			must(protojson.Unmarshal(event.Response, &created))
			session = created.GetSession().GetSessionId()
			if created.GetInitialSubmit().GetStatus() != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
				panic("history initial Submit was not accepted")
			}
		}
		if strings.HasPrefix(event.Kind, "submit-m2-large-turn-") {
			index, err := strconv.Atoi(strings.TrimPrefix(event.Kind, "submit-m2-large-turn-"))
			must(err)
			if index != completed+1 || original != nil {
				panic("history recovery has a gap or operation after Unknown")
			}
			var submitted v2.SubmitResponse
			must(protojson.Unmarshal(event.Response, &submitted))
			attempt := submitted.GetAttempt()
			if attempt.GetSessionId() != session || attempt.GetClientAttemptId() != fmt.Sprintf("m2-large-turn-%02d", index) {
				panic("history operation identity does not match sequence")
			}
			switch attempt.GetStatus() {
			case v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED:
				if attempt.GetAcceptedTurnId() == "" {
					panic("history acceptance omitted its Turn")
				}
			case v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN:
				original = attempt
			default:
				panic("history operation was rejected")
			}
			completed = index
		}
	}
	must(scanner.Err())
	must(file.Close())
	if session == "" || original == nil || completed >= 250 {
		panic("history recovery requires an interrupted native sequence below 250")
	}
	evidence, err := os.OpenFile(filepath.Join(input.Data, "m2-history-resume-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	must(err)
	defer evidence.Close()
	r := &runner{input: input.request, evidence: evidence, lastTurn: map[string]string{},
		password: "isolated native accountless Gul password 2026", sessions: []string{session},
		preexistingNative: nativeCandidates(string(nativeProcessTable()), input.Images["codex"].Path, os.Getuid(), nil)}
	m := &m2Runner{runner: r, m2Input: input, approval: approval}
	defer func() {
		failure := recover()
		logical := r.http != nil && r.close(session, "m2-history-resume-cleanup-"+session) == nil
		if r.stop() != nil {
			logical = false
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"schema": "gul.native-m2-history-resume/v1", "approval_sha256": approval,
			"driver_sha256": digestFile(executable), "retained_turns": completed,
			"functional_complete": failure == nil && len(m.evidenceNeeded) == 0,
			"evidence_needed":     m.evidenceNeeded, "failure": fmt.Sprint(failure),
			"logical_cleanup": logical, "submit_replay": false, "new_sessions": false,
			"full_m2_pass": false, "original_native07_settled": false,
		})
		if failure != nil || len(m.evidenceNeeded) != 0 || !logical {
			os.Exit(1)
		}
	}()
	must(r.start())
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	current, err := r.checkUnknownSubmit(ctx, session, original)
	cancel()
	must(err)
	r.lastTurn[session] = current.AcceptedTurnId
	m.finalM2(session)
	m.runCase6HistoryRemainder(session, completed, input.PoolWorkspaces[0])
}
