package domain

import (
	"strings"
	"testing"
)

const (
	mulgaeTestRun     = "r_0190f000-0000-7000-8000-00000000000a"
	mulgaeTestSession = "s_0190f000-0000-7000-9000-00000000000b"
)

func TestMulgaeIdentifiers(t *testing.T) {
	digest := "sha256:" + strings.Repeat("ab", 32)
	for _, tc := range []struct {
		name  string
		check func(string) bool
		good  []string
		bad   []string
	}{
		{"run", MulgaeRunID, []string{mulgaeTestRun},
			[]string{"", "r1", mulgaeTestSession, "r_00000000-0000-7000-8000-000000000000", "r_0190F000-0000-7000-8000-00000000000a",
				"r_0190f000-0000-4000-8000-00000000000a", "r_0190f000-0000-7000-c000-00000000000a", mulgaeTestRun + "\n"}},
		{"session", MulgaeSessionID, []string{mulgaeTestSession}, []string{"s1", mulgaeTestRun, "s_" + strings.Repeat("0", 36)}},
		{"digest", MulgaeDigest, []string{digest}, []string{"sha256:" + strings.Repeat("0", 64), strings.Repeat("ab", 32), "sha256:" + strings.Repeat("AB", 32), digest + "0"}},
		{"finding", MulgaeFindingID, []string{"F001", "F" + strings.Repeat("9", 63)}, []string{"F01", "f001", "F" + strings.Repeat("9", 64), "F00a"}},
		{"role", MulgaeRole, []string{"logic", "security", "maintainability", "product", "documentation", "testing", "artist"}, []string{"", "Logic", "reviewer"}},
		{"requirement", MulgaeRequirementID, []string{"R1", "req_a-b", "A" + strings.Repeat("b", 63)}, []string{"", "1R", "A" + strings.Repeat("b", 64), "r/1"}},
		{"severity", MulgaeSeverity, []string{"low", "medium", "high", "critical", "blocker"}, []string{"", "info", "LOW"}},
	} {
		for _, value := range tc.good {
			if !tc.check(value) {
				t.Errorf("%s: %q rejected", tc.name, value)
			}
		}
		for _, value := range tc.bad {
			if tc.check(value) {
				t.Errorf("%s: %q accepted", tc.name, value)
			}
		}
	}
}

func TestMulgaeHolder(t *testing.T) {
	session, run, ok := MulgaeHolder("mulgae:" + mulgaeTestSession + ":" + mulgaeTestRun)
	if !ok || session != mulgaeTestSession || run != mulgaeTestRun {
		t.Fatalf("holder = %q %q %v", session, run, ok)
	}
	for _, text := range []string{"mulgae:s1:r1", "mulgae:" + mulgaeTestRun + ":" + mulgaeTestSession,
		"gul:" + mulgaeTestSession + ":" + mulgaeTestRun, "mulgae:" + mulgaeTestSession + ":" + mulgaeTestRun + ":x", "mulgae:" + mulgaeTestSession} {
		if _, _, ok := MulgaeHolder(text); ok {
			t.Errorf("holder %q attributed", text)
		}
	}
}

func TestMulgaeSaveValid(t *testing.T) {
	reg := ToolRegistration{ID: ToolMulgae, Enabled: true, Locator: ToolLocator{Kind: LocatorBinary, Path: "/opt/mulgae"},
		Pin: ToolPin{Kind: PinSchemaRange, Min: "1"},
		CLI: &ToolCLI{TargetMode: TargetFlag, TargetFlag: "--project-root", Environment: map[string]string{"PATH": "", "HAEPARI_HOME": "/tmp/h"}}}
	if reg.Validate() != nil || !MulgaeSaveValid(reg) {
		t.Fatal("declared PATH with the default probe must save")
	}
	explicit := reg.Clone()
	explicit.CLI.HandshakeArgv = []string{"version", "--json"}
	if !MulgaeSaveValid(explicit) {
		t.Fatal("explicit version --json must save")
	}
	for name, change := range map[string]func(*ToolRegistration){
		"PATH-less":  func(r *ToolRegistration) { delete(r.CLI.Environment, "PATH") },
		"contract":   func(r *ToolRegistration) { r.CLI.HandshakeArgv = []string{"version", "--contract", "--json"} },
		"read probe": func(r *ToolRegistration) { r.CLI.HandshakeArgv = []string{"version", "--json", "--read-schemas"} },
		"no CLI":     func(r *ToolRegistration) { r.CLI = nil },
		"other tool": func(r *ToolRegistration) { r.ID = ToolGaori },
	} {
		bad := reg.Clone()
		change(&bad)
		if MulgaeSaveValid(bad) {
			t.Errorf("%s: accepted", name)
		}
		// Validate is unchanged, so a stored legacy row still loads.
		if name == "PATH-less" || name == "contract" {
			if err := bad.Validate(); err != nil {
				t.Errorf("%s: Validate = %v, want nil", name, err)
			}
		}
	}
}
