package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

func TestM2WaitsForAtomicObserverReceipt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "receipt.json")
	published := make(chan error, 1)
	go func() {
		time.Sleep(50 * time.Millisecond)
		published <- writeM2PrivateReceiptAtomic(path, map[string]string{"run_id": "actual-run"})
	}()
	var got struct {
		Run string `json:"run_id"`
	}
	if err := waitM2PrivateJSON(context.Background(), path, &got, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := <-published; err != nil || got.Run != "actual-run" {
		t.Fatalf("delayed receipt: got=%+v publish=%v", got, err)
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := waitM2PrivateJSON(context.Background(), path, &got, time.Second); err == nil {
		t.Fatal("malformed published receipt was retried or accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitM2PrivateJSON(ctx, path+"-missing", &got, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("missing receipt ignored cancellation: %v", err)
	}
}

func TestM2AcceptedLookupRequiresOriginalRunKeyAndTurn(t *testing.T) {
	pending := m2SubmitBoundary{Run: "actual-run", Key: "original-key"}
	accepted := &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Accepted{Accepted: &pb.AcceptedOperation{Receipt: &pb.OperationReceipt{
		Operation: &pb.OperationRef{
			OperationKind:  pb.OperationKind_OPERATION_KIND_SUBMIT_TURN,
			IdempotencyKey: pending.Key,
			CallerScope:    &pb.CallerScope{Aggregate: &pb.CallerScope_RunId{RunId: pending.Run}},
		},
		ReceiptId: "actual-receipt", AcceptedInputDigest: strings.Repeat("a", 64),
		Subjects: &pb.SubjectIdentities{RunId: proto.String(pending.Run), TurnId: proto.String("actual-turn")},
	}}}}
	if err := validateM2AcceptedLookup(accepted, pending, "actual-turn"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"absent", "key", "run", "turn", "kind", "receipt", "digest"} {
		t.Run(name, func(t *testing.T) {
			bad := proto.Clone(accepted).(*pb.LookupOperationResponse)
			receipt := bad.GetAccepted().Receipt
			switch name {
			case "absent":
				bad.Result = &pb.LookupOperationResponse_Absent{Absent: &pb.AbsentOperation{}}
			case "key":
				receipt.Operation.IdempotencyKey = "new-key"
			case "run":
				receipt.Subjects.RunId = proto.String("other-run")
			case "turn":
				receipt.Subjects.TurnId = proto.String("other-turn")
			case "kind":
				receipt.Operation.OperationKind = pb.OperationKind_OPERATION_KIND_UNSPECIFIED
			case "receipt":
				receipt.ReceiptId = ""
			case "digest":
				receipt.AcceptedInputDigest = ""
			}
			if validateM2AcceptedLookup(bad, pending, "actual-turn") == nil {
				t.Fatal("unrelated or non-accepted result qualified Case 2")
			}
		})
	}
}
