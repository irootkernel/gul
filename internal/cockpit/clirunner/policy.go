package clirunner

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

var (
	ErrTarget  = errors.New("invalid CLI target")
	ErrRead    = errors.New("unregistered CLI read or parameters")
	ErrPurpose = errors.New("CLI read requires an explicit user request")
	ErrRemote  = errors.New("CLI read is unavailable remotely")
)

// Target is a Workspace attachment and physical root already resolved by Gul.
type Target struct {
	WorkspaceID string
	Root        string
}

type Purpose uint8

const (
	PurposeUserRequest Purpose = iota + 1
	PurposePoll
	PurposePrefetch
	PurposeTerminal // A one-shot Mulgae read after a known terminal transition.
)

type Request struct {
	ReadID  string // The registered command name. The Gaebokchi snapshot uses "".
	Params  ReadParams
	Target  Target
	Remote  bool
	Purpose Purpose
}

// ReadParams holds non-path selectors. Each read accepts only its own fields.
type ReadParams struct {
	Limit, ElapsedMillis, Offset                     int
	Cursor, SessionID, ExecutionID, DefinitionDigest string
	RunID, CommandID, FindingID, ItemID, Role        string
	Attempt                                          *PodwayAttempt
	Archived, IncludeRunning, Refresh                bool
}

// PodwayAttempt is the closed native scoped-attempt selector.
type PodwayAttempt struct {
	BaseDigest, Node, AttemptID   string
	GroupExecutionID, GroupDigest string
}

type rootID struct {
	device uint64
	inode  uint64
}

func validatedRegistration(reg domain.ToolRegistration, lookupEnv func(string) (string, bool)) (domain.ToolRegistration, []string, error) {
	reg = reg.Clone()
	if reg.CLI == nil || !reg.Enabled {
		return domain.ToolRegistration{}, nil, domain.ErrInvalidTool
	}
	argv := reg.CLI.EffectiveHandshake()
	if !allowedHandshake(reg.ID, argv) {
		return domain.ToolRegistration{}, nil, domain.ErrInvalidTool
	}
	if value, declared := reg.CLI.Environment["SANHO_HOME"]; reg.ID == domain.ToolSanho && declared && value == "" {
		resolved, present := lookupEnv("SANHO_HOME")
		if !present || !filepath.IsAbs(resolved) {
			return domain.ToolRegistration{}, nil, domain.ErrInvalidTool
		}
		reg.CLI.Environment["SANHO_HOME"] = resolved
	}
	validation := reg
	if reg.ID == domain.ToolGaebokchi && argv[1] == "--contract" {
		// The registry validator knows the default probe. Use it to check the
		// remaining registration fields after checking the alternate probe above.
		cli := *reg.CLI
		cli.HandshakeArgv = nil
		validation.CLI = &cli
	}
	return reg, argv, validation.Validate()
}

func allowedHandshake(tool domain.ToolID, argv []string) bool {
	switch tool {
	case domain.ToolPodway:
		return slices.Equal(argv, []string{"version", "--json", "--identity"})
	case domain.ToolSanho, domain.ToolGaori, domain.ToolMulgae, domain.ToolGaebokchi:
		return slices.Equal(argv, []string{"version", "--json"}) ||
			slices.Equal(argv, []string{"version", "--contract", "--json"})
	default:
		return false
	}
}

func commandEnvironment(declared map[string]string, lookupEnv func(string) (string, bool)) []string {
	env := make([]string, 0, len(declared))
	for _, key := range slices.Sorted(maps.Keys(declared)) {
		value := declared[key]
		if value == "" {
			var present bool
			value, present = lookupEnv(key)
			if !present {
				continue
			}
		}
		env = append(env, key+"="+value)
	}
	return env
}

func validateTarget(reg domain.ToolRegistration, target Target, targetless bool) (rootID, error) {
	if targetless || reg.CLI.TargetMode == domain.TargetNone {
		if target != (Target{}) {
			return rootID{}, ErrTarget
		}
		return rootID{}, nil
	}
	root := target.Root
	if len(reg.WorkspaceIDs) > 0 && !slices.Contains(reg.WorkspaceIDs, target.WorkspaceID) ||
		!filepath.IsAbs(root) || filepath.Clean(root) != root || strings.ContainsAny(root, "\x00\r\n") {
		return rootID{}, ErrTarget
	}
	physical, err := filepath.EvalSymlinks(root)
	if err != nil || physical != root {
		return rootID{}, ErrTarget
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return rootID{}, ErrTarget
	}
	if reg.CLI.TargetMode == domain.TargetCWD {
		git, err := os.Lstat(filepath.Join(root, ".git"))
		if err != nil || !git.IsDir() && !git.Mode().IsRegular() {
			return rootID{}, ErrTarget
		}
	}
	stat := info.Sys().(*syscall.Stat_t)
	return rootID{device: uint64(stat.Dev), inode: stat.Ino}, nil
}

