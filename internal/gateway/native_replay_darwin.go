//go:build native_gate_b && !release && darwin

package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type nativeReplaySpec struct {
	Schema    string `json:"schema"`
	Approval  string `json:"approval_sha256"`
	H3        string `json:"h3_sha256"`
	Workspace string `json:"workspace"`
	Message   string `json:"message_sha256"`
}
type nativeReplayReceipt struct {
	Schema    string `json:"schema"`
	Approval  string `json:"approval_sha256"`
	Run       string `json:"run_id"`
	Key       string `json:"idempotency_key"`
	Request   string `json:"request_sha256"`
	Forwarded bool   `json:"forwarded"`
}

type nativeTimelineFaultSpec struct {
	Schema      string `json:"schema"`
	Approval    string `json:"approval_sha256"`
	H3          string `json:"h3_sha256"`
	Workspace   string `json:"workspace"`
	Run         string `json:"run_id"`
	AfterCursor string `json:"after_cursor,omitempty"`
}

type nativeTimelineFaultReceipt struct {
	Schema      string `json:"schema"`
	Approval    string `json:"approval_sha256"`
	Run         string `json:"run_id"`
	AfterCursor string `json:"after_cursor"`
	Forwarded   bool   `json:"forwarded"`
	Synthesized bool   `json:"synthesized_provider_data"`
}

func readNativeReplayFile(path string, output any) error {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 4096 || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 {
		return ErrIdentity
	}
	decoder := json.NewDecoder(io.LimitReader(f, 4097))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(output); err != nil {
		return ErrIdentity
	}
	if decoder.Decode(new(any)) != io.EOF {
		return ErrIdentity
	}
	return nil
}

// Runtime admission does not grant fault-injection capability.
func nativeReplayCandidateDigest(selection string) (string, bool) {
	switch selection {
	case FixedH3Candidate:
		return FixedH3SHA256, true
	case CurrentQualificationCandidate:
		return CurrentQualificationSHA256, true
	case Codex169Candidate:
		return Codex169SHA256, true
	default:
		return "", false
	}
}

// This test-build-only seam cannot create a provider outcome or lookup proof.
// It runs inside callV2's invoke boundary, after normal carrier validation.
func (g *Gateway) nativeReplayBeforeSend(request *pb.SubmitTurnRequest) error {
	expectedDigest, known := nativeReplayCandidateDigest(g.config.DevelopmentCandidate)
	if !known {
		return nil
	}
	var spec nativeReplaySpec
	if err := readNativeReplayFile(filepath.Join(g.config.Home, "gate-b-presend-fault.json"), &spec); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if request == nil {
		return ErrIdentity
	}
	message := sha256.Sum256([]byte(request.Message))
	if hex.EncodeToString(message[:]) != spec.Message {
		return nil
	}
	approval, err := hex.DecodeString(spec.Approval)
	if err != nil || len(approval) != 32 || spec.Schema != "gul.native-presend-fault/v1" || spec.H3 != expectedDigest ||
		ValidateDevelopmentCandidate(g.config.DevelopmentCandidate, g.config.Home) != nil ||
		spec.Workspace != request.GetRun().GetWorkspace().GetAbsolutePath() ||
		request.GetRun().GetWorkspace().GetExpectedWorkspaceId() == "" || request.GetRun().GetRunId() == "" || request.IdempotencyKey == "" {
		return ErrIdentity
	}
	rootAllowed := false
	for _, root := range g.config.WorkspaceRoots {
		rootAllowed = rootAllowed || root == spec.Workspace
	}
	if !rootAllowed {
		return ErrIdentity
	}
	original := proto.Clone(request).(*pb.SubmitTurnRequest)
	original.Context = nil
	// The checked recovery contract refreshes this concurrency precondition.
	original.ExpectedStateRevision = 0
	body, err := proto.MarshalOptions{Deterministic: true}.Marshal(original)
	if err != nil {
		return ErrIdentity
	}
	digest := sha256.Sum256(body)
	receipt := nativeReplayReceipt{Schema: "gul.native-presend-receipt/v1", Approval: spec.Approval, Run: request.Run.RunId, Key: request.IdempotencyKey, Request: hex.EncodeToString(digest[:])}
	path := filepath.Join(g.config.Home, "gate-b-presend-receipt.json")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if errors.Is(err, os.ErrExist) {
		var prior nativeReplayReceipt
		if readNativeReplayFile(path, &prior) != nil || prior != receipt {
			return ErrIdentity
		}
		return nil
	}
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(receipt)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return connect.NewError(connect.CodeUnavailable, errors.New("native test-build pre-forward transport loss"))
}

