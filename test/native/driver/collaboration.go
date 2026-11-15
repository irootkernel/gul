package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/encoding/protojson"
)

const collaborationCase = "specialist-collaboration"
const collaborationPrimary = "GUL_COLLAB_PRIMARY"
const collaborationSourceFinal = "GUL_COLLAB_SOURCE_COMPLETE"
const collaborationResult = "GUL_COLLAB_RESULT 한글"

type collaborationReceipt struct {
	Schema       string            `json:"schema"`
	Case         string            `json:"case"`
	Outcome      string            `json:"outcome"`
	Approval     string            `json:"approval_sha256"`
	Request      string            `json:"request_sha256"`
	Operations   []string          `json:"operation_ids"`
	Members      []string          `json:"member_run_ids"`
	Task         string            `json:"task_id"`
	Exchange     string            `json:"exchange_id"`
	Artifact     string            `json:"collaboration_artifact_ref"`
	Cycle        bool              `json:"cycle_rejected"`
	Read         bool              `json:"full_result_verified"`
	Redelivery   bool              `json:"acknowledged_redelivery"`
	Turns        int               `json:"specialist_turns"`
	Calls        int               `json:"native_tool_calls"`
	Posts        int               `json:"responses_requests"`
	Outputs      []json.RawMessage `json:"original_outputs"`
	SourceLength uint64            `json:"source_final_byte_length"`
	SourceHash   string            `json:"source_final_sha256"`
	ResultLength uint64            `json:"collaboration_byte_length"`
	ResultHash   string            `json:"collaboration_sha256"`
	Full         bool              `json:"full_task_pass"`
	Root         string            `json:"-"`
}

func (r *runner) collaborationProof(approval string) *collaborationReceipt {
	var p collaborationReceipt
	must(readM2PrivateJSON(filepath.Join(r.input.Home, "collaboration-native-receipt.json"), &p))
	a, b := sha256.Sum256([]byte(collaborationSourceFinal)), sha256.Sum256([]byte(collaborationResult))
	if p.Schema != "gul.native-collaboration/v1" || p.Case != collaborationCase || p.Outcome != "complete" ||
		p.Approval != approval || p.Request != os.Getenv("GUL_NATIVE_APPROVED_REQUEST_SHA256") ||
		!p.Cycle || !p.Read || !p.Redelivery || p.Turns != 2 || p.Calls < 14 || p.Calls > 32 ||
		p.Posts < 17 || p.Posts > 60 || len(p.Outputs) != p.Calls || len(p.Operations) != 2 || len(p.Members) != 2 ||
		p.Operations[0] == p.Operations[1] || p.Members[0] == p.Members[1] || p.Artifact == "" ||
		p.SourceLength != uint64(len(collaborationSourceFinal)) || p.SourceHash != hex.EncodeToString(a[:]) ||
		p.ResultLength != uint64(len(collaborationResult)) || p.ResultHash != hex.EncodeToString(b[:]) || p.Full {
		panic("original native collaboration proof differs")
	}
	for _, id := range append(append([]string{p.Task, p.Exchange}, p.Operations...), p.Members...) {
		value, err := uuid.Parse(id)
		if err != nil || value.Version() != 7 {
			panic("actual collaboration identity missing")
		}
	}
	return &p
}

func (r *runner) collaborationInventory(p *collaborationReceipt, approval, session string, closed bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, r.input.Images["h3"].Path, "run", "list", "--workspace", r.input.Workspace)
	command.Env = gulEnvironment(os.Environ())
	command.Dir = r.input.Workspace
	raw, err := command.Output()
	must(err)
	var envelope struct {
		OK   bool `json:"ok"`
		Data struct {
			Items []struct {
				ID      string `json:"run_id"`
				Profile string `json:"profile"`
				State   string `json:"state"`
				Writer  struct {
					State string `json:"state"`
				} `json:"writer_authority"`
				Access      string `json:"requested_access"`
				WriterState string `json:"writer_state"`
				Thread      string `json:"thread_id"`
				Instruction struct {
					Schema string `json:"schema"`
				} `json:"instruction_identity"`
			} `json:"items"`
		} `json:"data"`
	}
	must(json.Unmarshal(raw, &envelope))
	if !envelope.OK || len(envelope.Data.Items) != 3 {
		panic("complete collaboration three-Run inventory required")
	}
	seen, threads := map[string]bool{}, map[string]bool{}
	root := ""
	for _, row := range envelope.Data.Items {
		if row.ID == "" || seen[row.ID] {
			panic("duplicate collaboration Run")
		}
		seen[row.ID] = true
		if row.ID == p.Members[0] || row.ID == p.Members[1] {
			if row.Access != "read-only" || row.WriterState != "none" || row.Thread == "" || threads[row.Thread] ||
				row.Instruction.Schema != "dolgorae.instructions/v2" {
				panic("actual collaboration peer safe identity differs")
			}
			threads[row.Thread] = true
		} else {
			if root != "" || row.Profile != nativePolicyName || (closed && (row.State != "closed" || row.Writer.State != "none")) {
				panic("collaboration Root identity differs")
			}
			root = row.ID
		}
	}
	if root == "" || !seen[p.Members[0]] || !seen[p.Members[1]] || (p.Root != "" && p.Root != root) {
		panic("original collaboration member/Root set changed")
	}
	p.Root = root
	name := "collaboration-identity.json"
	if closed {
		name = "collaboration-closed-inventory.json"
	}
	must(writeM2PrivateReceiptAtomic(filepath.Join(r.input.Home, name), map[string]any{
		"schema": "gul.native-collaboration-inventory/v1", "request_sha256": p.Request, "approval_sha256": approval,
		"gul_session_id": session, "root_run_id": root, "member_run_ids": p.Members, "operation_ids": p.Operations,
		"task_id": p.Task, "exchange_id": p.Exchange, "actual_public_inventory": json.RawMessage(raw),
		"child_lifecycle_observed": false,
	}))
}

