package domain

import (
	"slices"
	"strings"
	"testing"
)

func TestToolPinKinds(t *testing.T) {
	sum := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name    string
		tool    ToolID
		pin     ToolPin
		yes, no []string
	}{
		{"exact opaque", ToolGaebokchi, ToolPin{Kind: PinExactVersion, Value: "v0.2.10-dev.a+build"},
			[]string{"0.2.10-dev.a+build", "v0.2.10-dev.a+build"}, []string{"vv0.2.10-dev.a+build", "0.2.10-dev.a", "0.2.10"}},
		{"numeric release order", ToolSanho, ToolPin{Kind: PinVersionRange, Min: "v0.2.10", Max: "0.10.0"},
			[]string{"0.2.10", "0.2.99", "0.9.9"}, []string{"0.2.9", "0.10.0", "0.11.0", "vv0.3.0", "0.03.0", "0.3.0-dev.a", "0.3.0-rc.1", "0.3.0+b", "0.3"}},
		{"no upper bound", ToolSanho, ToolPin{Kind: PinVersionRange, Min: "0.2.10"},
			[]string{"v0.10.0", "99999999999999999999.0.0"}, []string{"0.2.9", "dev"}},
		{"digest", ToolPodway, ToolPin{Kind: PinDigest, Value: "sha256:" + sum},
			[]string{"sha256:" + sum}, []string{sum, "sha256:" + strings.ToUpper(sum)}},
		{"schema", ToolGaori, ToolPin{Kind: PinSchemaRange, Min: "2", Max: "11"},
			[]string{"gaori.runs-list/v2", "gaori.parsers-detect/v10"}, []string{"gaori.runs-list/v1", "gaori.runs-list/v11", "gaori.runs-list/v02", "gaori.runs-list/v2.0", "mulgae.runs-list/v2", "gaori./v2"}},
		{"protocol", ToolHaepari, ToolPin{Kind: PinProtocolRange, Min: "2", Max: "10"},
			[]string{"2", "9"}, []string{"1", "10", "2.0", "-2", "v2", "2e0", "02"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, obs := range tc.yes {
				if !tc.pin.matches(tc.tool, obs) {
					t.Errorf("rejected %q", obs)
				}
			}
			for _, obs := range tc.no {
				if tc.pin.matches(tc.tool, obs) {
					t.Errorf("accepted %q", obs)
				}
			}
		})
	}
	for _, pin := range []ToolPin{
		{Kind: PinVersionRange, Min: "0.2.10-dev", Max: ""},
		{Kind: PinVersionRange, Min: "0.2.10", Max: "0.2.9"},
		{Kind: PinSchemaRange, Min: "2", Max: "2"},
		{Kind: PinProtocolRange, Min: "1.0"},
		{Kind: PinDigest, Value: "not-a-digest"},
	} {
		if pin.valid() {
			t.Errorf("accepted invalid pin %+v", pin)
		}
	}
}