type readPolicy struct {
	registration contracts.ReadRegistration
	entry        contracts.CLIRead
}

func registeredReads(reg domain.ToolRegistration, handshake contracts.Handshake, raw []byte) (map[string]readPolicy, error) {
	profile := map[domain.ToolID]contracts.EnvelopeProfile{
		domain.ToolPodway: contracts.ProfilePodway, domain.ToolGaori: contracts.ProfileGaori,
		domain.ToolMulgae: contracts.ProfileAquarium, domain.ToolSanho: contracts.ProfileSanho,
		domain.ToolGaebokchi: contracts.ProfileGaebokchi,
	}[reg.ID]
	reads := make(map[string]readPolicy)
	for _, entry := range handshake.ReadSchemas {
		id := entry.Command
		if reg.ID == domain.ToolPodway &&
			(id == "observe" || id == "--contract-generation 2 observe" && publishedPodwayReads(raw)) {
			if entry.Selector != "contract_generation" && entry.Selector != "2" {
				return nil, fmt.Errorf("%w: Podway observe contract generation selector", contracts.ErrIncompatible)
			}
			id = "--contract-generation 2 observe"
		}
		if !knownRead(reg.ID, id) {
			continue
		}
		if _, duplicate := reads[id]; duplicate {
			return nil, fmt.Errorf("%w: duplicate CLI read", contracts.ErrIncompatible)
		}
		schemas := entry.Schemas
		if entry.Schema != "" {
			schemas = []string{entry.Schema}
		}
		// The native usage read always contacts providers, even on producers
		// that advertise the default read class.
		if reg.ID == domain.ToolGaebokchi {
			entry.Class = "read_with_effect"
		}
		var flatSchemas []string
		if reg.ID == domain.ToolGaori {
			switch id {
			case "runs stats":
				flatSchemas = []string{"gaori-command-stats.v1"}
			case "runs estimate":
				flatSchemas = []string{"gaori-command-estimate.v1"}
			}
		}
		reads[id] = readPolicy{entry: entry, registration: contracts.ReadRegistration{
			Tool: reg.ID, ID: id, Profile: profile, Schemas: schemas, FlatSchemas: flatSchemas, ToolVersion: handshake.Version,
			Remote: *entry.Remote && reg.Remote, Errors: handshake.Errors,
		}}
	}
	return reads, nil
}

// ReadHandshake supplies an interim read set when the verified document omits read_schemas.
func publishedPodwayReads(raw []byte) bool {
	var doc map[string]json.RawMessage
	_ = json.Unmarshal(raw, &doc)
	var schema string
	_ = json.Unmarshal(doc["schema"], &schema)
	if schema == string(contracts.ProfilePodway) {
		result := doc["result"]
		doc = nil
		_ = json.Unmarshal(result, &doc)
	}
	return doc["read_schemas"] != nil
}

func knownRead(tool domain.ToolID, id string) bool {
	switch tool {
	case domain.ToolPodway:
		switch id {
		case "status --compact", "--contract-generation 2 observe", "history dag", "history attempts",
			"history blockers", "history goal-revisions", "history item", "group list", "group show",
			"group prior-work", "archive list", "archive show":
			return true
		}
	case domain.ToolSanho:
		switch id {
		case "status", "log", "preview", "sync --inspect", "state --all", "version":
			return true
		}
	case domain.ToolGaebokchi:
		return id == ""
	case domain.ToolGaori:
		switch id {
		case "runs list", "runs show", "runs stats", "runs estimate", "excerpt",
			"config check", "parsers list", "parsers catalog":
			return true
		}
	case domain.ToolMulgae:
		switch id {
		case "status", "runs list", "inspect", "findings", "read-finding", "read-report":
			return true
		}
	}
	return false
}

