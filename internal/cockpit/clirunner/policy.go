package clirunner

import (
	"context"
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

	"github.com/rootkernel/gul/internal/cockpit/anchors"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

var (
	ErrTarget  = errors.New("invalid CLI target")
	ErrRead    = errors.New("unregistered CLI read or parameters")
	ErrPurpose = errors.New("CLI read requires an explicit user request")
	ErrDemand  = errors.New("CLI read has no current authorized demand")
	ErrRemote  = errors.New("CLI read is unavailable remotely")
)

// Target is a Workspace attachment and physical root already resolved by Gul.
type Target struct {
	WorkspaceID string
	Root        string
	Git         anchors.WorktreeBinding
	Anchor      anchors.WorktreeBinding // Checkout containing the registered attachment.
}

func (t Target) WorktreeValid() bool {
	return t.Git.Root == t.Root && t.Git.Valid() &&
		(t.Anchor == t.Git || t.Anchor.SameRepository(t.Git) && t.Anchor.Valid())
}

type Purpose uint8

const (
	PurposeUserRequest Purpose = iota + 1
	PurposePoll
	PurposePrefetch
	PurposeMarker   // A Podway detail read after a verified marker change.
	PurposeTerminal // A one-shot Mulgae read after a known terminal transition.
	purposeGaoriConfig
)

type Request struct {
	ReadID    string // The registered command name. The Gaebokchi snapshot uses "".
	Params    ReadParams
	Target    Target
	Remote    bool
	Purpose   Purpose
	Authorize func(context.Context) bool // Recheck demand or request authority after queueing.
}

// ReadParams holds non-path selectors. Each read accepts only its own fields.
type ReadParams struct {
	Limit, ElapsedMillis, Offset                     int
	Cursor, SessionID, ExecutionID, DefinitionDigest string
	RunID, CommandID, FindingID, ItemID, Role        string
	Attempt                                          *PodwayAttempt
	Archived, IncludeRunning                         bool
	Scope, AttemptID                                 string
	// Mulgae selectors (architecture §15.2.4).
	Severity, ContextRef, ProjectBinding, PublicationReceipt string
	ContentSHA256, Requirement, RequirementsCursor           string
	RequirementsLimit                                        int
}

// PodwayAttempt is the closed native scoped-attempt selector.
type PodwayAttempt struct {
	BaseDigest, Node, AttemptID   string
	GroupExecutionID, GroupDigest string
}

type rootID = anchors.FileID

func validatedRegistration(reg domain.ToolRegistration, lookupEnv func(string) (string, bool)) (domain.ToolRegistration, []string, error) {
	reg = reg.Clone()
	if reg.CLI == nil || !reg.Enabled {
		return domain.ToolRegistration{}, nil, domain.ErrInvalidTool
	}
	// Mulgae's handshake and PATH rules are enforced here and at save time,
	// never in Validate, so a stored legacy row still loads. Reporting their
	// failure as incompatible gives Settings, Invoke and Watch one state.
	invalid := error(domain.ErrInvalidTool)
	if reg.ID == domain.ToolMulgae {
		invalid = fmt.Errorf("%w: %w", contracts.ErrIncompatible, domain.ErrInvalidTool)
	}
	argv := reg.CLI.EffectiveHandshake()
	if !allowedHandshake(reg.ID, argv) {
		return domain.ToolRegistration{}, nil, invalid
	}
	if reg.ID == domain.ToolSanho {
		for _, key := range []string{"HOME", "SANHO_HOME"} {
			value, declared := reg.CLI.Environment[key]
			if !declared {
				continue
			}
			if value == "" {
				value, _ = lookupEnv(key)
			}
			if !filepath.IsAbs(value) {
				return domain.ToolRegistration{}, nil, domain.ErrInvalidTool
			}
			reg.CLI.Environment[key] = value
		}
	}
	if (reg.ID == domain.ToolSanho || reg.ID == domain.ToolMulgae) && !normalizeDeclaredPath(reg, lookupEnv) {
		return domain.ToolRegistration{}, nil, invalid
	}
	return reg, argv, reg.Validate()
}

// normalizeDeclaredPath requires a declared PATH. An empty value takes the host
// value, and only absolute directories are kept.
func normalizeDeclaredPath(reg domain.ToolRegistration, lookupEnv func(string) (string, bool)) bool {
	path, declared := reg.CLI.Environment["PATH"]
	if !declared {
		return false
	}
	if path == "" {
		path, _ = lookupEnv("PATH")
	}
	dirs := slices.DeleteFunc(filepath.SplitList(path), func(dir string) bool { return !filepath.IsAbs(dir) })
	if len(dirs) == 0 {
		return false
	}
	reg.CLI.Environment["PATH"] = strings.Join(dirs, string(os.PathListSeparator))
	return true
}

func allowedHandshake(tool domain.ToolID, argv []string) bool {
	switch tool {
	case domain.ToolPodway:
		return slices.Equal(argv, []string{"version", "--json", "--identity"})
	case domain.ToolSanho:
		return slices.Equal(argv, []string{"version", "--contract", "--json"}) ||
			slices.Equal(argv, []string{"version", "--json"})
	case domain.ToolGaebokchi, domain.ToolMulgae:
		return slices.Equal(argv, []string{"version", "--json"})
	case domain.ToolGaori:
		return slices.Equal(argv, []string{"version", "--json"}) ||
			slices.Equal(argv, []string{"version", "--contract", "--json"})
	default:
		return false
	}
}

func commandEnvironment(tool domain.ToolID, declared map[string]string, lookupEnv func(string) (string, bool)) []string {
	env := make([]string, 0, len(declared))
	for _, key := range slices.Sorted(maps.Keys(declared)) {
		if tool == domain.ToolGaebokchi && (key == "DOLGORAE_ACTOR_TOKEN" || key == "AQUARIUM_CONTEXT") {
			continue
		}
		// Defence in depth: Haepari context carriers never reach a child (I7).
		if slices.Contains(domain.HaepariCarrierEnvironment, key) {
			continue
		}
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

const neutralCLIWorkingDirectory = "/"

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
	id, err := anchors.DirectoryID(root)
	if err != nil {
		return rootID{}, ErrTarget
	}
	if reg.CLI.TargetMode == domain.TargetCWD {
		git, err := os.Lstat(filepath.Join(root, ".git"))
		if err != nil || !git.IsDir() && !git.Mode().IsRegular() {
			return rootID{}, ErrTarget
		}
	}
	if target.Git != (anchors.WorktreeBinding{}) || reg.ID == domain.ToolPodway || reg.ID == domain.ToolGaori || reg.ID == domain.ToolSanho {
		if target.Git.RootID != id || !target.WorktreeValid() {
			return rootID{}, ErrTarget
		}
	}
	return id, nil
}

type readPolicy struct {
	registration contracts.ReadRegistration
	entry        contracts.CLIRead
}

var requiredReads = map[domain.ToolID][]string{
	domain.ToolPodway:    contracts.PodwayReadIDs(),
	domain.ToolSanho:     {"status", "log", "preview", "sync --inspect", "version", "state --all"},
	domain.ToolGaebokchi: {""},
	domain.ToolGaori:     append(contracts.GaoriReadIDs(), contracts.GaoriConfigCheckID),
	domain.ToolMulgae:    {"runs list", "status", "inspect", "findings"},
}

func registeredReads(reg domain.ToolRegistration, handshake contracts.Handshake, sanhoContract bool) (map[string]readPolicy, error) {
	profile := map[domain.ToolID]contracts.EnvelopeProfile{
		domain.ToolPodway: contracts.ProfilePodway, domain.ToolGaori: contracts.ProfileGaori,
		domain.ToolMulgae: contracts.ProfileAquarium, domain.ToolSanho: contracts.ProfileSanho,
		domain.ToolGaebokchi: contracts.ProfileGaebokchi,
	}[reg.ID]
	if reg.ID == domain.ToolMulgae && len(handshake.Errors) == 0 {
		return nil, fmt.Errorf("%w: Mulgae declares no static errors", contracts.ErrIncompatible)
	}
	reads := make(map[string]readPolicy)
	bindings := make(map[[2]string]bool)
	for _, entry := range handshake.ReadSchemas {
		binding := entry.Binding()
		if !entry.ValidRoute() || bindings[binding] {
			return nil, fmt.Errorf("%w: invalid or duplicate CLI read binding", contracts.ErrIncompatible)
		}
		bindings[binding] = true

		id, schema, remote := binding[1], "", true
		var selector, value string
		switch reg.ID {
		case domain.ToolPodway:
			interim := handshake.Version == "v0.2.19" && handshake.ContractManifestDigest == contracts.PodwayV0219Digest
			id, schema, remote = contracts.PodwayReadBinding(entry, interim)
			if id == "" {
				continue
			}
			if entry.Target == nil || *entry.Target != reg.CLITargetKind() || entry.Class != "read" || entry.Remote == nil {
				return nil, fmt.Errorf("%w: Podway read %q policy", contracts.ErrIncompatible, id)
			}
			selector, value = "contract_generation", contracts.PodwayGeneration
		case domain.ToolGaori:
			id, schema = contracts.GaoriReadBinding(id)
			if schema == "" {
				continue
			}
			if entry.Remote == nil || !*entry.Remote || entry.Class != "read" {
				return nil, fmt.Errorf("%w: required Gaori CLI read %q lacks remote read policy", contracts.ErrIncompatible, id)
			}
			if entry.Target != nil && *entry.Target != "repo" {
				return nil, fmt.Errorf("%w: Gaori CLI read %q requires a repository target", contracts.ErrIncompatible, id)
			}
		case domain.ToolMulgae:
			schema = contracts.MulgaeReadBinding(id)
			if schema == "" {
				continue
			}
			// The four summaries must be remote reads. The two content reads
			// are always registered local-only, whatever they declare.
			remote = slices.Contains(requiredReads[domain.ToolMulgae], id)
			if entry.Class != "read" || entry.Target == nil || *entry.Target != reg.CLITargetKind() || len(entry.Effects) != 0 ||
				remote && (entry.Remote == nil || !*entry.Remote || len(entry.NetworkFlags) != 0) {
				return nil, fmt.Errorf("%w: Mulgae read %q policy", contracts.ErrIncompatible, id)
			}
		case domain.ToolSanho:
			schema = contracts.SanhoReadSchema(id)
			if schema == "" {
				continue
			}
			targetless := id == "version" || id == "state --all"
			wantTarget := "worktree"
			if targetless {
				wantTarget = domain.TargetNone
			}
			if entry.Class != "read" || entry.Remote == nil ||
				(id == "state --all" && *entry.Remote) ||
				(!targetless && !*entry.Remote) ||
				(sanhoContract && (entry.Target == nil || *entry.Target != wantTarget)) ||
				(!sanhoContract && entry.Target != nil && *entry.Target != wantTarget) {
				return nil, fmt.Errorf("%w: Sanho read %q policy", contracts.ErrIncompatible, id)
			}
		case domain.ToolGaebokchi:
			if id != "" {
				continue
			}
			schema = "gaebokchi.usage-snapshot/v1"
			if entry.Class != "read_with_effect" || !slices.Contains(entry.Effects, "provider-network") ||
				entry.Target == nil || *entry.Target != domain.TargetNone || entry.Remote == nil {
				return nil, fmt.Errorf("%w: Gaebokchi read policy", contracts.ErrIncompatible)
			}
		default:
			continue
		}
		var schemas []string
		for _, declared := range entry.DeclaredSchemas(selector, value) {
			if reg.Pin.Kind == domain.PinSchemaRange {
				if reg.ObservedHealth(domain.ToolObservation{Identity: declared}) != domain.ToolCompatible ||
					(reg.ID == domain.ToolGaori || reg.ID == domain.ToolGaebokchi || reg.ID == domain.ToolMulgae) && declared != schema {
					continue
				}
			} else if declared != schema {
				continue
			}
			schemas = append(schemas, declared)
		}
		if len(schemas) == 0 {
			continue
		}
		if _, exists := reads[id]; exists {
			return nil, fmt.Errorf("%w: CLI bindings collide on read %q", contracts.ErrIncompatible, id)
		}
		reads[id] = readPolicy{entry: entry, registration: contracts.ReadRegistration{
			Tool: reg.ID, ID: id, Profile: profile, Schemas: schemas, ToolVersion: handshake.Version,
			Remote: remote && *entry.Remote && reg.Remote, Errors: handshake.Errors,
		}}
	}
	for _, id := range requiredReads[reg.ID] {
		if _, ok := reads[id]; !ok {
			return nil, fmt.Errorf("%w: missing compatible CLI read %q", contracts.ErrIncompatible, id)
		}
	}
	if reg.ID == domain.ToolPodway && contracts.PodwayRequiresSessionContext(handshake) {
		policy, ok := reads[contracts.PodwayContextShowID]
		if !ok || policy.entry.Remote == nil || !*policy.entry.Remote || !slices.Equal(policy.entry.LocalEffects, []string{"lock"}) {
			return nil, fmt.Errorf("%w: Podway v0.2.20 requires session.context remote read with lock effect", contracts.ErrIncompatible)
		}
	}
	return reads, nil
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
	argv         []string
	env          []string
	dir          string
	target       Target
	root         rootID
	targetless   bool
	neutralDir   bool
	effect       bool
	policy       readPolicy
	archiveLimit int
	authorize    func(context.Context) bool
}

// PollAllowed is shared by source registration and execution. A Gaori list
// must also pass the broker's change-marker gate, and Sanho requires a
// poll-safe handshake (observation_reads_hardened: true).
func PollAllowed(tool domain.ToolID, id string) bool {
	switch tool {
	case domain.ToolPodway:
		return id == "status --compact"
	case domain.ToolMulgae:
		return id == "status" || id == "runs list"
	case domain.ToolGaori:
		return id == "runs list"
	case domain.ToolSanho:
		return id == "status"
	default:
		return false
	}
}

// PollSafe reports whether this verified binary permits background polling
// (currently Sanho builds advertising observation_reads_hardened: true).
func (t *Tool) PollSafe() bool {
	return t != nil && t.reg.ID == domain.ToolSanho && t.pollHardened
}

// SupportsRead reports whether id was bound from this tool's verified handshake.
func (t *Tool) SupportsRead(id string) bool {
	if t == nil {
		return false
	}
	_, ok := t.reads[id]
	return ok
}

// SupportsContextRefFilter reports whether a verified Gaori handshake
// advertises the context_refs capability required before passing --context-ref.
func (t *Tool) SupportsContextRefFilter() bool {
	return t != nil && t.reg.ID == domain.ToolGaori && slices.Contains(t.capabilities, "context_refs")
}

// BackgroundRead verifies the command, selectors and target without starting
// a process. It also tells the broker whether a remote DTO is available.
func (t *Tool) BackgroundRead(req Request) (contracts.ReadRegistration, error) {
	if req.Purpose != PurposePoll && req.Purpose != PurposeMarker && req.Purpose != PurposeTerminal {
		return contracts.ReadRegistration{}, ErrPurpose
	}
	call, err := t.prepare(req)
	return call.policy.registration, err
}

// Targetless reports the effective target from the verified read policy.
func (t *Tool) Targetless(id string) bool {
	policy, ok := t.reads[id]
	if !ok {
		return false
	}
	if policy.entry.Target != nil {
		return *policy.entry.Target == domain.TargetNone
	}
	return t.reg.CLI.TargetMode == domain.TargetNone ||
		t.reg.ID == domain.ToolSanho && (id == "version" || id == "state --all")
}

func (t *Tool) prepare(req Request) (invocation, error) {
	if t.reg.ID == domain.ToolSanho && req.Purpose != PurposeUserRequest &&
		!(req.Purpose == PurposePoll && t.pollHardened && req.ReadID == "status") {
		return invocation{}, ErrPurpose
	}
	if t.reg.ID == domain.ToolGaori && (req.ReadID == contracts.GaoriConfigCheckID) != (req.Purpose == purposeGaoriConfig) {
		return invocation{}, ErrPurpose
	}
	if t.reg.ID == domain.ToolGaori && req.ReadID == "runs list" && req.Params.ContextRef != "" && !t.SupportsContextRefFilter() {
		return invocation{}, ErrRead
	}
	policy, ok := t.reads[req.ReadID]
	if !ok {
		return invocation{}, ErrRead
	}
	if req.Remote && !policy.registration.Remote {
		return invocation{}, ErrRemote
	}
	switch req.Purpose {
	case PurposeUserRequest, PurposePrefetch, purposeGaoriConfig:
	case PurposePoll:
		if !PollAllowed(t.reg.ID, req.ReadID) {
			return invocation{}, ErrPurpose
		}
	case PurposeMarker:
		podway := t.reg.ID == domain.ToolPodway && (req.ReadID == contracts.PodwayObserveID || req.ReadID == "history dag")
		if !podway {
			return invocation{}, ErrPurpose
		}
	case PurposeTerminal:
		// Content reads are local-only Invokes and are never prefetched.
		if t.reg.ID != domain.ToolMulgae || req.ReadID != "inspect" && req.ReadID != "findings" || req.Remote {
			return invocation{}, ErrPurpose
		}
	default:
		return invocation{}, ErrPurpose
	}

	targetless := t.Targetless(req.ReadID)
	background := (t.reg.ID == domain.ToolPodway || t.reg.ID == domain.ToolGaori || t.reg.ID == domain.ToolSanho) && (req.Purpose == PurposePoll || req.Purpose == PurposeMarker) ||
		t.reg.ID == domain.ToolMulgae && (req.Purpose == PurposePoll || req.Purpose == PurposeTerminal)
	if background && req.Authorize == nil {
		return invocation{}, ErrDemand
	}
	root, err := validateTarget(t.reg, req.Target, targetless)
	if err != nil {
		return invocation{}, err
	}
	argv, err := readArgv(policy, req.Params, req.Purpose)
	if err != nil {
		return invocation{}, err
	}
	var dir string
	var neutralDir bool
	if !targetless {
		if t.reg.ID == domain.ToolSanho {
			if t.sanhoContract {
				argv = append([]string{"-C", req.Target.Root}, argv...)
				neutralDir = true
			} else {
				dir = req.Target.Root
			}
		} else {
			switch t.reg.CLI.TargetMode {
			case domain.TargetFlag:
				argv = append(argv, t.reg.CLI.TargetFlag, req.Target.Root)
			case domain.TargetCWD:
				dir = req.Target.Root
			}
		}
	}
	if carriesFlag(argv, policy.entry.LocalFlags) {
		if req.Remote {
			return invocation{}, ErrRemote
		}
		policy.registration.Remote = false
	}
	effect := policy.entry.Class == "read_with_effect" || carriesFlag(argv, policy.entry.NetworkFlags)
	if effect && (t.reg.ID == domain.ToolGaori || req.Purpose != PurposeUserRequest) {
		return invocation{}, ErrPurpose
	}
	return invocation{argv: argv, dir: dir, target: req.Target, root: root, targetless: targetless, neutralDir: neutralDir, effect: effect,
		policy: policy, archiveLimit: req.Params.Limit, authorize: req.Authorize}, nil
}

func readArgv(policy readPolicy, p ReadParams, purpose Purpose) ([]string, error) {
	id, tool := policy.registration.ID, policy.registration.Tool
	var args arguments
	if tool == domain.ToolPodway {
		args.argv = append([]string{"--contract-generation", contracts.PodwayGeneration},
			strings.Fields(strings.TrimPrefix(id, "--contract-generation "+contracts.PodwayGeneration+" "))...)
	} else if id != "" {
		args.argv = strings.Fields(policy.entry.Command)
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
		case "archive list":
			if slices.Contains(policy.registration.Schemas, contracts.PodwayArchiveListV3) {
				args.number("--limit", &p.Limit, contracts.PodwayArchiveMaxLimit, contracts.PodwayArchiveDefaultLimit)
				args.token("--page-token", &p.Cursor, false)
			}
		case contracts.PodwayObserveID:
		case contracts.PodwayContextShowID:
			if p.Archived && p.SessionID == "" {
				return nil, ErrRead
			}
			args.token("--session", &p.SessionID, false)
			args.toggle("--archived", &p.Archived)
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
			if id != "history dag" {
				args.token("--page-token", &p.Cursor, false)
			}
			if id != "history dag" && id != "history item" {
				args.number("--limit", &p.Limit, 64, 32)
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
			if p.Scope != "" && !slices.Contains([]string{"standalone", "scoped", "all"}, p.Scope) {
				return nil, ErrRead
			}
			if p.RunID != "" && p.Scope != "scoped" && p.Scope != "all" {
				return nil, ErrRead
			}
			args.token("--scope", &p.Scope, false)
			args.token("--run-id", &p.RunID, false)
			if p.ContextRef != "" && !contracts.ValidPublicContextRef(p.ContextRef) {
				return nil, ErrRead
			}
			args.token("--context-ref", &p.ContextRef, false)
		case "runs show", "excerpt":
			excerpt := id == "excerpt"
			if excerpt && purpose != PurposeUserRequest {
				return nil, ErrRead
			}
			args.token("--attempt-id", &p.AttemptID, excerpt)
			args.token("", &p.RunID, true)
			if excerpt {
				args.token("", &p.FindingID, true)
			}
		case "runs stats", "runs estimate":
			args.token("", &p.CommandID, true)
			args.number("--limit", &p.Limit, 50, 0)
			if id == "runs estimate" {
				if purpose != PurposeUserRequest || p.ElapsedMillis == 0 {
					return nil, ErrRead
				}
				args.number("--elapsed-ms", &p.ElapsedMillis, 86400000, 0)
			}
		}
	case domain.ToolMulgae:
		mulgaeArgs(&args, id, &p)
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
