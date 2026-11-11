//go:build !native_gate_b || release || !darwin

package gateway

import pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"

// Normal and release images never inject native harness transport faults.
func (g *Gateway) nativeReplayBeforeSend(*pb.SubmitTurnRequest) error             { return nil }
func (g *Gateway) nativeTimelineBeforeRead(*pb.ListRunTimelineItemsRequest) error { return nil }
func (g *Gateway) nativeReplayObserveLookup(*pb.LookupOperationRequest, *pb.LookupOperationResponse) error {
	return nil
}
