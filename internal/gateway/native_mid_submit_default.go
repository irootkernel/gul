//go:build !native_gate_b || release || !darwin

package gateway

import (
	"context"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
)

func (*Gateway) nativeM2BeforeSend(*pb.SubmitTurnRequest) error { return nil }
func (*Gateway) nativeM2AfterAccepted(context.Context, *pb.SubmitTurnRequest, *pb.SubmitTurnAccepted) error {
	return nil
}
