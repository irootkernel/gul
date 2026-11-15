//go:build !native_gate_b || release || !darwin

package gateway

import "testing"

func TestNativeGroupCaptureUnavailableOutsideNativeQualification(t *testing.T) {
	g := New(Config{DevelopmentCandidate: NativeSpecialistCandidate})
	c := &client{}
	g.nativeGroupCapture(c, nil, nil)
	if c.nativeGroup != nil {
		t.Fatal("ordinary/release build armed native Group capture")
	}
}
