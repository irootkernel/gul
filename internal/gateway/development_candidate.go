package gateway

import (
	"os"
	"os/user"
	"path/filepath"
	"syscall"
)

// FixedH3Candidate selects one unpublished image. It never replaces the released
// provider pin or accepts a caller-supplied digest.
const FixedH3Candidate = "dolgorae-epic021-h3"
const FixedH3Commit = "c64e614906184f19681181c0fe3824030b008bee"
const FixedH3SHA256 = "2874da9c6e1125554742bbd16c84f42ae9c2e031e21dbca5959d4020c9e57044"

// ValidateDevelopmentCandidate is admission, not permission to execute native
// work. test-live additionally checks the approved private roots and native HOME.
func ValidateDevelopmentCandidate(selection, home string) error {
	if selection != FixedH3Candidate || !developmentCandidates {
		return ErrIdentity
	}
	if !filepath.IsAbs(home) || filepath.Clean(home) != home {
		return ErrIdentity
	}
	resolved, err := filepath.EvalSymlinks(home)
	if err != nil || resolved != home {
		return ErrIdentity
	}
	info, err := os.Lstat(home)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return ErrIdentity
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) {
		return ErrIdentity
	}
	account, err := user.Current()
	if err != nil {
		return ErrIdentity
	}
	accountHome, err := filepath.EvalSymlinks(account.HomeDir)
	if err != nil {
		return ErrIdentity
	}
	if home == accountHome {
		return validateDisposableAccount(home, os.Getuid())
	}
	return nil
}

func (g *Gateway) executableDigest(home string) (string, error) {
	if g.config.DevelopmentCandidate == "" {
		return releasedExecutableDigest(), nil
	}
	if g.config.Home == "" || g.config.Executable == "" ||
		!filepath.IsAbs(g.config.Executable) ||
		ValidateDevelopmentCandidate(g.config.DevelopmentCandidate, home) != nil {
		return "", ErrIdentity
	}
	return FixedH3SHA256, nil
}
