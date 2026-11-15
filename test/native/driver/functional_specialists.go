package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/encoding/protojson"
)

type functionalSpecialistMember struct {
	Member       string `json:"member_ref"`
	Run          string `json:"run_ref"`
	ScopeKind    string `json:"scope_kind"`
	Scope        string `json:"scope_ref"`
	Role         string `json:"role_ref"`
	RoleDigest   string `json:"role_snapshot_digest"`
	ConfigDigest string `json:"agent_configuration_digest"`
	State        string `json:"state"`
}
type functionalSpecialistTask struct {
	Task     string `json:"task_ref"`
	Member   string `json:"member_ref"`
	Accepted string `json:"accepted_task_digest"`
	Result   string `json:"result_digest"`
	State    string `json:"state"`
}
type functionalSpecialistReceipt struct {
	Schema  string `json:"schema"`
	Case    string `json:"case"`
	Outcome string `json:"outcome"`
	Scope   struct {
		Kind string `json:"scope_kind"`
		Ref  string `json:"scope_ref"`
	} `json:"scope"`
	Member   *functionalSpecialistMember `json:"member"`
	Task     *functionalSpecialistTask   `json:"task"`
	Accepted json.RawMessage             `json:"accepted_task_identity"`
	Release  *struct {
		OK    bool `json:"ok"`
		Facts struct {
			Member functionalSpecialistMember `json:"member"`
		} `json:"facts"`
	} `json:"release"`
	Denied *struct {
		OK    bool `json:"ok"`
		Error struct {
			Code           string `json:"code"`
			Effect         string `json:"effect"`
			Classification string `json:"classification"`
			Action         string `json:"required_action"`
		} `json:"error"`
	} `json:"denied"`
	ProtocolError   json.RawMessage `json:"protocol_error"`
	SpecialistTurns int             `json:"specialist_turns"`
	Calls           int             `json:"tool_calls"`
	Posts           int             `json:"response_posts"`
}

func decodeSpecialistReceipt(body []byte, selected string) (*functionalSpecialistReceipt, error) {
	var receipt functionalSpecialistReceipt
	if len(body) > 512<<10 || json.Unmarshal(body, &receipt) != nil ||
		receipt.Schema != "gul.native-specialist-results/v1" || receipt.Case != selected ||
		receipt.Outcome != "complete" || receipt.Scope.Kind != "orchestrated_session" || receipt.Scope.Ref == "" ||
		string(receipt.ProtocolError) != "null" || receipt.Posts > 40 {
		return nil, errors.New("specialist native protocol did not complete")
	}
	if selected == "disabled" {
		if receipt.Member != nil || receipt.Task != nil || receipt.Release != nil ||
			receipt.SpecialistTurns != 0 || receipt.Calls != 3 || receipt.Denied == nil || receipt.Denied.OK ||
			receipt.Denied.Error.Code != "SPECIALIST_POLICY_DENIED" || receipt.Denied.Error.Effect != "none" ||
			receipt.Denied.Error.Classification != "Rejected" || receipt.Denied.Error.Action != "fix_request" {
			return nil, errors.New("disabled specialist control admitted effects or lost typed refusal")
		}
		return &receipt, nil
	}
	member, task := receipt.Member, receipt.Task
	expectedTurns := 1
	if selected == "artifact" || selected == "queue-artifact" {
		expectedTurns = 2
	}
	turnsMatch := receipt.SpecialistTurns == expectedTurns
	if selected == "queue-inline" {
		turnsMatch = receipt.SpecialistTurns >= 1 && receipt.SpecialistTurns <= 2
	}
	if member == nil || task == nil || member.Member == "" || member.Run == "" || member.Run == receipt.Scope.Ref ||
		member.Scope != receipt.Scope.Ref || member.ScopeKind != receipt.Scope.Kind || member.Role != "observer" ||
		task.Task == "" || task.Member != member.Member || task.Accepted == "" || task.Result == "" ||
		task.State != "completed" || !turnsMatch {
		return nil, errors.New("specialist result receipt identity differs")
	}
	if (selected == "artifact" || selected == "queue-artifact") && (receipt.Release == nil || !receipt.Release.OK ||
		receipt.Release.Facts.Member.Member != member.Member || receipt.Release.Facts.Member.Run != member.Run ||
		receipt.Release.Facts.Member.State != "released") {
		return nil, errors.New("specialist large result lacks explicit member release")
	}
	return &receipt, nil
}

func (r *runner) specialistReceipt(selected string) *functionalSpecialistReceipt {
	body, err := os.ReadFile(filepath.Join(r.input.Home, "specialist-"+selected+".json"))
	must(err)
	receipt, err := decodeSpecialistReceipt(body, selected)
	must(err)
	must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "specialist-public-receipt", "receipt": json.RawMessage(body)}))
	return receipt
}

