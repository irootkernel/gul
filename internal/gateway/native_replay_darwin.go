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

// This test-build-only seam cannot create a provider outcome or lookup proof.
// It runs inside callV2's invoke boundary, after normal carrier validation.
func (g *Gateway) nativeReplayBeforeSend(request *pb.SubmitTurnRequest) error {
	if g.config.DevelopmentCandidate != FixedH3Candidate {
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
	if err != nil || len(approval) != 32 || spec.Schema != "gul.native-presend-fault/v1" || spec.H3 != FixedH3SHA256 ||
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

func (g *Gateway) nativeReplayObserveLookup(request *pb.LookupOperationRequest, response *pb.LookupOperationResponse) error {
	if g.config.DevelopmentCandidate != FixedH3Candidate {
		return nil
	}
	var receipt nativeReplayReceipt
	if err := readNativeReplayFile(filepath.Join(g.config.Home, "gate-b-presend-receipt.json"), &receipt); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if request.GetOperation().GetIdempotencyKey() != receipt.Key {
		return nil
	}
	body, err := protojson.Marshal(response)
	if err != nil || len(body) > 65536 {
		return ErrIdentity
	}
	f, err := os.OpenFile(filepath.Join(g.config.Home, "gate-b-presend-lookups.jsonl"), os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0600)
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
