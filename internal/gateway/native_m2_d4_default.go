//go:build !native_gate_b || release || !darwin

package gateway

import pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"

func NativeM2D4NowNS() int64 { return 0 }

func (g *Gateway) nativeM2D4NowNS() int64                                     { return 0 }
func (g *Gateway) nativeM2D4StreamOpened(string)                              {}
func (g *Gateway) nativeM2D4StreamClosed(string)                              {}
func (g *Gateway) nativeM2D4StreamEvent(string, *pb.RunEventEnvelope)         {}
func (g *Gateway) nativeM2D4ObserveUnary(string, string, int64, int64, error) {}
func (g *Gateway) nativeM2D4ObserveGetRun(*pb.GetRunRequest, *pb.GetRunResponse, int64, int64, error) {
}
func (g *Gateway) nativeM2D4ObserveTimeline(*pb.ListRunTimelineItemsRequest, *pb.ListRunTimelineItemsResponse, int64, int64, error) {
}
func (g *Gateway) nativeM2D4ObservePendingInteractions(*pb.ListPendingInteractionsRequest, *pb.ListPendingInteractionsResponse, int64, int64, error) {
}