func carriesFlag(argv, flags []string) bool {
	for _, arg := range argv {
		name, _, _ := strings.Cut(arg, "=")
		if slices.Contains(flags, name) {
			return true
		}
	}
	return false
}

type invocation struct {
	argv       []string
	dir        string
	target     Target
	root       rootID
	targetless bool
	effect     bool
	policy     readPolicy
}

// PollAllowed is shared by source registration and execution. A Gaori list
// must also pass the broker's change-marker gate.
func PollAllowed(tool domain.ToolID, id string) bool {
	switch tool {
	case domain.ToolPodway:
		return id == "status --compact"
	case domain.ToolMulgae:
		return id == "status" || id == "runs list"
	case domain.ToolGaori:
		return id == "runs list"
	default:
		return false
	}
}

// BackgroundRead verifies the command, selectors and target without starting
// a process. It also tells the broker whether a remote DTO is available.
func (t *Tool) BackgroundRead(req Request) (contracts.ReadRegistration, error) {
	if req.Purpose != PurposePoll && req.Purpose != PurposeTerminal {
		return contracts.ReadRegistration{}, ErrPurpose
	}
	call, err := t.prepare(req)
	return call.policy.registration, err
}

func (t *Tool) prepare(req Request) (invocation, error) {
	policy, ok := t.reads[req.ReadID]
	if !ok {
		return invocation{}, ErrRead
	}
	if req.Remote && !policy.registration.Remote {
		return invocation{}, ErrRemote
	}
	switch req.Purpose {
	case PurposeUserRequest, PurposePrefetch:
	case PurposePoll:
		if !PollAllowed(t.reg.ID, req.ReadID) || t.reg.ID == domain.ToolGaori && req.Params.Refresh {
			return invocation{}, ErrPurpose
		}
	case PurposeTerminal:
		if t.reg.ID != domain.ToolMulgae || !slices.Contains([]string{"inspect", "findings", "read-finding", "read-report"}, req.ReadID) || req.Remote {
			return invocation{}, ErrPurpose
		}
	default:
		return invocation{}, ErrPurpose
	}

	targetless := t.reg.ID == domain.ToolGaebokchi ||
		t.reg.ID == domain.ToolSanho && (req.ReadID == "version" || req.ReadID == "state --all")
	root, err := validateTarget(t.reg, req.Target, targetless)
	if err != nil {
		return invocation{}, err
	}
	argv, err := readArgv(policy, req.Params, req.Purpose)
	if err != nil {
		return invocation{}, err
	}
	var dir string
	if !targetless {
		switch t.reg.CLI.TargetMode {
		case domain.TargetFlag:
			argv = append(argv, t.reg.CLI.TargetFlag, req.Target.Root)
		case domain.TargetCWD:
			dir = req.Target.Root
		}
	}
	if carriesFlag(argv, policy.entry.LocalFlags) {
		if req.Remote {
			return invocation{}, ErrRemote
		}
		policy.registration.Remote = false
	}
	effect := policy.entry.Class == "read_with_effect" || carriesFlag(argv, policy.entry.NetworkFlags)
	if effect && req.Purpose != PurposeUserRequest {
		return invocation{}, ErrPurpose
	}
	return invocation{argv: argv, dir: dir, target: req.Target, root: root, targetless: targetless, effect: effect, policy: policy}, nil
}