func TestToolDeclarationsAndScope(t *testing.T) {
	root := ToolLocator{Kind: LocatorRoot, Path: "/tmp/fixture"}
	binary := ToolLocator{Kind: LocatorBinary, Path: "/tmp/fixture/tool"}
	sum := ToolPin{Kind: PinDigest, Value: strings.Repeat("a", 64)}
	for _, tc := range []struct {
		reg   ToolRegistration
		alter func(*ToolRegistration)
	}{
		{ToolRegistration{ID: ToolSorage, Locator: root, Pin: sum}, func(r *ToolRegistration) { r.Locator.Path = "/tmp/../root" }},
		{ToolRegistration{ID: ToolSorage, Locator: root, Pin: sum}, func(r *ToolRegistration) { r.Locator.Kind = LocatorSocket }},
		{ToolRegistration{ID: ToolHaeryong, Locator: ToolLocator{Kind: LocatorRoot, Path: root.Path, Profile: "testing"}, Pin: sum}, func(r *ToolRegistration) { r.Locator.Profile = "" }},
		{ToolRegistration{ID: ToolHaepari, Locator: root, Pin: ToolPin{Kind: PinProtocolRange, Min: "2", InstallationID: "installation"}}, func(r *ToolRegistration) { r.WorkspaceIDs = []string{"workspace"} }},
		{ToolRegistration{ID: ToolPodway, Locator: binary, Pin: sum, CLI: &ToolCLI{TargetMode: TargetFlag, TargetFlag: "--worktree", HandshakeArgv: []string{"version", "--json", "--identity"}}}, func(r *ToolRegistration) {
			r.CLI.HandshakeArgv = append(r.CLI.HandshakeArgv, "--worktree=/tmp/example")
		}},
		{ToolRegistration{ID: ToolGaori, Locator: binary, Pin: ToolPin{Kind: PinSchemaRange, Min: "1"}, CLI: &ToolCLI{TargetMode: TargetFlag, TargetFlag: "--repo"}}, func(r *ToolRegistration) { r.CLI.TargetFlag = "--project-root" }},
		{ToolRegistration{ID: ToolMulgae, Locator: binary, Pin: ToolPin{Kind: PinSchemaRange, Min: "1"}, CLI: &ToolCLI{TargetMode: TargetFlag, TargetFlag: "--project-root"}}, func(r *ToolRegistration) { r.Pin = sum }},
		{ToolRegistration{ID: ToolSanho, Locator: binary, Pin: ToolPin{Kind: PinVersionRange, Min: "v0.2.10"}, CLI: &ToolCLI{TargetMode: TargetCWD, Environment: map[string]string{"PATH": "", "SANHO_HOME": "/tmp/sanho", "GIT_OPTIONAL_LOCKS": "0"}}}, func(r *ToolRegistration) { r.CLI.Environment["SANHO_HOME"] = "relative" }},
		{ToolRegistration{ID: ToolSanho, Locator: binary, Pin: ToolPin{Kind: PinVersionRange, Min: "0.2.10"}, CLI: &ToolCLI{TargetMode: TargetCWD, Environment: map[string]string{"PATH": "", "HOME": "", "GIT_OPTIONAL_LOCKS": "0"}}}, func(r *ToolRegistration) { r.Pin.Max = "0.3.0" }},
		{ToolRegistration{ID: ToolGaebokchi, Locator: binary, Pin: ToolPin{Kind: PinExactVersion, Value: "v0.1.0"}, CLI: &ToolCLI{TargetMode: TargetNone, DeadlineMillis: 45000, Environment: map[string]string{"HOME": "", "PATH": "", "TMPDIR": "", "HTTPS_PROXY": "", "NO_PROXY": ""}}}, func(r *ToolRegistration) { r.CLI.DeadlineMillis = 0 }},
	} {
		t.Run(string(tc.reg.ID), func(t *testing.T) {
			if err := tc.reg.Validate(); err != nil {
				t.Fatal(err)
			}
			reg := tc.reg.Clone()
			tc.alter(&reg)
			if err := reg.Validate(); err == nil {
				t.Fatal("invalid declaration accepted")
			}
			reg = tc.reg.Clone()
			reg.ID = ToolDolgorae
			if err := reg.Validate(); err == nil {
				t.Fatal("reserved Dolgorae row accepted")
			}
		})
	}
	if got := (ToolCLI{TargetMode: TargetFlag, TargetFlag: "--repo"}).EffectiveHandshake(); !slices.Equal(got, []string{"version", "--json"}) {
		t.Fatal(got)
	}
}

func TestGaebokchiRequiresEnvironmentAndDefaultHandshake(t *testing.T) {
	reg := ToolRegistration{
		ID:      ToolGaebokchi,
		Locator: ToolLocator{Kind: LocatorBinary, Path: "/tmp/fixture/gaebokchi"},
		Pin:     ToolPin{Kind: PinExactVersion, Value: "v0.1.0"},
		CLI: &ToolCLI{TargetMode: TargetNone, DeadlineMillis: 1000,
			Environment: map[string]string{"HOME": "", "PATH": "", "TMPDIR": ""}},
	}
	for _, key := range []string{"HOME", "PATH", "TMPDIR"} {
		t.Run("missing "+key, func(t *testing.T) {
			missing := reg.Clone()
			delete(missing.CLI.Environment, key)
			if err := missing.Validate(); err == nil {
				t.Fatalf("accepted registration without %s", key)
			}
		})
	}
	reg.CLI.HandshakeArgv = []string{"version", "--json"}
	if err := reg.Validate(); err != nil {
		t.Fatalf("explicit default handshake: %v", err)
	}
	reg.CLI.HandshakeArgv = []string{"version", "--json", "--identity"}
	if err := reg.Validate(); err == nil {
		t.Fatal("accepted non-default handshake")
	}
}

func TestHaepariInstallationMismatchPrecedesProtocol(t *testing.T) {
	r := ToolRegistration{ID: ToolHaepari, Enabled: true, Pin: ToolPin{Kind: PinProtocolRange, Min: "2", Max: "3", InstallationID: "owner"}}
	for _, tc := range []struct {
		obs  ToolObservation
		want ToolHealth
	}{
		{ToolObservation{"garbage", "foreign"}, ToolUnavailable},
		{ToolObservation{"2", "foreign"}, ToolUnavailable},
		{ToolObservation{"3", "owner"}, ToolIncompatible},
		{ToolObservation{"2", "owner"}, ToolCompatible},
	} {
		if got := r.ObservedHealth(tc.obs); got != tc.want {
			t.Errorf("%+v: %s, want %s", tc.obs, got, tc.want)
		}
	}
}

func TestCLITargetKinds(t *testing.T) {
	want := map[ToolID]string{
		ToolPodway: "worktree", ToolSanho: "worktree", ToolGaori: "repo", ToolMulgae: "project", ToolGaebokchi: TargetNone,
	}
	for _, tool := range ToolIDs() {
		if got := (ToolRegistration{ID: tool}).CLITargetKind(); got != want[tool] {
			t.Errorf("%s CLI target kind = %q, want %q", tool, got, want[tool])
		}
	}
}
