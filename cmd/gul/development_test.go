package main

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/deployment"
	"github.com/rootkernel/gul/internal/host"
)

func TestDevelopmentDefaultsAndReleaseBoundary(t *testing.T) {
	home := t.TempDir()
	data, port, logs := commandDefaults(home, false)
	if data != filepath.Join(home, "Library", "Application Support", "Gul-dev") || port != 17424 || logs != filepath.Join(home, "Library", "Logs", "Gul-dev") {
		t.Fatal("development defaults overlap production")
	}
	production, productionPort, productionLogs := commandDefaults(home, true)
	if production != filepath.Join(home, "Library", "Application Support", "Gul") || productionPort != host.DefaultPort || productionLogs != filepath.Join(home, "Library", "Logs", "Gul") {
		t.Fatal("release defaults changed")
	}
	if err := guardDevelopment(home, production, productionPort, true); err != nil {
		t.Fatal(err)
	}
	if err := guardDevelopment(home, data, port, false); err != nil {
		t.Fatal(err)
	}
}

func TestLaunchdCommandUsesBuildSelectedDefaultsWithoutCreatingOwner(t *testing.T) {
	commandConfig(t)
	home := os.Getenv("HOME")
	data, _, logs := commandDefaults(home, releaseBuild)
	if err := os.MkdirAll(logs, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"stdout.log", "stderr.log"} {
		if err := os.WriteFile(filepath.Join(logs, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write, err := os.CreateTemp(t.TempDir(), "launchd-stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer write.Close()
	original := os.Stdout
	defer func() { os.Stdout = original }()
	os.Stdout = write
	err = runCommand(t.Context(), []string{"launchd-plist"}, noDesktop)
	os.Stdout = original
	write.Close()
	if err != nil {
		t.Fatal(err)
	}
	plist, err := os.ReadFile(write.Name())
	if err != nil {
		t.Fatal(err)
	}
	decoder := xml.NewDecoder(strings.NewReader(string(plist)))
	var values []string
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local == "string" {
			var value string
			if err := decoder.DecodeElement(&value, &start); err != nil {
				t.Fatal(err)
			}
			values = append(values, value)
		}
	}
	label := deployment.LaunchdLabel
	if !releaseBuild {
		label += ".dev"
	}
	for _, want := range []string{label, "serve", data, filepath.Join(logs, "stdout.log"), filepath.Join(logs, "stderr.log")} {
		found := false
		for _, got := range values {
			found = found || got == want
		}
		if !found {
			t.Fatalf("rendered agent lost build-selected value %q", want)
		}
	}
	if strings.Contains(string(plist), "<string>--port</string>") {
		t.Fatal("render-only command turned a saved or build default into an explicit port override")
	}
	if _, err := os.Lstat(data); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("render-only command created owner data", err)
	}
}

func TestDevelopmentCommandsRefuseProductionBeforeTouchingOwner(t *testing.T) {
	if releaseBuild {
		t.Skip("non-release command guard")
	}
	c := commandConfig(t)
	production := filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "Gul")
	if err := os.MkdirAll(production, 0700); err != nil {
		t.Fatal(err)
	}
	c.DataDirectory = production
	owner := host.New(c)
	if err := owner.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	before, err := os.ReadFile(filepath.Join(production, "core.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"", "serve", "diagnose", "launchd-plist"} {
		args := []string{"--data-directory", production, "--port", "17424", "--dolgorae-executable", c.DolgoraeExecutable}
		if mode != "" {
			args = append([]string{mode}, args...)
		}
		if err := runCommand(t.Context(), args, noDesktop); !errors.Is(err, errDevelopmentState) {
			t.Fatalf("%s: %v", mode, err)
		}
		if _, err := host.Verify(t.Context(), production); err != nil {
			t.Fatalf("guard stopped production owner: %v", err)
		}
		after, err := os.ReadFile(filepath.Join(production, "core.json"))
		if err != nil || string(after) != string(before) {
			t.Fatal("guard changed production owner")
		}
	}
	if _, err := os.Stat(filepath.Join(production, "logs")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("guard created production logs")
	}
}

func TestDevelopmentGuardRejectsAliasesDescendantsAndProductionPort(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	production := filepath.Join(home, "Library", "Application Support", "Gul")
	if err := os.MkdirAll(production, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(home, "alias")
	if err := os.Symlink(production, alias); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{production, production + "/new", alias, alias + "/new", filepath.Join(filepath.Dir(production), "gUL"), "relative"} {
		if err := guardDevelopment(home, data, 17424, false); !errors.Is(err, errDevelopmentState) {
			t.Fatalf("unsafe directory admitted: %v", err)
		}
	}
	for _, port := range []int{host.DefaultPort, 0, -1, 65536} {
		if err := guardDevelopment(home, filepath.Join(home, "scratch"), port, false); !errors.Is(err, errDevelopmentState) {
			t.Fatalf("unsafe port %d admitted", port)
		}
	}
	if _, err := os.Stat(production + "/new"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("guard created state")
	}
}
