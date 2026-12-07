// Package checks supplies non-normative consumer fixtures for the Gaori I4
// contract, using the OBSRV-006 handshake as the default.
package checks

import (
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const Version = "v0.2.0"

//go:embed testdata/obsrv006-version.json
var OBSRV006Handshake string

type Config struct {
	Handshake contracts.Handshake `json:"handshake"`
	Targets   map[string]Checkout `json:"targets"`
}

type Checkout struct {
	Revision      string                     `json:"revision"`
	Empty         bool                       `json:"empty,omitempty"`
	InvalidConfig bool                       `json:"invalid_config,omitempty"`
	Responses     map[string]json.RawMessage `json:"responses,omitempty"`
	NextPage      json.RawMessage            `json:"next_page,omitempty"`
	Cursor        string                     `json:"cursor,omitempty"`
}

type Call struct {
	Dir  string   `json:"dir"`
	Argv []string `json:"argv"`
}

func Handshake() contracts.Handshake {
	var out contracts.Handshake
	if err := json.Unmarshal([]byte(OBSRV006Handshake), &out); err != nil {
		panic(err)
	}
	return out
}

func Registration(binary, isolatedHome string) domain.ToolRegistration {
	return domain.ToolRegistration{ID: domain.ToolGaori, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1", Max: "2"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--repo",
			Environment: map[string]string{"HOME": isolatedHome, "XDG_CONFIG_HOME": isolatedHome, "XDG_DATA_HOME": isolatedHome, "XDG_CACHE_HOME": isolatedHome}},
	}
}

// Build compiles the standalone producer using the caller's test toolchain.
func Build(t testing.TB, dir string) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	binary := filepath.Join(dir, "gaori-fixture")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./cmd/gaori-fixture")
	cmd.Dir = filepath.Dir(file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build Gaori fixture: %v: %s", err, out)
	}
	return binary
}

func Write(t testing.TB, binary string, state Config) {
	t.Helper()
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary+".new", raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(binary+".new", binary+".json"); err != nil {
		t.Fatal(err)
	}
}

func Calls(t testing.TB, binary string) []Call {
	t.Helper()
	file, err := os.Open(binary + ".calls")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var calls []Call
	dec := json.NewDecoder(file)
	for dec.More() {
		var call Call
		if err := dec.Decode(&call); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, call)
	}
	return calls
}
