//go:build !native_gate_b || release || !darwin

package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeM2ActorMeterHelpersInertOutsideNativeGateBBuild(t *testing.T) {
	ctx := t.Context()
	missingDB := filepath.Join(t.TempDir(), "missing.sqlite")

	if _, err := ResolveNativeM2PersistedProviderRunID(ctx, missingDB, "session-1"); err == nil {
		t.Fatal("expected ResolveNativeM2PersistedProviderRunID to be disabled")
	}
	if _, err := SeedNativeM2ClosedBenchmarkRows(ctx, missingDB, 1, "/private/tmp", ""); err == nil {
		t.Fatal("expected SeedNativeM2ClosedBenchmarkRows to be disabled")
	}
	if _, err := MeasureNativeM2LocalActorReads(ctx, missingDB, []string{"session-1"}, 1, ""); err == nil {
		t.Fatal("expected MeasureNativeM2LocalActorReads to be disabled")
	}
	if _, err := os.Lstat(missingDB); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("inert helper created %s: %v", missingDB, err)
	}
}
