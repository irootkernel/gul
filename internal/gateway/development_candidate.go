package gateway

import (
	"os"
	"os/user"
	"path/filepath"
	"syscall"
)

// FixedH3Candidate retains the original unpublished H3 selection.
const FixedH3Candidate = "dolgorae-epic021-h3"
const FixedH3Commit = "d40303b4df3a95acf3ba2758e54a46d6d2838e40"
const FixedH3SHA256 = "e676dabc8b6ea2703cdf21003bddf572a5d18be48d53a923525df0bd3b1ead1d"

// CurrentQualificationCandidate selects the committed consumer qualification input.
const CurrentQualificationCandidate = "dolgorae-de8a7fe"
const CurrentQualificationCommit = "de8a7fe0aa17967d5c7e3d0c94c02e60a856efea"
const CurrentQualificationSHA256 = "b1df47bd6332586e9c78ed6e29abaec2b13a0e9bc0d2c5c572abc21b9dde8e6d"

// NativeSpecialistCandidate adds public Primary specialist preparation.
const NativeSpecialistCandidate = "dolgorae-d1de667"
const NativeSpecialistCommit = "d1de667599c7e81832b28ad0e5e8d8edc9a1d724"
const NativeSpecialistSHA256 = "e901cf6b5bc0b6cb59dd92fd68adfb0223a982db10b16ce6329684e9edb9ea29"

func developmentCandidateDigest(selection string) (string, bool) {
	switch selection {
	case FixedH3Candidate:
		return FixedH3SHA256, true
	case CurrentQualificationCandidate:
		return CurrentQualificationSHA256, true
	case NativeSpecialistCandidate:
		return NativeSpecialistSHA256, true
	default:
		return "", false
	}
}

// ValidateDevelopmentCandidate is admission, not permission to execute native
// work. test-live additionally checks the approved private roots and native HOME.
func ValidateDevelopmentCandidate(selection, home string) error {
	if _, known := developmentCandidateDigest(selection); !known || !developmentCandidates {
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
	digest, _ := developmentCandidateDigest(g.config.DevelopmentCandidate)
	return digest, nil
}
