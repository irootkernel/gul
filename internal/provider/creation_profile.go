package provider

import (
	"slices"
	"strconv"
	"strings"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
)

// CreationProfileEligible applies the producer's new-creation runtime floor.
// Accepted bindings retain their original recovery and Close authority.
func CreationProfileEligible(p *pb.ProfileProjection) bool {
	if p == nil || len(p.GetBlockers()) != 0 ||
		!slices.Contains(p.GetSupportedExecutionLanes(), pb.ExecutionLane_EXECUTION_LANE_DEDICATED) {
		return false
	}
	switch p.GetCompatibility() {
	case pb.ProfileCompatibility_PROFILE_COMPATIBILITY_COMPATIBLE, pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNVERIFIED:
	default:
		return false
	}
	parts := strings.Split(p.GetRuntimeVersion(), ".")
	if len(parts) != 3 {
		return false
	}
	var version [3]uint64
	for i, part := range parts {
		// Rust's u64 parser permits a single leading plus and leading zeroes.
		value, err := strconv.ParseUint(strings.TrimPrefix(part, "+"), 10, 64)
		if err != nil {
			return false
		}
		version[i] = value
	}
	for i, floor := range [3]uint64{0, 172, 0} {
		if version[i] != floor {
			return version[i] > floor
		}
	}
	return true
}
