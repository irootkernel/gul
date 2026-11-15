//go:build native_gate_b && !release && darwin

package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

type nativeM2Boundary struct {
	nativeReplayReceipt
	Turn        string `json:"accepted_turn_id"`
	Correlation string `json:"correlation_id"`
}

type nativeM2DeadlineBoundary struct {
	nativeM2Boundary
	Cause string `json:"cause"`
}

type nativeM2KilledGateway struct {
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

// Only the singleton Gul host publishes these three private marker names.
// Serialize check-and-publish and rename a finished file so strict readers never
// mistake an in-progress JSON write for invalid evidence.
var nativeM2PublicationMu sync.Mutex

func createNativeM2Evidence(path string, value any) (bool, error) {
	nativeM2PublicationMu.Lock()
	defer nativeM2PublicationMu.Unlock()
	if _, err := os.Lstat(path); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".m2-evidence-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(value)
	if err == nil {
		err = f.Sync()
	}
	closed := f.Close()
	if err != nil {
		return false, err
	}
	if closed != nil {
		return false, closed
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return false, err
	}
	return true, nil
}

// The seam never creates provider acceptance. It first fences actual request
// material, then can hide a real accepted response only after the harness has
// killed the identity-verified owned gateway following native Responses handoff.
func (g *Gateway) nativeM2Material(q *pb.SubmitTurnRequest) (nativeReplayReceipt, bool, error) {
	if g.config.DevelopmentCandidate != FixedH3Candidate {
		return nativeReplayReceipt{}, false, nil
	}
	var spec nativeReplaySpec
	if err := readNativeReplayFile(filepath.Join(g.config.Home, "m2-mid-submit-fault.json"), &spec); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nativeReplayReceipt{}, false, nil
		}
		return nativeReplayReceipt{}, false, err
	}
	if q == nil {
		return nativeReplayReceipt{}, false, ErrIdentity
	}
	message := sha256.Sum256([]byte(q.Message))
	if hex.EncodeToString(message[:]) != spec.Message {
		return nativeReplayReceipt{}, false, nil
	}
	approval, err := hex.DecodeString(spec.Approval)
	if err != nil || len(approval) != 32 || spec.Schema != "gul.native-m2-mid-submit-fault/v1" || spec.H3 != FixedH3SHA256 ||
		ValidateDevelopmentCandidate(g.config.DevelopmentCandidate, g.config.Home) != nil ||
		spec.Workspace != q.GetRun().GetWorkspace().GetAbsolutePath() || q.GetRun().GetWorkspace().GetExpectedWorkspaceId() == "" ||
		q.GetRun().GetRunId() == "" || q.IdempotencyKey == "" {
		return nativeReplayReceipt{}, false, ErrIdentity
	}
	allowed := false
	for _, root := range g.config.WorkspaceRoots {
		allowed = allowed || root == spec.Workspace
	}
	if !allowed {
		return nativeReplayReceipt{}, false, ErrIdentity
	}
	copy := proto.Clone(q).(*pb.SubmitTurnRequest)
	copy.Context = nil
	copy.ExpectedStateRevision = 0
	body, err := proto.MarshalOptions{Deterministic: true}.Marshal(copy)
	if err != nil {
		return nativeReplayReceipt{}, false, ErrIdentity
	}
	digest := sha256.Sum256(body)
	return nativeReplayReceipt{Schema: "gul.native-m2-pending/v1", Approval: spec.Approval, Run: q.Run.RunId, Key: q.IdempotencyKey, Request: hex.EncodeToString(digest[:])}, true, nil
}

func (g *Gateway) nativeM2BeforeSend(q *pb.SubmitTurnRequest) error {
	material, armed, err := g.nativeM2Material(q)
	if err != nil || !armed {
		return err
	}
	path := filepath.Join(g.config.Home, "m2-mid-submit-pending.json")
	created, err := createNativeM2Evidence(path, material)
	if err != nil {
		return err
	}
	if !created {
		var prior nativeReplayReceipt
		if readNativeReplayFile(path, &prior) != nil || prior != material {
			return ErrIdentity
		}
	}
	return nil
}

