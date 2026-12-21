// Package correlation provides Gul's in-memory 1-hop cross-tool correlation
// graph and bounded selection-time reverse-lookup coordinator (Interface Set
// Rev 1.7.0, §6.8, §7, §11, D56).
package correlation

import (
	"net/url"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

// ScopeKind identifies the §7.8 tool scope or §7.2 anchor scope that keys
// correlation nodes in memory.
type ScopeKind string

const (
	ScopeDolgoraeInstance ScopeKind = "dolgorae_instance"
	ScopePodwayWorkspace  ScopeKind = "podway_workspace"
	ScopeGaoriWorktree    ScopeKind = "gaori_worktree"
	ScopeMulgaeProject    ScopeKind = "mulgae_project"
	ScopeHaeryongProfile  ScopeKind = "haeryong_profile"
	ScopeHaepariInstall   ScopeKind = "haepari_install"
	ScopeSorageHome       ScopeKind = "sorage_home"
	ScopeSanhoWorktree    ScopeKind = "sanho_worktree"
	ScopeAnchorRepo       ScopeKind = "anchor_repo"
)

// ScopeKey uniquely identifies one tool scope or repository anchor scope using
// opaque identifiers only (never raw filesystem paths).
type ScopeKey struct {
	Kind ScopeKind
	ID   string
}

// Valid reports whether ScopeKey has a known kind and a safe opaque ID.
func (k ScopeKey) Valid() bool {
	if k.ID == "" || isUnsafeScalar(k.ID) {
		return false
	}
	switch k.Kind {
	case ScopeDolgoraeInstance, ScopePodwayWorkspace, ScopeGaoriWorktree,
		ScopeMulgaeProject, ScopeHaeryongProfile, ScopeHaepariInstall,
		ScopeSorageHome, ScopeSanhoWorktree, ScopeAnchorRepo:
		return true
	default:
		return false
	}
}

// ToolScopeKind returns the canonical ScopeKind for a participating tool.
func ToolScopeKind(tool domain.ToolID) (ScopeKind, bool) {
	switch tool {
	case domain.ToolDolgorae:
		return ScopeDolgoraeInstance, true
	case domain.ToolPodway:
		return ScopePodwayWorkspace, true
	case domain.ToolGaori:
		return ScopeGaoriWorktree, true
	case domain.ToolMulgae:
		return ScopeMulgaeProject, true
	case domain.ToolHaeryong:
		return ScopeHaeryongProfile, true
	case domain.ToolHaepari:
		return ScopeHaepariInstall, true
	case domain.ToolSorage:
		return ScopeSorageHome, true
	case domain.ToolSanho:
		return ScopeSanhoWorktree, true
	default:
		return "", false
	}
}

// Record represents one passively indexed or selection-fetched primary record
// in Gul's Go core. Stored producer context_refs stay separate from Go-core-only
// structural JoinRefs.
type Record struct {
	Tool        domain.ToolID
	Kind        string
	Scope       ScopeKey
	RecordID    string
	SelfRef     anchors.Ref
	WorkspaceID string
	RepoRef     anchors.Ref
	WorktreeRef anchors.Ref
	Title       string
	ContextRefs []anchors.Ref
	JoinRefs    []anchors.Ref
	TargetOnly  bool
	ObservedAt  time.Time
}

// LinkStatus distinguishes resolved 1-hop targets from normal unresolved refs.
type LinkStatus string

const (
	StatusResolved   LinkStatus = "resolved"
	StatusUnresolved LinkStatus = "unresolved"
)

// LinkDirection describes how a link relates to the selected record or anchor.
type LinkDirection string

const (
	DirectionOutgoing LinkDirection = "outgoing"
	DirectionIncoming LinkDirection = "incoming"
	DirectionAnchor   LinkDirection = "anchor"
)

// UnresolvedReason classifies normal non-error unresolved ref states (§7.7–§7.8).
type UnresolvedReason string

const (
	ReasonNotIndexed         UnresolvedReason = "not_indexed"
	ReasonToolUnavailable    UnresolvedReason = "tool_unavailable"
	ReasonForeignScope       UnresolvedReason = "foreign_scope"
	ReasonAmbiguousWorktree  UnresolvedReason = "ambiguous_worktree"
	ReasonUnsupportedSurface UnresolvedReason = "unsupported_surface"
)

// BrowserLink is one sanitized 1-hop link entry ready for E30-T2's §11 remote
// allowlist DTO projection. No private handle ref, request_id, or host path
// may populate any field.
type BrowserLink struct {
	Ref         string
	Direction   LinkDirection
	Status      LinkStatus
	Reason      UnresolvedReason
	Tool        domain.ToolID
	Kind        string
	RecordID    string
	WorkspaceID string
	WorktreeRef string
	Title       string
	TargetOnly  bool
}

// BrowserLinkSet holds the sanitized 1-hop link projection for one selected
// record or §7.2 anchor.
type BrowserLinkSet struct {
	SubjectRef string
	Links      []BrowserLink
	Truncated  bool
}

// ParseRefParts splits a strictly valid I5 ref into tool, kind, and native id.
func ParseRefParts(ref anchors.Ref) (tool, kind, id string, ok bool) {
	raw := string(ref)
	if _, err := anchors.ParseRef(raw); err != nil {
		return "", "", "", false
	}
	parts := strings.SplitN(raw, ":", 4)
	if len(parts) != 4 {
		return "", "", "", false
	}
	return parts[1], parts[2], parts[3], true
}

// IsAnchorRef reports whether ref is one of the five §7.2 anchor forms.
func IsAnchorRef(ref anchors.Ref) bool {
	tool, kind, _, ok := ParseRefParts(ref)
	if !ok {
		return false
	}
	if tool == "git" && (kind == "commit" || kind == "repo" || kind == "worktree") {
		return true
	}
	return tool == "aquarium" && (kind == "epic" || kind == "task")
}

// IsRepoScopedRoadmapAnchor reports whether ref is an aq:aquarium:epic or
// aq:aquarium:task anchor that requires a non-empty RepoRef scope (§7.2).
func IsRepoScopedRoadmapAnchor(ref anchors.Ref) bool {
	tool, kind, _, ok := ParseRefParts(ref)
	return ok && tool == "aquarium" && (kind == "epic" || kind == "task")
}

// IsCoreOnlyHandleRef reports whether ref is an aq:haepari:lock-request:<id>
// handle permitted strictly inside Go core for graph joining and unconditionally
// withheld from every local and remote browser DTO (§11).
func IsCoreOnlyHandleRef(ref anchors.Ref) bool {
	tool, kind, _, ok := ParseRefParts(ref)
	if !ok {
		return false
	}
	if tool != "haepari" || kind != "lock-request" {
		return false
	}
	return !containsPathDecoded(string(ref))
}

// IsUnsupportedSurfaceRef reports refs with no HTTP or Gul surface (e.g.
// aq:sorage:exchange:<uuid> under §7.8 / D56).
func IsUnsupportedSurfaceRef(ref anchors.Ref) bool {
	tool, kind, _, ok := ParseRefParts(ref)
	return ok && tool == "sorage" && kind == "exchange"
}

// dolgoraeCounterpartRef maps aq:dolgorae:root-session:<id> <->
// aq:dolgorae:session:<id> for reciprocal 1-hop matching (§7.7–§7.8).
func dolgoraeCounterpartRef(ref anchors.Ref) (anchors.Ref, bool) {
	tool, kind, id, ok := ParseRefParts(ref)
	if !ok || tool != "dolgorae" {
		return "", false
	}
	switch kind {
	case "session":
		other := anchors.Ref("aq:dolgorae:root-session:" + id)
		if _, err := anchors.ParseRef(string(other)); err == nil {
			return other, true
		}
	case "root-session":
		other := anchors.Ref("aq:dolgorae:session:" + id)
		if _, err := anchors.ParseRef(string(other)); err == nil {
			return other, true
		}
	}
	return "", false
}

func isAllowedCoreRef(ref anchors.Ref) bool {
	raw := string(ref)
	if raw == "" || containsPathDecoded(raw) {
		return false
	}
	if _, err := anchors.ParseRef(raw); err != nil {
		return false
	}
	if IsCoreOnlyHandleRef(ref) {
		return true
	}
	return contracts.ValidPublicContextRef(raw)
}

func isValidRepoRef(ref anchors.Ref) bool {
	tool, kind, _, ok := ParseRefParts(ref)
	return ok && tool == "git" && kind == "repo" && contracts.ValidPublicContextRef(string(ref))
}

func isValidWorktreeRef(ref anchors.Ref) bool {
	tool, kind, _, ok := ParseRefParts(ref)
	return ok && tool == "git" && kind == "worktree" && contracts.ValidPublicContextRef(string(ref))
}

func containsPathDecoded(value string) bool {
	decoded := value
	for range 2 {
		next, err := url.PathUnescape(decoded)
		if err != nil || next == decoded {
			break
		}
		decoded = next
	}
	return contracts.ContainsAbsolutePath(value) || contracts.ContainsAbsolutePath(decoded)
}

func isUnsafeScalar(value string) bool {
	return contracts.IsPrivateRef(value) || containsPathDecoded(value)
}

func isDisallowedBrowserKind(kind string) bool {
	trimmed := strings.TrimSpace(kind)
	if trimmed == "" || isUnsafeScalar(trimmed) {
		return true
	}
	return strings.EqualFold(trimmed, "lock_request") || strings.EqualFold(trimmed, "lock-request")
}