// This test-build-only seam holds the selected client timeline read fault until
// the driver removes its private spec, within the bounded Case 6 operation.
// without synthesizing provider items or altering Run/Interaction/aggregate state.
func (g *Gateway) nativeTimelineBeforeRead(request *pb.ListRunTimelineItemsRequest) error {
	candidate := g.config.DevelopmentCandidate
	if candidate != FixedH3Candidate && candidate != StartupQuiescenceCandidate && candidate != H3ReleaseCandidate {
		return nil
	}
	var spec nativeTimelineFaultSpec
	if err := readNativeReplayFile(filepath.Join(g.config.Home, "m2-timeline-fault.json"), &spec); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if request == nil {
		return ErrIdentity
	}
	approval, err := hex.DecodeString(spec.Approval)
	expectedDigest := FixedH3SHA256
	if candidate == StartupQuiescenceCandidate {
		expectedDigest = StartupQuiescenceSHA256
	} else if candidate == H3ReleaseCandidate {
		expectedDigest = H3ReleaseSHA256
	}
	if err != nil || len(approval) != 32 || spec.Schema != "gul.native-m2-timeline-fault/v1" || spec.H3 != expectedDigest ||
		ValidateDevelopmentCandidate(g.config.DevelopmentCandidate, g.config.Home) != nil ||
		spec.Workspace != request.GetRun().GetWorkspace().GetAbsolutePath() ||
		request.GetRun().GetWorkspace().GetExpectedWorkspaceId() == "" || request.GetRun().GetRunId() == "" {
		return ErrIdentity
	}
	rootAllowed := false
	for _, root := range g.config.WorkspaceRoots {
		rootAllowed = rootAllowed || root == spec.Workspace
	}
	if !rootAllowed {
		return ErrIdentity
	}
	if spec.Run != request.GetRun().GetRunId() {
		return nil
	}
	if spec.AfterCursor != "" && request.GetAfterCursor() != spec.AfterCursor {
		return nil
	}
	receipt := nativeTimelineFaultReceipt{
		Schema:      "gul.native-m2-timeline-fault-receipt/v1",
		Approval:    spec.Approval,
		Run:         request.Run.RunId,
		AfterCursor: request.GetAfterCursor(),
		Forwarded:   false,
		Synthesized: false,
	}
	path := filepath.Join(g.config.Home, "m2-timeline-fault-receipt.json")
	created, err := createNativeM2Evidence(path, receipt)
	if err != nil {
		return err
	}
	if !created {
		var prior nativeTimelineFaultReceipt
		if readNativeReplayFile(path, &prior) != nil || prior != receipt {
			return ErrIdentity
		}
	}
	return connect.NewError(connect.CodeUnavailable, errors.New("native test-build client timeline read fault"))
}

func (g *Gateway) nativeReplayObserveLookup(request *pb.LookupOperationRequest, response *pb.LookupOperationResponse) error {
	if _, known := nativeReplayCandidateDigest(g.config.DevelopmentCandidate); !known {
		return nil
	}
	receipts := []struct{ receipt, log string }{
		{"gate-b-presend-receipt.json", "gate-b-presend-lookups.jsonl"},
	}
	if g.config.DevelopmentCandidate == FixedH3Candidate {
		receipts = append(receipts, struct{ receipt, log string }{"m2-mid-submit-pending.json", "m2-mid-submit-lookups.jsonl"})
	}
	lookupLogPath := ""
	for _, candidate := range receipts {
		var receipt nativeReplayReceipt
		if err := readNativeReplayFile(filepath.Join(g.config.Home, candidate.receipt), &receipt); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		op := request.GetOperation()
		if receipt.Run != "" && receipt.Key != "" &&
			op.GetIdempotencyKey() == receipt.Key && op.GetCallerScope().GetRunId() == receipt.Run {
			lookupLogPath = filepath.Join(g.config.Home, candidate.log)
			break
		}
	}
	if lookupLogPath == "" {
		return nil
	}
	body, err := protojson.Marshal(response)
	if err != nil || len(body) > 65536 {
		return ErrIdentity
	}
	f, err := os.OpenFile(lookupLogPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 || info.Size() > 1<<20 {
		return ErrIdentity
	}
	_, err = f.Write(append(body, byte(10)))
	if err == nil {
		err = f.Sync()
	}
	return err
}
