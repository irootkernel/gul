package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/dolgoraev2"
)

const maxRoleInstructionsBytes = 64 << 10 // 64 KiB

var roleNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// SaveRoleParams carries validated workspace Role authoring inputs.
type SaveRoleParams struct {
	WorkspaceID    string
	Name           string
	Driver         string
	Model          string
	Effort         string
	Access         string
	ApprovalPolicy string
	Instructions   string
}

func ValidRoleName(name string) bool {
	return roleNamePattern.MatchString(name)
}

func (e *Engine) resolveWorkspacePath(ctx context.Context, subject, workspaceID string) (string, error) {
	if workspaceID == "" {
		return "", nil
	}
	if e.Meta == nil {
		return "", ErrUnavailable
	}
	ws, err := e.Meta.WorkspaceByID(ctx, subject, workspaceID)
	if err != nil {
		return "", ErrNotFound
	}
	return ws.CanonicalRoot, nil
}

func (e *Engine) ListRoles(ctx context.Context, subject, workspaceID string) ([]dolgoraev2.RoleSummary, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return nil, err
	}
	if e.Client == nil {
		return nil, ErrUnavailable
	}
	wsPath, err := e.resolveWorkspacePath(ctx, subject, workspaceID)
	if err != nil {
		return nil, err
	}
	roles, err := e.Client.ListRoles(ctx, wsPath)
	if err != nil {
		return nil, mapAPIError(err)
	}
	return roles, nil
}

func (e *Engine) GetRole(ctx context.Context, subject, workspaceID, name string) (dolgoraev2.RoleDetail, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return dolgoraev2.RoleDetail{}, err
	}
	if e.Client == nil {
		return dolgoraev2.RoleDetail{}, ErrUnavailable
	}
	if !ValidRoleName(name) {
		return dolgoraev2.RoleDetail{}, ErrInvalid
	}
	wsPath, err := e.resolveWorkspacePath(ctx, subject, workspaceID)
	if err != nil {
		return dolgoraev2.RoleDetail{}, err
	}
	detail, err := e.Client.GetRole(ctx, name, wsPath)
	if err != nil {
		return dolgoraev2.RoleDetail{}, mapAPIError(err)
	}
	return detail, nil
}