// Select required interrupt consent once from current eligibility. After dispatch,
// only observe that original Close; never replace its mode, key or action.
func (r *runner) collaborationClose(id, key string) error {
	if r.closes == nil {
		r.closes = map[string]*closeProgress{}
	}
	p := r.closes[id]
	if p == nil {
		p = &closeProgress{Key: key, BaseKey: key}
		r.closes[id] = p
	}
	if p.ObservedClosed {
		return nil
	}
	if !p.Dispatched {
		current, err := r.sessionClient().GetSession(context.Background(), auth(r, &v2.GetSessionRequest{SessionId: id}, false))
		if err != nil {
			return err
		}
		if current.Msg.GetSession().GetState() != v2.SessionState_SESSION_STATE_IDLE || !current.Msg.SendEligible {
			return errors.New("C1 requires current settled Root before Close")
		}
		state, err := r.operatorClient().GetOperatorState(context.Background(), auth(r, &v2.GetOperatorStateRequest{SessionId: id}, false))
		if err != nil {
			return err
		}
		if !state.Msg.CanClose || state.Msg.OutcomeUnknown || state.Msg.Closing {
			return errors.New("C1 requires current owned Close eligibility")
		}
		r.record("collaboration-current-close-eligible", state.Msg)
		r.collaborationConsent = state.Msg.RequiresInterruptConsent
		p.Dispatched = true
		response, err := r.operatorClient().Close(context.Background(), auth(r, &v2.CloseRequest{SessionId: id, ClientRequestId: p.Key, Confirmed: true, InterruptConsent: r.collaborationConsent}, true))
		if err != nil {
			return err
		}
		r.record("collaboration-original-close", response.Msg)
		p.Status = response.Msg.Status
		if response.Msg.Status == v2.RunActionStatus_RUN_ACTION_STATUS_REJECTED {
			return errors.New("original collaboration Close rejected")
		}
	}
	if err := r.browserClosed(id); err != nil {
		return err
	}
	p.ObservedClosed = true
	return nil
}

func (r *runner) settleFunctionalSession(selected, id string) error {
	if selected != collaborationCase {
		return r.close(id, "functional-cleanup-"+id)
	}
	p := r.closes[id]
	if p == nil || !p.Dispatched {
		return errors.New("C1 failed before original Close dispatch; preserve custody without fallback mutation")
	}
	if p.ObservedClosed {
		return nil
	}
	if err := r.browserClosed(id); err != nil {
		return err
	}
	p.ObservedClosed = true
	return nil
}

func (r *runner) collaborationTerminal(p *collaborationReceipt, approval, session string) {
	a, b, c := r.nativeTerminalProof(p.Root)
	expected := pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED
	if r.collaborationConsent {
		expected = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ABORTED
	}
	if a.Lifecycle != expected {
		panic("original collaboration Close outcome differs from selected consent")
	}
	encoding := protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: true}
	aggregate, err := encoding.Marshal(a)
	must(err)
	run, err := encoding.Marshal(b)
	must(err)
	writer, err := encoding.Marshal(c)
	must(err)
	must(writeM2PrivateReceiptAtomic(filepath.Join(r.input.Home, "collaboration-terminal.json"), map[string]any{
		"schema": "gul.native-collaboration-terminal/v1", "request_sha256": p.Request, "approval_sha256": approval,
		"gul_session_id": session, "root_run_id": p.Root, "member_run_ids": p.Members, "operation_ids": p.Operations,
		"task_id": p.Task, "exchange_id": p.Exchange, "collaboration_artifact_ref": p.Artifact,
		"aggregate": json.RawMessage(aggregate), "Root": json.RawMessage(run), "workspace_writer": json.RawMessage(writer),
		"child_lifecycle_observed": false, "retirement_authority": "terminal aggregate", "interrupt_consent": r.collaborationConsent,
	}))
}

func (r *runner) runFunctionalCollaboration(workspace, approval string) {
	created := r.createMode(workspace, collaborationCase, collaborationPrimary, v2.SessionMode_SESSION_MODE_READ_ONLY)
	id := created.Session.SessionId
	r.final(id)
	r.observeNativeHome()
	r.observeNativeCodeHome(r.input.ObserverCodexHome)
	p := r.collaborationProof(approval)
	r.collaborationInventory(p, approval, id, false)
	publication := &publicationReceipt{Task: p.Task, Member: p.Members[0], Length: p.SourceLength, Hash: p.SourceHash}
	r.readPublishedTask(id, publication, "collaboration-before-close", collaborationSourceFinal)
	must(r.collaborationClose(id, "collaboration-close-"+id))
	r.readPublishedTask(id, publication, "collaboration-after-close", collaborationSourceFinal)
	r.collaborationInventory(p, approval, id, true)
	r.collaborationTerminal(p, approval, id)
}