func (g *Gateway) nativeM2KillMatches(proof nativeM2KilledGateway, boundary nativeM2Boundary) bool {
	p, s := proof.Process, proof.Signal
	image := filepath.Join(g.config.Home, "Library/Caches/Gul/runtime", "i-"+FixedH3SHA256[:10], "dolgorae")
	return proof.Schema == "gul.native-m2-mid-submit-gateway-loss-receipt/v1" && proof.Approval == boundary.Approval &&
		proof.H3 == FixedH3SHA256 && proof.Run == boundary.Run && proof.Key == boundary.Key && proof.Forwarded && proof.Handoff &&
		p.Role == "h3_gateway" && p.UID == os.Getuid() && p.PID > 1 && p.PGID > 1 && p.Birth != "" && p.Image == image &&
		len(p.Argv) > 0 && p.Argv[0] == image && p.SHA == FixedH3SHA256 &&
		s.Role == p.Role && s.PID == p.PID && s.PGID == p.PGID && s.Birth == p.Birth && s.SHA == p.SHA &&
		s.Signal == "SIGTERM" && s.Rechecked && s.Absent && s.Samples >= 5 && s.At > 0
}

func (g *Gateway) nativeM2AfterAccepted(ctx context.Context, q *pb.SubmitTurnRequest, accepted *pb.SubmitTurnAccepted) (result error) {
	// Once the actual call returned acceptance, local evidence failures cannot
	// become a definitive no-effect refusal. Preserve execution uncertainty.
	defer func() {
		if result != nil && connect.CodeOf(result) == connect.CodeUnknown && !errors.Is(result, context.Canceled) && !errors.Is(result, context.DeadlineExceeded) {
			result = connect.NewError(connect.CodeUnavailable, errors.New("native accepted response boundary could not be delivered"))
		}
	}()
	material, armed, err := g.nativeM2Material(q)
	if err != nil || !armed {
		return err
	}
	var pending nativeReplayReceipt
	if readNativeReplayFile(filepath.Join(g.config.Home, "m2-mid-submit-pending.json"), &pending) != nil || pending != material {
		return ErrIdentity
	}
	if accepted == nil || accepted.GetIdempotencyKey() != material.Key || accepted.GetRun().GetRunId() != material.Run || accepted.GetAcceptedTurn().GetTurnId() == "" {
		return ErrIdentity
	}
	material.Schema = "gul.native-m2-accepted-boundary/v1"
	material.Forwarded = true
	boundary := nativeM2Boundary{nativeReplayReceipt: material, Turn: accepted.AcceptedTurn.TurnId, Correlation: accepted.CorrelationId}
	path := filepath.Join(g.config.Home, "m2-accepted-boundary.json")
	created, err := createNativeM2Evidence(path, boundary)
	if err != nil {
		return err
	}
	if !created {
		var prior nativeM2Boundary
		if readNativeReplayFile(path, &prior) != nil || prior.nativeReplayReceipt != boundary.nativeReplayReceipt || prior.Turn != boundary.Turn {
			return ErrIdentity
		}
		boundary = prior // Correlation belongs to the first response, not replay identity.
	}
	injectedPath := filepath.Join(g.config.Home, "m2-accepted-loss-injected.json")
	var injected nativeM2Boundary
	if err := readNativeReplayFile(injectedPath, &injected); err == nil {
		if injected != boundary {
			return ErrIdentity
		}
		return nil // Never lose the acknowledgement twice.
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var proof nativeM2KilledGateway
		err := readNativeReplayFile(filepath.Join(g.config.Home, "m2-mid-submit-gateway-loss-receipt.json"), &proof)
		if err == nil {
			if !g.nativeM2KillMatches(proof, boundary) || !errors.Is(syscall.Kill(proof.Process.PID, 0), syscall.ESRCH) {
				return ErrIdentity
			}
			created, err := createNativeM2Evidence(injectedPath, boundary)
			if err != nil {
				return err
			}
			if !created {
				if readNativeReplayFile(injectedPath, &injected) != nil || injected != boundary {
					return ErrIdentity
				}
				return nil
			}
			return connect.NewError(connect.CodeUnavailable, errors.New("native test-build accepted response lost after owned gateway termination"))
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		select {
		case <-ctx.Done():
			contextErr := ctx.Err()
			if errors.Is(contextErr, context.DeadlineExceeded) {
				deadline := nativeM2DeadlineBoundary{nativeM2Boundary: boundary, Cause: "DEADLINE_EXCEEDED"}
				deadline.Schema = "gul.native-m2-accepted-deadline/v1"
				// Diagnostic publication cannot change an uncertain mutation outcome.
				_, _ = createNativeM2Evidence(filepath.Join(g.config.Home, "m2-accepted-deadline.json"), deadline)
			}
			return contextErr
		case <-ticker.C:
		}
	}
}
