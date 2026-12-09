package domain

import (
	"encoding/hex"
	"errors"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type ToolID string

const (
	ToolDolgorae  ToolID = "dolgorae"
	ToolSorage    ToolID = "sorage"
	ToolHaeryong  ToolID = "haeryong"
	ToolHaepari   ToolID = "haepari"
	ToolPodway    ToolID = "podway"
	ToolGaori     ToolID = "gaori"
	ToolMulgae    ToolID = "mulgae"
	ToolSanho     ToolID = "sanho"
	ToolGaebokchi ToolID = "gaebokchi"
)

const GaebokchiDefaultDeadlineMillis = 60_000

func ToolIDs() []ToolID {
	return []ToolID{ToolDolgorae, ToolSorage, ToolHaeryong, ToolHaepari, ToolPodway, ToolGaori, ToolMulgae, ToolSanho, ToolGaebokchi}
}

type ToolLocator struct {
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Profile string `json:"profile,omitempty"`
}

const (
	LocatorSocket = "socket"
	LocatorRoot   = "root"
	LocatorBinary = "binary"
)

type ToolPin struct {
	Kind           string `json:"kind"`
	Value          string `json:"value,omitempty"`
	Min            string `json:"min,omitempty"`
	Max            string `json:"max,omitempty"`
	InstallationID string `json:"installation_id,omitempty"`
}

const (
	PinExactVersion  = "exact-version"
	PinVersionRange  = "version-range"
	PinDigest        = "digest"
	PinSchemaRange   = "schema-range"
	PinProtocolRange = "protocol-range"
)

type ToolCLI struct {
	TargetMode     string            `json:"target_mode"`
	TargetFlag     string            `json:"target_flag,omitempty"`
	HandshakeArgv  []string          `json:"handshake_argv,omitempty"`
	Environment    map[string]string `json:"environment,omitempty"`
	DeadlineMillis uint32            `json:"deadline_millis,omitempty"`
}

const (
	TargetNone = "none"
	TargetFlag = "flag"
	TargetCWD  = "cwd"
)

// EffectiveHandshake returns target-independent argv without mutating the declaration.
func (c ToolCLI) EffectiveHandshake() []string {
	if len(c.HandshakeArgv) == 0 {
		return []string{"version", "--json"}
	}
	return slices.Clone(c.HandshakeArgv)
}

type ToolRegistration struct {
	ID           ToolID      `json:"id"`
	Enabled      bool        `json:"enabled"`
	Locator      ToolLocator `json:"locator"`
	Pin          ToolPin     `json:"pin"`
	Remote       bool        `json:"remote"`
	WorkspaceIDs []string    `json:"workspace_ids,omitempty"` // Empty means global.
	CLI          *ToolCLI    `json:"cli,omitempty"`
}

func (r ToolRegistration) Clone() ToolRegistration {
	r.WorkspaceIDs = slices.Clone(r.WorkspaceIDs)
	if r.CLI != nil {
		cli := *r.CLI
		cli.HandshakeArgv = slices.Clone(cli.HandshakeArgv)
		cli.Environment = maps.Clone(cli.Environment)
		r.CLI = &cli
	}
	return r
}

var ErrInvalidTool = errors.New("invalid tool registration")

func validToolPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && !strings.ContainsAny(path, "\x00\r\n")
}

func validIdentity(value string) bool {
	return value != "" && len(value) <= 256 && !strings.ContainsAny(value, "\x00\r\n") && strings.TrimSpace(value) == value
}

var decimal = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)
var schemaID = regexp.MustCompile(`^([a-z0-9-]+)\.[a-z0-9][a-z0-9._-]*/v(0|[1-9][0-9]*)$`)
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func compareDecimal(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

func releaseVersion(s string) []string {
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) != 3 || !decimal.MatchString(parts[0]) || !decimal.MatchString(parts[1]) || !decimal.MatchString(parts[2]) {
		return nil
	}
	return parts
}

func compareRelease(a, b []string) int {
	for i := range a {
		if order := compareDecimal(a[i], b[i]); order != 0 {
			return order
		}
	}
	return 0
}

func (p ToolPin) valid() bool {
	switch p.Kind {
	case PinExactVersion:
		return p.Min == "" && p.Max == "" && validIdentity(p.Value) && strings.TrimPrefix(p.Value, "v") != ""
	case PinDigest:
		sum, err := hex.DecodeString(strings.TrimPrefix(p.Value, "sha256:"))
		return p.Min == "" && p.Max == "" && err == nil && len(sum) == 32
	case PinVersionRange:
		min, max := releaseVersion(p.Min), releaseVersion(p.Max)
		return p.Value == "" && min != nil && (p.Max == "" || max != nil && compareRelease(min, max) < 0)
	case PinSchemaRange, PinProtocolRange:
		return p.Value == "" && decimal.MatchString(p.Min) &&
			(p.Max == "" || decimal.MatchString(p.Max) && compareDecimal(p.Min, p.Max) < 0)
	}
	return false
}

func (p ToolPin) matches(id ToolID, observed string) bool {
	if !p.valid() {
		return false
	}
	switch p.Kind {
	case PinExactVersion:
		return strings.TrimPrefix(p.Value, "v") == strings.TrimPrefix(observed, "v")
	case PinDigest:
		return p.Value == observed
	case PinVersionRange:
		got := releaseVersion(observed)
		return got != nil && compareRelease(got, releaseVersion(p.Min)) >= 0 &&
			(p.Max == "" || compareRelease(got, releaseVersion(p.Max)) < 0)
	case PinSchemaRange:
		matches := schemaID.FindStringSubmatch(observed)
		if matches == nil || matches[1] != string(id) {
			return false
		}
		observed = matches[2]
	}
	return decimal.MatchString(observed) && compareDecimal(observed, p.Min) >= 0 &&
		(p.Max == "" || compareDecimal(observed, p.Max) < 0)
}

