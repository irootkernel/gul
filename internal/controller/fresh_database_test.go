package controller

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFreshDatabaseRefusesRetainedCarriersWithoutChangingThem(t *testing.T) {
	home := t.TempDir()
	database := filepath.Join(t.TempDir(), "gul.sqlite")
	if err := RefuseFreshDatabase(database, home); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, ".dolgorae", "controller-carriers", "gul")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "fixture-marker")
	if err := os.WriteFile(marker, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RefuseFreshDatabase(database, home); err == nil {
		t.Fatal("missing database accepted")
	}
	if _, err := os.Stat(database); !os.IsNotExist(err) {
		t.Fatal("guard created database", err)
	}
	if err := os.WriteFile(database, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := RefuseFreshDatabase(database, home); err == nil {
		t.Fatal("empty database accepted")
	}
	if err := os.WriteFile(database, []byte("existing; storage separately verifies schema"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RefuseFreshDatabase(database, home); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "unchanged" {
		t.Fatal("carrier changed", err)
	}
}