func readArgv(policy readPolicy, p ReadParams, purpose Purpose) ([]string, error) {
	id, tool := policy.registration.ID, policy.registration.Tool
	var args arguments
	if id != "" {
		args.argv = strings.Fields(id)
	}
	switch tool {
	case domain.ToolPodway:
		switch id {
		case "status --compact":
			if purpose == PurposePoll {
				args.argv = append(args.argv, "--timeout", "250ms")
			}
		case "archive show":
			args.token("--session-id", &p.SessionID, true)
		case "archive list", "--contract-generation 2 observe":
		default:
			session := p.SessionID
			args.token("--session", &p.SessionID, true)
			if id == "group show" || id == "group prior-work" {
				args.token("--execution", &p.ExecutionID, true)
			}
			if id == "history dag" || id == "history attempts" {
				args.token("--group-execution", &p.ExecutionID, false)
			}
			if id == "history dag" || id == "history attempts" || id == "group prior-work" {
				args.token("--definition-digest", &p.DefinitionDigest, true)
			}
			if id == "history blockers" || id == "history item" {
				args.scopedAttempt(&p.Attempt, session)
			}
			if id == "history item" {
				args.token("--item", &p.ItemID, true)
			}
			args.toggle("--archived", &p.Archived)
			args.token("--page-token", &p.Cursor, false)
			if id != "history dag" && id != "history item" {
				args.number("--limit", &p.Limit, 100, 0)
			}
		}
	case domain.ToolSanho:
		if id == "log" {
			args.number("--max-count", &p.Limit, 50, 50)
		}
	case domain.ToolGaori:
		switch id {
		case "runs list":
			args.number("--limit", &p.Limit, 50, 0)
			args.token("--cursor", &p.Cursor, false)
			args.toggle("--include-running", &p.IncludeRunning)
			if slices.Contains(policy.entry.NetworkFlags, "--refresh") {
				args.toggle("--refresh", &p.Refresh)
			}
		case "runs show", "excerpt":
			args.token("", &p.RunID, true)
			if id == "excerpt" {
				args.token("", &p.FindingID, true)
			}
		case "runs stats", "runs estimate":
			args.token("", &p.CommandID, true)
			args.number("--limit", &p.Limit, 50, 0)
			if id == "runs estimate" {
				if p.ElapsedMillis == 0 {
					return nil, ErrRead
				}
				args.number("--elapsed-ms", &p.ElapsedMillis, 86400000, 0)
			}
		}
	case domain.ToolMulgae:
		if id != "runs list" {
			args.token("--run", &p.RunID, true)
		}
		switch id {
		case "runs list", "findings":
			args.number("--limit", &p.Limit, 100, 0)
			args.token("--cursor", &p.Cursor, false)
		case "read-finding":
			args.token("--finding", &p.FindingID, true)
			args.number("--offset", &p.Offset, 0, 0)
		case "read-report":
			args.token("--role", &p.Role, false)
			args.number("--offset", &p.Offset, 0, 0)
		}
	}
	if args.invalid || p != (ReadParams{}) {
		return nil, ErrRead
	}
	if tool == domain.ToolMulgae {
		return append(args.argv, "--output", "aquarium-json"), nil
	}
	return append(args.argv, "--json"), nil
}

type arguments struct {
	argv    []string
	invalid bool
}

var nonPathToken = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:+-]*$`)

func validToken(value string) bool {
	return len(value) <= 4096 && nonPathToken.MatchString(value)
}

func (a *arguments) token(flag string, input *string, required bool) {
	value := *input
	*input = ""
	if value == "" && !required {
		return
	}
	if !validToken(value) {
		a.invalid = true
		return
	}
	if flag != "" {
		a.argv = append(a.argv, flag)
	}
	a.argv = append(a.argv, value)
}

func (a *arguments) number(flag string, input *int, max, fallback int) {
	value := *input
	*input = 0
	if value == 0 {
		value = fallback
	}
	if value < 0 || max > 0 && value > max {
		a.invalid = true
	}
	if value > 0 {
		a.argv = append(a.argv, flag, strconv.Itoa(value))
	}
}

func (a *arguments) toggle(flag string, input *bool) {
	if *input {
		a.argv = append(a.argv, flag)
		*input = false
	}
}

func (a *arguments) scopedAttempt(input **PodwayAttempt, session string) {
	attempt := *input
	*input = nil
	if attempt == nil || !validToken(attempt.BaseDigest) ||
		!validToken(attempt.Node) || !validToken(attempt.AttemptID) {
		a.invalid = true
		return
	}
	scope := map[string]string{"kind": "base"}
	if attempt.GroupExecutionID != "" || attempt.GroupDigest != "" {
		if !validToken(attempt.GroupExecutionID) || !validToken(attempt.GroupDigest) {
			a.invalid = true
			return
		}
		scope = map[string]string{"kind": "group", "group_execution_id": attempt.GroupExecutionID, "definition_digest": attempt.GroupDigest}
	}
	raw, _ := json.Marshal(struct {
		Session    string            `json:"session"`
		BaseDigest string            `json:"base_digest"`
		Scope      map[string]string `json:"scope"`
		Node       string            `json:"node"`
		Attempt    string            `json:"attempt"`
	}{session, attempt.BaseDigest, scope, attempt.Node, attempt.AttemptID})
	if len(raw) > 4096 {
		a.invalid = true
		return
	}
	a.argv = append(a.argv, "--attempt", string(raw))
}