func verifySpecialistDocument(document *v2.ResultDocument, receipt *functionalSpecialistReceipt, expected []byte) error {
	if document == nil || document.Availability != "available" || document.TaskId != receipt.Task.Task ||
		document.ResultId == "" || document.ResultDigest != receipt.Task.Result {
		return errors.New("Gul specialist result document differs")
	}
	var identity pb.CompleteResultIdentity
	if err := protojson.Unmarshal([]byte(document.IdentityJson), &identity); err != nil {
		return err
	}
	source := identity.Source
	if source == nil || source.TaskRef != receipt.Task.Task || source.WorkerRef != receipt.Member.Member ||
		source.ScopeKind != receipt.Scope.Kind || source.ScopeRef != receipt.Scope.Ref ||
		source.AcceptedTaskDigest != receipt.Task.Accepted || source.RoleSnapshotDigest != receipt.Member.RoleDigest ||
		source.AgentConfigurationDigest != receipt.Member.ConfigDigest ||
		identity.TerminalOutcome != pb.TaskOutcome_TASK_OUTCOME_COMPLETED {
		return errors.New("Gul original result identity differs from actual native Task")
	}
	hash := sha256.Sum256(expected)
	digest := hex.EncodeToString(hash[:])
	if identity.FinalResponse == nil || identity.FinalResponse.ByteLength != uint64(len(expected)) ||
		identity.FinalResponse.Sha256 != "sha256:"+digest {
		return errors.New("Gul original result final-response identity differs")
	}
	found := 0
	for _, content := range document.Contents {
		if content.Selector == "final" {
			found++
			if content.Availability != "available" || content.ByteLength != uint64(len(expected)) || content.Sha256 != digest {
				return errors.New("Gul original result content identity differs")
			}
		}
	}
	if found != 1 {
		return errors.New("Gul final-response selector missing or ambiguous")
	}
	return nil
}

func (r *runner) readSpecialistResult(id string, receipt *functionalSpecialistReceipt, expected []byte) {
	client := gulv2connect.NewConversationServiceClient(r.http, r.origin)
	got, err := client.GetResult(context.Background(), auth(r, &v2.GetResultRequest{SessionId: id, TaskId: receipt.Task.Task}, false))
	must(err)
	must(verifySpecialistDocument(got.Msg, receipt, expected))
	r.record("specialist-"+receipt.Case+"-document", got.Msg)
	hash := sha256.Sum256(expected)
	digest := hex.EncodeToString(hash[:])
	var full bytes.Buffer
	chunks := 0
	for full.Len() < len(expected) {
		offset := uint64(full.Len())
		reply, err := client.ReadResultChunk(context.Background(), auth(r, &v2.ReadResultChunkRequest{
			SessionId: id, Kind: "individual", SourceId: receipt.Task.Task, ResultId: got.Msg.ResultId,
			Selector: "final", Offset: offset, Length: 64 << 10,
			ExpectedByteLength: uint64(len(expected)), ExpectedSha256: digest,
		}, false))
		must(err)
		chunk := reply.Msg
		if chunk.Offset != offset || chunk.TotalByteLength != uint64(len(expected)) || chunk.Sha256 != digest ||
			len(chunk.Data) == 0 || len(chunk.Data) > 64<<10 || full.Len()+len(chunk.Data) > len(expected) ||
			chunk.Eof != (full.Len()+len(chunk.Data) == len(expected)) {
			panic("Gul result chunk boundaries or identity differ")
		}
		full.Write(chunk.Data)
		chunks++
	}
	if !bytes.Equal(full.Bytes(), expected) {
		panic("Gul full original result bytes differ")
	}
	must(json.NewEncoder(r.evidence).Encode(map[string]any{
		"kind": "specialist-complete-bytes-verified", "case": receipt.Case, "task": receipt.Task.Task,
		"member": receipt.Member.Member, "result": got.Msg.ResultId, "byte_length": full.Len(),
		"sha256": digest, "chunks": chunks, "after_member_release": true,
	}))
	// Listing is a distinct publication projection, not proof of these direct reads.
	page, err := client.ListResults(context.Background(), auth(r, &v2.ListResultsRequest{SessionId: id, Limit: 50}, false))
	if err != nil {
		must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "specialist-listing-observation",
			"case": receipt.Case, "transport_code": connect.CodeOf(err).String(), "listing_pass": false}))
	} else {
		r.record("specialist-"+receipt.Case+"-listing-observed", page.Msg)
	}
}

func (r *runner) runFunctionalSpecialists(workspaceID, selected string) {
	first := "inline"
	if selected == "specialist-disabled" {
		first = "disabled"
	}
	created := r.createMode(workspaceID, selected, "GUL_F7_PRIMARY_"+strings.ToUpper(first), v2.SessionMode_SESSION_MODE_READ_ONLY)
	if created.Session.Mode != v2.SessionMode_SESSION_MODE_READ_ONLY {
		panic("specialist Primary mode changed")
	}
	id := created.Session.SessionId
	r.final(id)
	r.observeNativeHome()
	initial := r.specialistReceipt(first)
	if first == "disabled" {
		return
	}
	r.observeNativeCodeHome(r.input.ObserverCodexHome)
	r.send(id, "GUL_F7_PRIMARY_ARTIFACT", "gul-f7-primary-artifact")
	r.final(id)
	large := r.specialistReceipt("artifact")
	if large.Member.Member != initial.Member.Member || large.Member.Run != initial.Member.Run ||
		large.Scope != initial.Scope || large.Task.Task == initial.Task.Task {
		panic("second specialist Task did not reuse the same actual member")
	}
	// Finish the native member lifecycle before cross-layer assertions so a
	// result-consumer failure cannot strand an otherwise idle specialist.
	r.readSpecialistResult(id, initial, []byte("GUL_F7_SPECIALIST_INLINE"))
	r.readSpecialistResult(id, large, []byte("GUL_F7_SPECIALIST_ARTIFACT:"+strings.Repeat("λ", 600000)))
}
