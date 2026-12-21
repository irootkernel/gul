//go:build unix

package podwayfixture

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	_ "modernc.org/sqlite"
)

const (
	// V0220BinarySHA pins the delivered Podway v0.2.20 XREFS test binary.
	V0220BinarySHA = "sha256:3e4eed85e364b810c5eaefa50cf10fec0ed4919c7637ec2908309735a4451ad5"
)

// OpenV0220 opens an isolated disposable Podway v0.2.20 (XREFS) fixture using
// GUL_E30_PODWAY_BIN. Skips when GUL_E30_PODWAY_BIN is unset.
func OpenV0220(t *testing.T) Fixture {
	t.Helper()
	return open(t, "GUL_E30_PODWAY_BIN", V0220BinarySHA, "v0.2.20", contracts.PodwayV0220Digest, true)
}

// SeedWithContextRefs initializes and seeds a v0.2.20 session with explicit
// --context-ref entries recorded on the session at creation time.
func (f Fixture) SeedWithContextRefs(t *testing.T, worktree, keyPrefix string, refs ...string) Session {
	t.Helper()
	return f.seedWithRefs(t, worktree, keyPrefix, refs)
}

// SeedLegacyStoreGen16 initializes a Podway worktree Store and downgrades its
// SQLite PRAGMA user_version to 16 so Podway v0.2.20 deterministically rejects
// reads with LEGACY_RUNTIME_STATE_UNSUPPORTED (exit 5, target_incompatible).
func (f Fixture) SeedLegacyStoreGen16(t *testing.T, worktree string) {
	t.Helper()
	f.Init(t, worktree)
	dbPath := filepath.Join(worktree, ".podway", "runtime", "state.sqlite3")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open podway sqlite store: %v", err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), "PRAGMA user_version = 16"); err != nil {
		t.Fatalf("downgrade store user_version to 16: %v", err)
	}
}
