//go:build !native_gate_b || release || !darwin

package gateway

import pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"

type nativeGroupState struct{}

// Ordinary and release images never retain Controller references for fixtures.
func (*Gateway) nativeGroupCapture(*client, *pb.StartRunRequest, *pb.StartRunResponse) {}
