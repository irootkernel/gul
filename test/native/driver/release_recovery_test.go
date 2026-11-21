package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/rootkernel/gul/internal/storage"
)

func recoveryTestSeed(t *testing.T) (recoveryFile, string) {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "gul-recovery-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile("../../../internal/storage/testdata/v12.golden.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "seed.sqlite")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(root, "data")
	if err := os.Mkdir(data, 0700); err != nil {
		t.Fatal(err)
	}
	return recoveryFile{Path: path, SHA256: digestFile(path)}, data
}

func TestReleaseRecoverySeedAdmission(t *testing.T) {
	for _, change := range []string{"valid", "checksum", "schema", "mode", "symlink", "hardlink", "occupied"} {
		t.Run(change, func(t *testing.T) {
			seed, data := recoveryTestSeed(t)
			version := 12
			switch change {
			case "checksum":
				seed.SHA256 = "wrong"
			case "schema":
				version = 13
			case "mode":
				if err := os.Chmod(seed.Path, 0644); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				alias := seed.Path + ".alias"
				if err := os.Symlink(seed.Path, alias); err != nil {
					t.Fatal(err)
				}
				seed.Path = alias
			case "hardlink":
				if err := os.Link(seed.Path, seed.Path+".alias"); err != nil {
					t.Fatal(err)
				}
			case "occupied":
				if err := os.WriteFile(filepath.Join(data, "existing"), []byte("retain"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			err := copyRecoverySeed(seed, version, data)
			if change != "valid" {
				if err == nil {
					t.Fatal("unsafe seed admitted")
				}
				if _, err := os.Stat(filepath.Join(data, "gul.sqlite")); !os.IsNotExist(err) {
					t.Fatal("refused seed wrote database")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if digestFile(filepath.Join(data, "gul.sqlite")) != seed.SHA256 {
				t.Fatal("copy differs")
			}
		})
	}
}

func TestReleaseRecoveryOracleDetectsLostRowsAndMigrationDigest(t *testing.T) {
	for _, mutation := range []string{"DELETE FROM provider_operation_attempts", "UPDATE schema_migrations SET digest='changed' WHERE version=12"} {
		t.Run(mutation, func(t *testing.T) {
			seed, data := recoveryTestSeed(t)
			before, err := captureRecoveryLegacy(seed.Path, 12)
			if err != nil {
				t.Fatal(err)
			}
			if err := copyRecoverySeed(seed, 12, data); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(data, "gul.sqlite")
			original, err := snapshotRecoveryDatabase(seed.Path)
			if err != nil {
				t.Fatal(err)
			}
			copied, err := snapshotRecoveryDatabase(path)
			if err != nil || copied != original {
				t.Fatal("unchanged copy differs", err)
			}
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(mutation); err != nil {
				db.Close()
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if err := checkRecoveryLegacy(path, 12, 12, before); err == nil {
				t.Fatal("legacy loss was accepted")
			}
			changed, err := snapshotRecoveryDatabase(path)
			if err != nil || changed == original {
				t.Fatal("full logical comparison missed mutation", err)
			}
		})
	}
}

func TestReleaseRecoveryOracleChecksBackupsAcrossProjectionRetirement(t *testing.T) {
	seed, data := recoveryTestSeed(t)
	before, err := captureRecoveryLegacy(seed.Path, 12)
	if err != nil {
		t.Fatal(err)
	}
	if err := copyRecoverySeed(seed, 12, data); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(data, "gul.sqlite")
	store, err := storage.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join(data, ".gul-migration-*.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	checked := map[int]bool{}
	for _, image := range append(paths, path) {
		version, err := recoveryDatabaseVersion(image)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkRecoveryLegacy(image, 12, version, before); err != nil {
			t.Fatalf("schema %d: %v", version, err)
		}
		checked[version] = true
	}
	for version := 12; version <= currentGulSchema; version++ {
		if !checked[version] {
			t.Errorf("missing schema %d image", version)
		}
	}
}
