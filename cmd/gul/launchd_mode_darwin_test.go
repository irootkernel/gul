package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	appconfig "github.com/rootkernel/gul/internal/config"
)

func TestLaunchdPlistDolgoraeModePreservesExplicitExecutable(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, port, logs := commandDefaults(home, releaseBuild)
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	t.Setenv("DOLGORAE_HOME", home)
	t.Setenv("DOLGORAE_SOCKET", filepath.Join(home, "fixture.sock"))
	for _, dir := range []string{data, logs} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"stdout.log", "stderr.log"} {
		if err := os.WriteFile(filepath.Join(logs, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	executable := filepath.Join(home, "dolgorae")
	marker := filepath.Join(home, "spawned")
	t.Setenv("GUL_TEST_LAUNCHD_MARKER", marker)
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n: > \"${GUL_TEST_LAUNCHD_MARKER}\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	off := false
	store, err := appconfig.Open(data, appconfig.Record{Port: port})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(1, func(r *appconfig.Record) error {
		r.DolgoraeEnabled, r.DolgoraeAutoStart = &off, &off
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, explicit := range []bool{false, true} {
		args := []string{"launchd-plist"}
		if explicit {
			args = append(args, "--dolgorae-executable", executable)
		}
		output, err := os.CreateTemp(t.TempDir(), "launchd-output")
		if err != nil {
			t.Fatal(err)
		}
		original := os.Stdout
		os.Stdout = output
		err = runCommand(t.Context(), args, noDesktop)
		os.Stdout = original
		output.Close()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(output.Name())
		if err != nil {
			t.Fatal(err)
		}
		if found := strings.Contains(string(raw), "<string>--dolgorae-executable</string>"); found != explicit {
			t.Fatalf("launchd executable override present=%v, explicit=%v", found, explicit)
		}
		if explicit && !strings.Contains(string(raw), "<string>"+executable+"</string>") {
			t.Fatal("launchd rendering lost the explicit executable")
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("rendering launched the fixture: %v", err)
	}
}
