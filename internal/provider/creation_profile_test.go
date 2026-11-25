package provider

import (
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

func TestCreationProfileRuntimeFloor(t *testing.T) {
	for _, compatibility := range []pb.ProfileCompatibility{
		pb.ProfileCompatibility_PROFILE_COMPATIBILITY_COMPATIBLE,
		pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNVERIFIED,
	} {
		for _, tc := range []struct {
			version string
			want    bool
		}{
			{"0.172.0", true}, {"0.172.1", true}, {"0.173.0", true}, {"1.0.0", true},
			{"+0.0172.+0", true}, {"0.18446744073709551615.0", true},
			{"0.171.99", false}, {"0.169.0", false}, {"", false}, {"0.172", false}, {"0.172.0.1", false},
			{"0.172.0-beta", false}, {" 0.172.0", false}, {"0.172.0 ", false},
			{"0.-172.0", false}, {"0.++172.0", false}, {"0.+.0", false},
			{"0.18446744073709551616.0", false}, {"0.172.18446744073709551616", false},
		} {
			t.Run(compatibility.String()+"/"+tc.version, func(t *testing.T) {
				p := &pb.ProfileProjection{Compatibility: compatibility, RuntimeVersion: proto.String(tc.version),
					SupportedExecutionLanes: []pb.ExecutionLane{pb.ExecutionLane_EXECUTION_LANE_DEDICATED}}
				if got := CreationProfileEligible(p); got != tc.want {
					t.Fatalf("version %q: got %v, want %v", tc.version, got, tc.want)
				}
			})
		}
	}
}

func TestCreationProfileRefusesUnavailableAuthority(t *testing.T) {
	base := &pb.ProfileProjection{Compatibility: pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNVERIFIED,
		RuntimeVersion: proto.String("0.172.0"), SupportedExecutionLanes: []pb.ExecutionLane{pb.ExecutionLane_EXECUTION_LANE_DEDICATED}}
	if CreationProfileEligible(nil) {
		t.Fatal("nil Profile admitted")
	}
	for name, change := range map[string]func(*pb.ProfileProjection){
		"incompatible": func(p *pb.ProfileProjection) {
			p.Compatibility = pb.ProfileCompatibility_PROFILE_COMPATIBILITY_INCOMPATIBLE
		},
		"unavailable": func(p *pb.ProfileProjection) {
			p.Compatibility = pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNAVAILABLE
		},
		"unknown": func(p *pb.ProfileProjection) { p.Compatibility = pb.ProfileCompatibility(999) },
		"unspecified": func(p *pb.ProfileProjection) {
			p.Compatibility = pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNSPECIFIED
		},
		"lane":    func(p *pb.ProfileProjection) { p.SupportedExecutionLanes = nil },
		"blocker": func(p *pb.ProfileProjection) { p.Blockers = []*pb.CapabilityBlocker{{}} },
	} {
		t.Run(name, func(t *testing.T) {
			p := proto.Clone(base).(*pb.ProfileProjection)
			change(p)
			if CreationProfileEligible(p) {
				t.Fatal("unavailable creation Profile admitted")
			}
		})
	}
}