func (c *ToolCLI) valid(mode, flag string) bool {
	if c == nil || c.TargetMode != mode || c.TargetFlag != flag {
		return false
	}
	for _, arg := range c.HandshakeArgv {
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "-C", "--repo", "--worktree", "--project-root":
			return false
		}
		if !validIdentity(arg) {
			return false
		}
	}
	for key, value := range c.Environment {
		if !envName.MatchString(key) || strings.ContainsAny(value, "\x00\r\n") || slices.Contains(HaepariCarrierEnvironment, key) {
			return false
		}
	}
	return true
}

// CLITargetKind is the Interface Set target declared by a CLI tool.
func (r ToolRegistration) CLITargetKind() string {
	switch r.ID {
	case ToolPodway, ToolSanho:
		return "worktree"
	case ToolGaori:
		return "repo"
	case ToolMulgae:
		return "project"
	case ToolGaebokchi:
		return TargetNone
	default:
		return ""
	}
}

func (r ToolRegistration) Validate() error {
	if !validToolPath(r.Locator.Path) || !r.Pin.valid() ||
		(r.ID != ToolHaeryong && r.Locator.Profile != "") ||
		(r.ID != ToolHaepari && r.Pin.InstallationID != "") {
		return ErrInvalidTool
	}
	seen := make(map[string]bool, len(r.WorkspaceIDs))
	for _, id := range r.WorkspaceIDs {
		if !validIdentity(id) || seen[id] {
			return ErrInvalidTool
		}
		seen[id] = true
	}
	var valid bool
	switch r.ID {
	case ToolSorage:
		valid = r.Locator.Kind == LocatorRoot && r.Pin.Kind == PinDigest && r.CLI == nil
	case ToolHaeryong:
		profile := r.Locator.Profile
		valid = r.Locator.Kind == LocatorRoot && validIdentity(profile) && profile != "." && profile != ".." &&
			!strings.ContainsAny(profile, "/\\") && r.Pin.Kind == PinDigest && r.CLI == nil
	case ToolHaepari:
		valid = r.Locator.Kind == LocatorRoot && validIdentity(r.Pin.InstallationID) &&
			r.Pin.Kind == PinProtocolRange && r.CLI == nil && len(r.WorkspaceIDs) == 0
	case ToolPodway:
		valid = r.Locator.Kind == LocatorBinary && r.Pin.Kind == PinDigest && r.CLI.valid(TargetFlag, "--worktree") &&
			slices.Equal(r.CLI.HandshakeArgv, []string{"version", "--json", "--identity"})
	case ToolGaori:
		valid = r.Locator.Kind == LocatorBinary && r.Pin.Kind == PinSchemaRange && r.CLI.valid(TargetFlag, "--repo")
	case ToolMulgae:
		valid = r.Locator.Kind == LocatorBinary && r.Pin.Kind == PinSchemaRange && r.CLI.valid(TargetFlag, "--project-root")
	case ToolSanho:
		validTarget := r.CLI.valid(TargetFlag, "-C") || r.CLI.valid(TargetCWD, "")
		valid = r.Locator.Kind == LocatorBinary && r.Pin.Kind == PinVersionRange &&
			strings.TrimPrefix(r.Pin.Min, "v") == "0.2.10" && r.Pin.Max == "" &&
			validTarget && validSanhoEnvironment(r.CLI.Environment)
	case ToolGaebokchi:
		validPin := r.Pin.Kind == PinSchemaRange || r.Pin.Kind == PinExactVersion
		valid = r.Locator.Kind == LocatorBinary && validPin &&
			r.CLI.valid(TargetNone, "") && r.CLI.DeadlineMillis > 0 && len(r.WorkspaceIDs) == 0 &&
			validGaebokchiEnvironment(r.CLI.Environment) &&
			slices.Equal(r.CLI.EffectiveHandshake(), []string{"version", "--json"})
	}
	if !valid {
		return ErrInvalidTool
	}
	return nil
}

func validSanhoEnvironment(env map[string]string) bool {
	_, pathDeclared := env["PATH"]
	_, homeDeclared := env["HOME"]
	sanhoHome, sanhoDeclared := env["SANHO_HOME"]
	return pathDeclared && env["GIT_OPTIONAL_LOCKS"] == "0" &&
		(sanhoDeclared && validToolPath(sanhoHome) || !sanhoDeclared && homeDeclared)
}

func validGaebokchiEnvironment(env map[string]string) bool {
	_, homeDeclared := env["HOME"]
	_, pathDeclared := env["PATH"]
	_, tempDeclared := env["TMPDIR"]
	return homeDeclared && pathDeclared && tempDeclared
}

type ToolHealth string

const (
	ToolUnregistered       ToolHealth = "unregistered"
	ToolRegistered         ToolHealth = "registered"
	ToolCompatible         ToolHealth = "compatible"
	ToolIncompatible       ToolHealth = "incompatible"
	ToolTargetIncompatible ToolHealth = "target_incompatible"
	ToolBusy               ToolHealth = "busy"
	ToolAbsent             ToolHealth = "absent"
	ToolStopped            ToolHealth = "stopped"
	ToolUnavailable        ToolHealth = "unavailable"
)

type ToolObservation struct {
	Identity       string
	InstallationID string
}

func (r ToolRegistration) ObservedHealth(observed ToolObservation) ToolHealth {
	if !r.Enabled || r.ID == ToolHaepari && observed.InstallationID != r.Pin.InstallationID {
		return ToolUnavailable
	}
	if r.Pin.matches(r.ID, observed.Identity) {
		return ToolCompatible
	}
	return ToolIncompatible
}
