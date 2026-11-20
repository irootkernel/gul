package main

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	appconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/gateway"
	"github.com/rootkernel/gul/internal/host"
)

func TestCandidateIsolationProtectsBothHomesAndBuildDefaults(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "fixture-home")
	production := filepath.Join(home, "Library", "Application Support", "Gul")
	if err := os.MkdirAll(production, 0700); err != nil {
		t.Fatal(err)
	}
	defaultData, _, _ := commandDefaults(home, releaseBuild)
	if err := os.MkdirAll(defaultData, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "production-alias")
	defaultAlias := filepath.Join(root, "default-alias")
	if err := os.Symlink(production, alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(defaultData, defaultAlias); err != nil {
		t.Fatal(err)
	}
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	actualHome, err := filepath.EvalSymlinks(account.HomeDir)
	if err != nil {
		t.Fatal(err)
	}
	actualProduction := filepath.Join(actualHome, "Library", "Application Support", "Gul")
	for _, data := range []string{
		production, filepath.Join(production, "new-child"),
		alias, filepath.Join(alias, "new-child"), strings.ToUpper(production),
		defaultData, filepath.Join(defaultData, "new-child"), defaultAlias,
		actualProduction, filepath.Join(actualProduction, "gul-e16-t16-not-created"),
		"relative", filepath.Join(root, "unused") + "/../data",
	} {
		if err := guardCandidateIsolation(gateway.FixedH3Candidate, home, data, defaultData, 17424); !errors.Is(err, gateway.ErrIdentity) {
			t.Fatalf("unsafe candidate data admitted: %q %v", data, err)
		}
	}
	safe := filepath.Join(root, "isolated-data")
	for _, port := range []int{-1, 0, host.DefaultPort, 65536} {
		if err := guardCandidateIsolation(gateway.FixedH3Candidate, home, safe, defaultData, port); !errors.Is(err, gateway.ErrIdentity) {
			t.Fatalf("unsafe candidate port admitted: %d %v", port, err)
		}
	}
	if err := guardCandidateIsolation(gateway.FixedH3Candidate, home, safe, defaultData, 17424); err != nil {
		t.Fatal("explicit isolated candidate refused", err)
	}
	if _, err := os.Lstat(safe); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("guard created selected data")
	}
	// Default production delivery keeps its separate existing admission policy.
	if err := guardCandidateIsolation("", home, actualProduction, defaultData, host.DefaultPort); err != nil {
		t.Fatal("candidate guard changed no-selector production delivery", err)
	}
}

func TestCandidateCommandRefusesSavedTailnetWithoutOwnerEffects(t *testing.T) {
	for _, input := range []struct{ mode, selection string }{
		{"serve", gateway.FixedH3Candidate},
		{"desktop", gateway.Codex169Candidate},
	} {
		t.Run(input.mode, func(t *testing.T) {
			candidateSavedTailnetRefusal(t, input.mode, input.selection)
		})
	}
}

func candidateSavedTailnetRefusal(t *testing.T, mode, selection string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, data, providerHome := filepath.Join(root, "home"), filepath.Join(root, "data"), filepath.Join(root, "provider")
	for _, dir := range []string{home, data, providerHome} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	saved := appconfig.Record{Schema: appconfig.Schema, Revision: 1, Port: 17424, TailnetHost: "node.ts.net:443"}
	if _, err := appconfig.Open(data, saved); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(data, "config.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	entriesBefore, err := os.ReadDir(data)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{
		"--data-directory", data, "--port", "17424",
		"--dolgorae-executable", "/image", "--development-provider-candidate", selection,
		"--provider-home", providerHome,
	}
	if mode == "serve" {
		args = append([]string{"serve"}, args...)
	}
	err = runCommand(t.Context(), args, noDesktop)
	if !errors.Is(err, gateway.ErrIdentity) {
		t.Fatal("saved tailnet bypassed post-settings guard", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatal("refusal changed saved configuration", err)
	}
	entriesAfter, err := os.ReadDir(data)
	if err != nil || len(entriesAfter) != len(entriesBefore) {
		t.Fatal("refusal created owner, database or logs", err)
	}
	for i := range entriesBefore {
		if entriesBefore[i].Name() != entriesAfter[i].Name() {
			t.Fatal("refusal changed owned data entries")
		}
	}
	entries, err := os.ReadDir(providerHome)
	if err != nil || len(entries) != 0 {
		t.Fatal("refusal started provider preparation", err)
	}

	loaded, err := appconfig.Load(data)
	if err != nil {
		t.Fatal(err)
	}
	loaded.Port = host.DefaultPort
	initial := appconfig.Record{Port: 17424, DolgoraeExecutable: "/image"}
	effective := appconfig.Effective(loaded, initial, map[string]bool{"port": true, "tailnet-host": true, "dolgorae-executable": true})
	defaultData, _, _ := commandDefaults(home, releaseBuild)
	if err := guardCandidateCommand(mode, releaseBuild, selection, providerHome, effective.DolgoraeExecutable, data, defaultData, effective.TailnetHost); err != nil {
		t.Fatal("safe explicit settings overrides refused", err)
	}
	if err := guardCandidateIsolation(selection, home, data, defaultData, effective.Port); err != nil {
		t.Fatal("safe explicit port override refused", err)
	}
}
