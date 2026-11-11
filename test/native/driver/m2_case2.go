package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/encoding/protojson"
)

type m2SubmitBoundary struct {
	Schema      string `json:"schema"`
	Approval    string `json:"approval_sha256"`
	Run         string `json:"run_id"`
	Key         string `json:"idempotency_key"`
	Request     string `json:"request_sha256"`
	Forwarded   bool   `json:"forwarded"`
	Turn        string `json:"accepted_turn_id,omitempty"`
	Correlation string `json:"correlation_id,omitempty"`
}

func readM2PrivateJSON(path string, out any) error {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || st.Uid != uint32(os.Getuid()) || st.Nlink != 1 || info.Size() > 65536 {
		return errors.New("unsafe M2 private evidence file")
	}
	dec := json.NewDecoder(io.LimitReader(f, 65537))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("trailing M2 evidence")
	}
	return nil
}

// The gateway lifetime can end before the loopback observer has finished its
// five absence samples. Only absence of the atomic file is retryable.
func waitM2PrivateJSON(ctx context.Context, path string, out any, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		err := readM2PrivateJSON(path, out)
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

type m2GatewayLossReceipt struct {
	Schema    string `json:"schema"`
	Approval  string `json:"approval_sha256"`
	H3        string `json:"h3_sha256"`
	Run       string `json:"run_id"`
	Key       string `json:"idempotency_key"`
	Forwarded bool   `json:"forwarded_to_h3"`
	Handoff   bool   `json:"handoff_observed_at_loopback"`
	Process   struct {
		Role  string   `json:"role"`
		UID   int      `json:"uid"`
		PID   int      `json:"pid"`
		PGID  int      `json:"pgid"`
		Birth string   `json:"birth"`
		Argv  []string `json:"argv"`
		Image string   `json:"image_path"`
		SHA   string   `json:"image_sha256"`
	} `json:"gateway_process"`
	Signal struct {
		Role      string `json:"role"`
		PID       int    `json:"pid"`
		PGID      int    `json:"pgid"`
		Birth     string `json:"birth"`
		SHA       string `json:"image_sha256"`
		Signal    string `json:"signal"`
		Rechecked bool   `json:"identity_rechecked"`
		Absent    bool   `json:"physical_absence"`
		Samples   int    `json:"absence_samples"`
		At        int64  `json:"signaled_at_ns"`
	} `json:"signal_record"`
}

func (r m2GatewayLossReceipt) matches(pending m2SubmitBoundary, home, h3 string) bool {
	if len(h3) != 64 {
		return false
	}
	p, s := r.Process, r.Signal
	image := filepath.Join(home, "Library/Caches/Gul/runtime", "i-"+h3[:10], "dolgorae")
	return r.Schema == "gul.native-m2-mid-submit-gateway-loss-receipt/v1" &&
		r.Approval == pending.Approval && r.H3 == h3 && r.Run == pending.Run && r.Key == pending.Key && r.Forwarded && r.Handoff &&
		p.Role == "h3_gateway" && p.UID == os.Getuid() && p.PID > 1 && p.PGID > 1 && p.Birth != "" &&
		p.Image == image && len(p.Argv) > 0 && p.Argv[0] == image && p.SHA == h3 &&
		s.Role == p.Role && s.PID == p.PID && s.PGID == p.PGID && s.Birth == p.Birth && s.SHA == p.SHA &&
		s.Signal == "SIGTERM" && s.Rechecked && s.Absent && s.Samples >= 5 && s.At > 0
}

func validateM2AcceptedLookup(response *pb.LookupOperationResponse, pending m2SubmitBoundary, turn string) error {
	receipt := response.GetAccepted().GetReceipt()
	operation := receipt.GetOperation()
	if pending.Run == "" || pending.Key == "" || turn == "" ||
		operation.GetOperationKind() != pb.OperationKind_OPERATION_KIND_SUBMIT_TURN ||
		operation.GetIdempotencyKey() != pending.Key || operation.GetCallerScope().GetRunId() != pending.Run ||
		receipt.GetSubjects().GetRunId() != pending.Run || receipt.GetSubjects().GetTurnId() != turn ||
		receipt.GetReceiptId() == "" || receipt.GetAcceptedInputDigest() == "" {
		return errors.New("Case 2 requires an authoritative accepted lookup for the original Run, key and Turn")
	}
	return nil
}

func (m *m2Runner) runCase2GatewayLossMidSubmit(workspaceID string) {
	created := m.create(workspaceID, "m2-case2-mid-submit", "M2_WARMUP")
	sessionID := created.Session.SessionId
	m.finalM2(sessionID)
	const clientKey = "m2-mid-submit-original-key"
	const prompt = "M2_MID_SUBMIT_KILL_GATEWAY"
	message := sha256.Sum256([]byte(prompt))
	spec := map[string]string{
		"schema":          "gul.native-m2-mid-submit-fault/v1",
		"approval_sha256": m.approval,
		"h3_sha256":       m.input.Images["h3"].SHA256,
		"workspace":       m.input.Workspace,
		"message_sha256":  hex.EncodeToString(message[:]),
	}
	faultPath := filepath.Join(m.input.Home, "m2-mid-submit-fault.json")
	must(writeM2PrivateReceiptAtomic(faultPath, spec))
	defer os.Remove(faultPath)
	saved := m.save(sessionID, prompt)
	m.waitSendEligible(sessionID)
	first, err := m.mutationSessionClient().Submit(context.Background(), auth(m.runner, &v2.SubmitRequest{
		SessionId: sessionID, ConsumedDraftRevision: saved.Revision, ClientAttemptId: clientKey,
	}, true))
	must(err)
	m.record("m2-mid-submit-initial-outcome", first.Msg)
	original := first.Msg.GetAttempt()
	if original == nil || original.GetClientAttemptId() != clientKey || original.GetStatus() != v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN {
		panic("Case 2 did not preserve the original Submit as Unknown after actual gateway loss")
	}
	var pending m2SubmitBoundary
	must(readM2PrivateJSON(filepath.Join(m.input.Home, "m2-mid-submit-pending.json"), &pending))
	digest, digestErr := hex.DecodeString(pending.Request)
	if digestErr != nil || len(digest) != 32 || pending.Schema != "gul.native-m2-pending/v1" || pending.Approval != m.approval || pending.Forwarded || pending.Run == "" || pending.Key == "" {
		panic("Case 2 missing actual immutable forwarded request identity")
	}
	var loss m2GatewayLossReceipt
	must(waitM2PrivateJSON(context.Background(), filepath.Join(m.input.Home, "m2-mid-submit-gateway-loss-receipt.json"), &loss, 20*time.Second))
	if !loss.matches(pending, m.input.Home, m.input.Images["h3"].SHA256) {
		panic("Case 2 lacks the actual identity-bound owned gateway termination proof")
	}
	// This boundary is published before the shim holds the accepted response.
	// Lifetime cancellation may prevent its later injected marker from publishing.
	var injected m2SubmitBoundary
	injectedErr := readM2PrivateJSON(filepath.Join(m.input.Home, "m2-accepted-boundary.json"), &injected)
	if injectedErr == nil {
		if injected.Schema != "gul.native-m2-accepted-boundary/v1" || injected.Approval != pending.Approval ||
			injected.Run != pending.Run || injected.Key != pending.Key || injected.Request != pending.Request || !injected.Forwarded || injected.Turn == "" {
			panic("Case 2 accepted-response loss marker changed request identity")
		}
	} else if !errors.Is(injectedErr, os.ErrNotExist) {
		must(injectedErr)
	}

	// The terminated gateway is owned by the current Gul lifetime. Reattach
	// through a new Gul lifetime while retaining the same database and attempts.
	must(m.stop())
	must(m.start())

	// CHECK_STATUS reuses the persisted original operation. Never choose a fresh
	// key or replay an Absent result to make this accepted-loss case pass.
	deadline := time.Now().Add(90 * time.Second)
	var current *v2.SubmitAttemptSummary
	for {
		checked, err := m.mutationSessionClient().ResolveUnknownSubmit(context.Background(), auth(m.runner, &v2.ResolveUnknownSubmitRequest{
			SessionId: sessionID, AttemptId: original.AttemptId, Action: v2.SubmitRecoveryAction_SUBMIT_RECOVERY_ACTION_CHECK_STATUS,
		}, true))
		if err != nil && (connect.CodeOf(err) == connect.CodeUnavailable || connect.CodeOf(err) == connect.CodeDeadlineExceeded) && time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		must(err)
		m.record("m2-mid-submit-check-status", checked.Msg)
		current = checked.Msg.GetAttempt()
		if current == nil || current.GetAttemptId() != original.AttemptId || current.GetClientAttemptId() != clientKey {
			panic("Case 2 CHECK_STATUS changed original attempt identity")
		}
		if current.GetStatus() == v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
			break
		}
		if current.GetReplayAllowed() || time.Now().After(deadline) {
			panic("Case 2 lacks accepted authoritative recovery; Absent/replay cannot qualify lost accepted acknowledgement")
		}
		time.Sleep(200 * time.Millisecond)
	}
	if injectedErr == nil && current.GetAcceptedTurnId() != injected.Turn {
		panic("Case 2 recovered a different accepted Turn")
	}
	observed, err := os.ReadFile(filepath.Join(m.input.Home, "m2-mid-submit-lookups.jsonl"))
	must(err)
	matched := false
	for _, line := range bytes.Split(observed, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		lookup := new(pb.LookupOperationResponse)
		must(protojson.Unmarshal(line, lookup))
		m.record("m2-mid-submit-provider-lookup", lookup)
		if validateM2AcceptedLookup(lookup, pending, current.GetAcceptedTurnId()) == nil {
			matched = true
		}
	}
	if !matched {
		panic("Case 2 has no actual accepted LookupOperation receipt matching original request")
	}
	must(json.NewEncoder(m.evidence).Encode(map[string]any{
		"kind": "m2-unknown-to-accepted-same-key", "gul_session_id": sessionID,
		"provider_run_id": pending.Run, "idempotency_key": pending.Key, "request_sha256": pending.Request,
		"attempt_id": original.AttemptId, "accepted_turn_id": current.GetAcceptedTurnId(),
		"accepted_ack_shim_used": injectedErr == nil,
	}))
	m.lastTurn[sessionID] = current.GetAcceptedTurnId()
	m.finalM2(sessionID)
	must(m.close(sessionID, "m2-case2-close"))
}