// SaveWorkspaceRole atomically writes a validated Role Markdown file under
// <workspace>/.dolgorae/roles/<name>.md, refusing symlinks or path escapes,
// and reloads the parsed Role through Dolgorae v2.
func (e *Engine) SaveWorkspaceRole(ctx context.Context, subject string, p SaveRoleParams) (dolgoraev2.RoleDetail, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return dolgoraev2.RoleDetail{}, err
	}
	if e.Meta == nil {
		return dolgoraev2.RoleDetail{}, ErrUnavailable
	}
	if p.WorkspaceID == "" || !ValidRoleName(p.Name) {
		return dolgoraev2.RoleDetail{}, ErrInvalid
	}
	switch p.Driver {
	case "", "codex-app", "claude-wire", "agy-acp":
	default:
		return dolgoraev2.RoleDetail{}, ErrInvalid
	}
	if len(p.Model) > 128 || strings.ContainsAny(p.Model, "\r\n\x00") {
		return dolgoraev2.RoleDetail{}, ErrInvalid
	}
	switch p.Effort {
	case "", "low", "medium", "high", "xhigh", "max":
	default:
		return dolgoraev2.RoleDetail{}, ErrInvalid
	}
	access := p.Access
	if access == "" {
		access = "read_only"
	}
	if access != "read_only" && access != "workspace_write" {
		return dolgoraev2.RoleDetail{}, ErrInvalid
	}
	policy := p.ApprovalPolicy
	if policy == "" {
		policy = "interactive"
	}
	if policy != "interactive" && policy != "auto_deny" && policy != "auto_approve_scoped" {
		return dolgoraev2.RoleDetail{}, ErrInvalid
	}
	if !utf8.ValidString(p.Instructions) || len(p.Instructions) > maxRoleInstructionsBytes || strings.ContainsRune(p.Instructions, '\x00') || strings.TrimSpace(p.Instructions) == "" {
		return dolgoraev2.RoleDetail{}, ErrInvalid
	}

	ws, err := e.Meta.WorkspaceByID(ctx, subject, p.WorkspaceID)
	if err != nil {
		return dolgoraev2.RoleDetail{}, ErrNotFound
	}
	wsRoot := filepath.Clean(ws.CanonicalRoot)
	rootHandle, err := os.OpenRoot(wsRoot)
	if err != nil {
		return dolgoraev2.RoleDetail{}, ErrUnavailable
	}
	defer rootHandle.Close()

	dotRoot, err := openOrCreateContainedSubdir(rootHandle, ".dolgorae")
	if err != nil {
		return dolgoraev2.RoleDetail{}, err
	}
	defer dotRoot.Close()

	rolesRoot, err := openOrCreateContainedSubdir(dotRoot, "roles")
	if err != nil {
		return dolgoraev2.RoleDetail{}, err
	}
	defer rolesRoot.Close()

	target := p.Name + ".md"
	if fi, err := rolesRoot.Lstat(target); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return dolgoraev2.RoleDetail{}, ErrInvalid
		}
		if existing, rerr := rolesRoot.ReadFile(target); rerr == nil && hasPreservedOutputSchema(string(existing)) {
			return dolgoraev2.RoleDetail{}, ErrInvalid
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return dolgoraev2.RoleDetail{}, ErrInvalid
	}

	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return dolgoraev2.RoleDetail{}, ErrUnavailable
	}
	tmpName := ".role-" + hex.EncodeToString(rnd[:]) + ".tmp"
	content := renderRoleMarkdown(p.Name, p.Driver, p.Model, p.Effort, access, policy, p.Instructions)
	tmp, err := rolesRoot.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return dolgoraev2.RoleDetail{}, ErrUnavailable
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = rolesRoot.Remove(tmpName)
		}
	}()
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return dolgoraev2.RoleDetail{}, ErrUnavailable
	}
	if err := tmp.Close(); err != nil {
		return dolgoraev2.RoleDetail{}, ErrUnavailable
	}
	if err := rolesRoot.Rename(tmpName, target); err != nil {
		return dolgoraev2.RoleDetail{}, ErrUnavailable
	}
	cleanupTmp = false

	if e.Client != nil {
		detail, err := e.Client.GetRole(ctx, p.Name, wsRoot)
		if err != nil {
			return dolgoraev2.RoleDetail{}, mapAPIError(err)
		}
		return detail, nil
	}
	var drv, mod, eff *string
	if p.Driver != "" {
		v := p.Driver
		drv = &v
	}
	if p.Model != "" {
		v := p.Model
		mod = &v
	}
	if p.Effort != "" {
		v := p.Effort
		eff = &v
	}
	return dolgoraev2.RoleDetail{
		RoleSummary: dolgoraev2.RoleSummary{
			Name:           p.Name,
			Source:         "workspace",
			Driver:         drv,
			Model:          mod,
			Effort:         eff,
			Access:         access,
			ApprovalPolicy: policy,
		},
		Instructions: strings.TrimSpace(p.Instructions),
	}, nil
}

func openOrCreateContainedSubdir(parent *os.Root, name string) (*os.Root, error) {
	if fi, err := parent.Lstat(name); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return nil, ErrInvalid
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := parent.Mkdir(name, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, ErrUnavailable
		}
		if fi, lerr := parent.Lstat(name); lerr != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return nil, ErrInvalid
		}
	} else {
		return nil, ErrInvalid
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, ErrInvalid
	}
	return child, nil
}

func hasPreservedOutputSchema(raw string) bool {
	trimmed := strings.TrimPrefix(raw, "\ufeff")
	if !strings.HasPrefix(trimmed, "---\n") && !strings.HasPrefix(trimmed, "---\r\n") {
		return false
	}
	rest := trimmed[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return false
	}
	frontmatter := rest[:end]
	for _, line := range strings.Split(frontmatter, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "output_schema:") {
			return true
		}
	}
	return false
}

func renderRoleMarkdown(name, driver, model, effort, access, policy, instructions string) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", strconv.Quote(name))
	if driver != "" {
		fmt.Fprintf(&b, "driver: %s\n", strconv.Quote(driver))
	}
	if model != "" {
		fmt.Fprintf(&b, "model: %s\n", strconv.Quote(model))
	}
	if effort != "" {
		fmt.Fprintf(&b, "effort: %s\n", strconv.Quote(effort))
	}
	fmt.Fprintf(&b, "access: %s\n", strconv.Quote(access))
	fmt.Fprintf(&b, "approval_policy: %s\n", strconv.Quote(policy))
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(instructions))
	b.WriteString("\n")
	return b.String()
}
