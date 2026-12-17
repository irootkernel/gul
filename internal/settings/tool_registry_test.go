package settings

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
)

func TestToolRegistryMetadataOnlyAndFailureIsolation(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := config.Open(root, config.Record{Port: 17423})
	if err != nil {
		t.Fatal(err)
	}
	s := Service{Store: store}
	binary := filepath.Join(root, "gaori")
	marker := filepath.Join(root, "executed")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	gaori := domain.ToolRegistration{
		ID: domain.ToolGaori, Enabled: true, Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin: domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1", Max: "3"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--repo"},
	}
	pin := domain.ToolPin{Kind: domain.PinDigest, Value: strings.Repeat("b", 64)}
	// A short /tmp root keeps <physical root>/run/daemon.sock within 103 bytes.
	sorageRoot, err := os.MkdirTemp("/tmp", "gul-e29-registry-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sorageRoot) })
	sorage := domain.ToolRegistration{ID: domain.ToolSorage, Enabled: true, Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: sorageRoot}, Pin: pin}
	// A short /tmp root keeps <physical root>/control.sock within 103 bytes.
	haepariRoot, err := os.MkdirTemp("/tmp", "gul-e26-registry-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(haepariRoot) })
	haepari := domain.ToolRegistration{
		ID: domain.ToolHaepari, Enabled: true, Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: haepariRoot},
		Pin: domain.ToolPin{Kind: domain.PinProtocolRange, Min: "2", InstallationID: "fixture"},
	}
	profile, err := os.MkdirTemp("/tmp", "gul-e21-registry-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(profile) })
	haeryong := domain.ToolRegistration{ID: domain.ToolHaeryong, Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: profile, Profile: "fixture"}, Pin: pin}
	sanho := domain.ToolRegistration{ID: domain.ToolSanho, Enabled: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinVersionRange, Min: "v0.2.10"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetCWD, Environment: map[string]string{
			"PATH": "relative:.", "HOME": "", "GIT_OPTIONAL_LOCKS": "0",
		}},
	}
	for i, reg := range []domain.ToolRegistration{gaori, sorage, haepari, haeryong, sanho} {
		if err := s.SaveTool(t.Context(), uint64(i+1), reg, "owner", nil); err != nil {
			t.Fatal(err)
		}
		if reg.ID == domain.ToolSorage {
			physical, err := filepath.EvalSymlinks(sorageRoot)
			saved, getErr := store.Get()
			if err != nil || getErr != nil || saved.Tools[domain.ToolSorage].Locator.Path != physical || physical == sorageRoot {
				t.Fatalf("persisted Sorage root %q, want %q: %v %v", saved.Tools[domain.ToolSorage].Locator.Path, physical, err, getErr)
			}
			if err := os.RemoveAll(sorageRoot); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if reg.ID != domain.ToolHaepari {
			continue
		}
		// The physical root is persisted; removing it later reports absent.
		physical, err := filepath.EvalSymlinks(haepariRoot)
		saved, getErr := store.Get()
		if err != nil || getErr != nil || saved.Tools[domain.ToolHaepari].Locator.Path != physical || physical == haepariRoot {
			t.Fatalf("persisted Haepari root %q, want %q: %v %v", saved.Tools[domain.ToolHaepari].Locator.Path, physical, err, getErr)
		}
		if err := os.RemoveAll(haepariRoot); err != nil {
			t.Fatal(err)
		}
	}
	builtIn := BuiltInDolgoraeRow(filepath.Join(root, "provider.sock"), "v2", pin.Value, domain.ToolStopped, true)
	revision, rows, err := s.ListTools(builtIn, false)
	if err != nil || revision != 6 {
		t.Fatal(revision, err)
	}
	want := map[domain.ToolID]domain.ToolHealth{
		domain.ToolDolgorae: domain.ToolStopped, domain.ToolSorage: domain.ToolAbsent,
		domain.ToolGaori: domain.ToolRegistered, domain.ToolHaepari: domain.ToolAbsent, domain.ToolHaeryong: domain.ToolUnavailable,
		domain.ToolSanho: domain.ToolRegistered,
	}
	for _, row := range rows {
		expected := want[row.ID]
		if expected == "" {
			expected = domain.ToolUnregistered
		}
		if row.Health != expected {
			t.Errorf("%s: %s, want %s", row.ID, row.Health, expected)
		}
	}
	if len(rows) != len(domain.ToolIDs()) || !rows[0].BuiltIn {
		t.Fatalf("inventory: %+v", rows)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("registry executed the fixture binary", err)
	}
	if got := toolHealth(gaori, os.Stat, &domain.ToolObservation{Identity: "gaori.runs-list/v2"}); got != domain.ToolCompatible {
		t.Fatal(got)
	}
	if got := toolHealth(gaori, os.Stat, &domain.ToolObservation{Identity: "gaori.runs-list/v3"}); got != domain.ToolIncompatible {
		t.Fatal(got)
	}
	for _, statErr := range []error{fs.ErrPermission, errors.New("I/O")} {
		stat := func(string) (fs.FileInfo, error) { return nil, statErr }
		if got := toolHealth(gaori, stat, nil); got != domain.ToolUnavailable {
			t.Fatal(got)
		}
	}
}

func TestSaveMulgaeRequiresPathAndVersionProbe(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := config.Open(root, config.Record{Port: 17423})
	if err != nil {
		t.Fatal(err)
	}
	s := Service{Store: store}
	reg := domain.ToolRegistration{ID: domain.ToolMulgae, Enabled: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: filepath.Join(root, "mulgae")},
		Pin:     domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1", Max: "2"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--project-root",
			Environment: map[string]string{"PATH": "", "HAEPARI_HOME": filepath.Join(root, "haepari")}}}
	for name, change := range map[string]func(*domain.ToolRegistration){
		"PATH-less":        func(r *domain.ToolRegistration) { delete(r.CLI.Environment, "PATH") },
		"--contract probe": func(r *domain.ToolRegistration) { r.CLI.HandshakeArgv = []string{"version", "--contract", "--json"} },
		"carrier":          func(r *domain.ToolRegistration) { r.CLI.Environment["HAEPARI_LOCK_GRANT"] = "" },
	} {
		bad := reg.Clone()
		change(&bad)
		if err := s.SaveTool(t.Context(), 1, bad, "owner", nil); !errors.Is(err, config.ErrInvalid) {
			t.Fatalf("%s: SaveTool = %v, want ErrInvalid", name, err)
		}
	}
	if rec, err := store.Get(); err != nil || rec.Revision != 1 || len(rec.Tools) != 0 {
		t.Fatalf("refused saves changed the store: %+v, %v", rec, err)
	}
	if err := s.SaveTool(t.Context(), 1, reg, "owner", nil); err != nil {
		t.Fatalf("declared PATH with the version --json probe: %v", err)
	}
}
