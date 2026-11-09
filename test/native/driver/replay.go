package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/encoding/protojson"
)

const nativeReplayMessage = "GUL_GATE_B_WRITE replay"

func (r *runner) prepareReplayFault() error {
	digest := sha256.Sum256([]byte(nativeReplayMessage))
	body, err := json.Marshal(map[string]string{"schema": "gul.native-presend-fault/v1",
		"approval_sha256": os.Getenv("GUL_NATIVE_APPROVED_PACKET"),
		"h3_sha256":       r.input.Images["h3"].SHA256, "workspace": r.input.Workspace,
		"message_sha256": hex.EncodeToString(digest[:])})
	if err != nil {
		return err
	}
	path := filepath.Join(r.input.Home, "gate-b-presend-fault.json")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(err) {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			return os.ErrPermission
		}
		prior, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(body, prior) {
			return os.ErrPermission
		}
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (r *runner) nativeOriginalKeyReplay(id string) {
	must(r.prepareReplayFault())
	must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "native-presend-fault-armed", "observed_at": time.Now().UTC(), "session_id": id}))
	saved := r.save(id, nativeReplayMessage)
	r.waitSendEligible(id)
	first, err := r.mutationSessionClient().Submit(context.Background(), auth(r, &v2.SubmitRequest{SessionId: id, ConsumedDraftRevision: saved.Revision, ClientAttemptId: "native-presend-replay"}, true))
	must(err)
	r.record("native-presend-unknown", first.Msg)
	original := first.Msg.GetAttempt()
	if original.GetStatus() != v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN || original.GetAttemptId() == "" || original.GetAcceptedTurnId() != "" {
		panic("test-build pre-forward fault did not preserve an unknown original Submit")
	}
	var receipt struct {
		Schema    string `json:"schema"`
		Approval  string `json:"approval_sha256"`
		Run       string `json:"run_id"`
		Key       string `json:"idempotency_key"`
		Request   string `json:"request_sha256"`
		Forwarded bool   `json:"forwarded"`
	}
	body, err := os.ReadFile(filepath.Join(r.input.Home, "gate-b-presend-receipt.json"))
	must(err)
	must(json.Unmarshal(body, &receipt))
	if receipt.Schema != "gul.native-presend-receipt/v1" || receipt.Approval != os.Getenv("GUL_NATIVE_APPROVED_PACKET") || receipt.Key != "submit-"+original.AttemptId || receipt.Run == "" || len(receipt.Request) != 64 || receipt.Forwarded {
		panic("pre-forward receipt does not bind the original Submit")
	}
	checked, err := r.mutationSessionClient().ResolveUnknownSubmit(context.Background(), auth(r, &v2.ResolveUnknownSubmitRequest{SessionId: id, AttemptId: original.AttemptId, Action: v2.SubmitRecoveryAction_SUBMIT_RECOVERY_ACTION_CHECK_STATUS}, true))
	must(err)
	r.record("native-presend-check-status", checked.Msg)
	current := checked.Msg.GetAttempt()
	if current.GetAttemptId() != original.AttemptId || current.GetClientAttemptId() != original.ClientAttemptId || !current.GetReplayAllowed() || current.GetSubstate() != v2.AttemptSubstate_ATTEMPT_SUBSTATE_RETRY_SAME_KEY {
		panic("actual original lookup did not permit same-key replay")
	}
	observed, err := os.ReadFile(filepath.Join(r.input.Home, "gate-b-presend-lookups.jsonl"))
	must(err)
	found := false
	for _, line := range bytes.Split(observed, []byte{10}) {
		if len(line) == 0 {
			continue
		}
		lookup := new(pb.LookupOperationResponse)
		must(protojson.Unmarshal(line, lookup))
		absent := lookup.GetAbsent()
		if absent.GetOperation().GetIdempotencyKey() == receipt.Key &&
			absent.GetOperation().GetOperationKind() == pb.OperationKind_OPERATION_KIND_SUBMIT_TURN &&
			absent.GetOperation().GetCallerScope().GetRunId() == receipt.Run &&
			absent.GetCompleteAuthoritativeLookup() && absent.GetRetainedNamespaceFence() != "" {
			r.record("provider-original-submit-absent", lookup)
			found = true
		}
	}
	if !found {
		panic("actual H3 complete original-key absence proof missing")
	}
	q := &v2.ResolveUnknownSubmitRequest{SessionId: id, AttemptId: original.AttemptId, Action: v2.SubmitRecoveryAction_SUBMIT_RECOVERY_ACTION_REPLAY_EXACT}
	replay, err := r.mutationSessionClient().ResolveUnknownSubmit(context.Background(), auth(r, q, true))
	must(err)
	r.record("native-permitted-original-submit-replay", replay.Msg)
	accepted := replay.Msg.GetAttempt()
	if accepted.GetStatus() != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED || accepted.GetAttemptId() != original.AttemptId || accepted.GetAcceptedTurnId() == "" {
		panic("permitted original Submit replay changed identity or was not accepted")
	}
	duplicate, err := r.mutationSessionClient().ResolveUnknownSubmit(context.Background(), auth(r, q, true))
	must(err)
	r.record("native-accepted-original-submit-replay", duplicate.Msg)
	if duplicate.Msg.GetAttempt().GetAcceptedTurnId() != accepted.AcceptedTurnId || duplicate.Msg.GetAttempt().GetAttemptId() != original.AttemptId {
		panic("accepted original Submit replay changed receipt")
	}
	r.lastTurn[id] = accepted.AcceptedTurnId
	r.final(id)
}
