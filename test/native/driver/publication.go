package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

const publicationCase = "published-result"
const publicationPrimary = "GUL_PUBLICATION_PRIMARY"
const publicationFinal = "GUL_PUBLICATION_FINAL 한글"

type publicationReceipt struct {
	Schema    string          `json:"schema"`
	Case      string          `json:"case"`
	Approval  string          `json:"approval_sha256"`
	Request   string          `json:"request_sha256"`
	Outcome   string          `json:"outcome"`
	Operation string          `json:"operation_id"`
	Member    string          `json:"member_run_id"`
	Task      string          `json:"task_id"`
	Turns     int             `json:"specialist_turns"`
	Calls     int             `json:"native_tool_calls"`
	Posts     int             `json:"responses_requests"`
	Length    uint64          `json:"final_byte_length"`
	Hash      string          `json:"final_sha256"`
	Full      bool            `json:"full_task_pass"`
	Outputs   json.RawMessage `json:"original_outputs"`
	Root      string          `json:"-"`
	Result    string          `json:"-"`
}

func (r *runner) publicationProof(approval string) *publicationReceipt {
	var proof publicationReceipt
	must(readM2PrivateJSON(filepath.Join(r.input.Home, "publication-native-receipt.json"), &proof))
	hash := sha256.Sum256([]byte(publicationFinal))
	if proof.Schema != "gul.native-publication/v1" || proof.Case != publicationCase || proof.Approval != approval ||
		proof.Request != os.Getenv("GUL_NATIVE_APPROVED_REQUEST_SHA256") || proof.Outcome != "complete" ||
		proof.Turns != 1 || proof.Calls < 5 || proof.Calls > 12 || proof.Posts < 6 || proof.Posts > 40 ||
		proof.Length != uint64(len(publicationFinal)) || proof.Hash != hex.EncodeToString(hash[:]) || proof.Full || len(proof.Outputs) == 0 {
		panic("actual native publication receipt differs")
	}
	for _, id := range []string{proof.Operation, proof.Member, proof.Task} {
		value, err := uuid.Parse(id)
		if err != nil || value.Version() != 7 {
			panic("actual native publication identity missing")
		}
	}
	return &proof
}

func (r *runner) readPublication(id string, proof *publicationReceipt, phase string) {
	r.readPublishedTask(id, proof, phase, publicationFinal)
}

func (r *runner) readPublishedTask(id string, proof *publicationReceipt, phase, original string) {
	client := gulv2connect.NewConversationServiceClient(r.http, r.origin)
	page, err := client.ListResults(context.Background(), auth(r, &v2.ListResultsRequest{SessionId: id, Limit: 1}, false))
	must(err)
	if page.Msg.Availability != "available" || len(page.Msg.Items) != 1 || page.Msg.NextPageCursor != "" || page.Msg.PublicationHead != 1 {
		panic("one actual published result was not discovered through Gul")
	}
	item := page.Msg.Items[0]
	if item.ResultId == "" || item.TaskId != proof.Task || item.WorkerRef != proof.Member || item.Role != "observer" ||
		item.ByteLength != proof.Length || item.Sha256 != proof.Hash || item.PublicationOrder != 1 ||
		item.PublicationPageCursor != "" || item.PublicationPageLimit != 1 ||
		(proof.Result != "" && item.ResultId != proof.Result) {
		panic("Gul publication differs from actual native Task")
	}
	proof.Result = item.ResultId
	r.record("publication-list-"+phase, page.Msg)
	got, err := client.ReadResultChunk(context.Background(), auth(r, &v2.ReadResultChunkRequest{
		SessionId: id, Kind: "publication", SourceId: item.ResultId, ResultId: item.ResultId, Selector: "final",
		Length: 64 << 10, ExpectedByteLength: item.ByteLength, ExpectedSha256: item.Sha256,
		PublicationPageCursor: item.PublicationPageCursor, PublicationPageLimit: item.PublicationPageLimit,
	}, false))
	must(err)
	if got.Msg.Offset != 0 || got.Msg.TotalByteLength != proof.Length || got.Msg.Sha256 != proof.Hash || !got.Msg.Eof ||
		!bytes.Equal(got.Msg.Data, []byte(original)) {
		panic("complete Gul publication bytes differ")
	}
	must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "publication-complete-bytes", "phase": phase,
		"task_id": proof.Task, "member_run_id": proof.Member, "result_id": proof.Result, "byte_length": proof.Length, "sha256": proof.Hash}))
}

func (r *runner) publicationInventory(proof *publicationReceipt, approval, id string, closed bool) {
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
				ID              string `json:"run_id"`
				Profile         string `json:"profile"`
				RequestedAccess string `json:"requested_access"`
				WriterState     string `json:"writer_state"`
				ThreadID        string `json:"thread_id"`
				Instruction     struct {
					Schema string `json:"schema"`
				} `json:"instruction_identity"`
				State  string `json:"state"`
				Writer struct {
					State string `json:"state"`
				} `json:"writer_authority"`
				Recovery struct {
					Key string `json:"recorded_server_key"`
				} `json:"recovery"`
			} `json:"items"`
		} `json:"data"`
	}
	must(json.Unmarshal(raw, &envelope))
	if !envelope.OK || len(envelope.Data.Items) != 2 {
		panic("complete publication Root/member inventory differs")
	}
	root := ""
	seen := map[string]bool{}
	for _, row := range envelope.Data.Items {
		if row.ID == "" || seen[row.ID] {
			panic("duplicate publication Run inventory")
		}
		seen[row.ID] = true
		if row.ID == proof.Member {
			if row.RequestedAccess != "read-only" || row.WriterState != "none" || row.ThreadID == "" || row.Instruction.Schema != "dolgorae.instructions/v2" {
				panic("publication caller-safe member identity differs")
			}
		} else {
			if root != "" || row.Profile != nativePolicyName {
				panic("unexpected publication Run")
			}
			root = row.ID
		}
		if closed && row.ID != proof.Member && (row.State != "closed" || row.Writer.State != "none") {
			panic("legacy aggregate did not close every Run/Writer")
		}
	}
	if root == "" || !seen[proof.Member] || (proof.Root != "" && proof.Root != root) {
		panic("publication Root changed")
	}
	proof.Root = root
	name := "publication-identity.json"
	if closed {
		name = "publication-closed-inventory.json"
	}
	must(writeM2PrivateReceiptAtomic(filepath.Join(r.input.Home, name), map[string]any{
		"schema": "gul.native-publication-inventory/v1", "approval_sha256": approval, "request_sha256": proof.Request,
		"gul_session_id": id, "root_run_id": root, "member_run_id": proof.Member, "task_id": proof.Task,
		"actual_public_inventory": json.RawMessage(raw), "aggregate_terminal": closed, "child_lifecycle_observed": false,
		"binding_basis": "sole fresh Gul Root and actual transport-bound legacy Specialist operation/Task; caller-safe member identity; terminal aggregate owns retirement; public inventory is an independent oracle, never a Gul fallback"}))
	if closed {
		r.publicationTerminalReceipt(proof, approval, id)
	}
}
