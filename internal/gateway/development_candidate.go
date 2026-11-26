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

// Codex169Candidate is the separately approved isolated creation-policy checkpoint.
const Codex169Candidate = "dolgorae-codex169-28b7f743"
const Codex169Commit = "28b7f74377c31b0655468e08d238eeffb9d6dfee"
const Codex169SHA256 = "416e579b5ecbcaf51573a45a87b8a52d854ee1de47990f097356c1a3c3a20f6b"

// StartRecoveryCandidate is the isolated successor that adds Start reconciliation.
const StartRecoveryCandidate = "dolgorae-start-recovery-9395794e38ea"
const StartRecoverySHA256 = "bd546ce71f080352817edeaae6074676f4be2d9945a63f85e592013f5cb5f0e3"

// StartupAncestryCandidate includes the startup census and v4 membership fixes.
const StartupAncestryCandidate = "dolgorae-startup-ancestry-profile-v4-c87bb616bdd4"
const StartupAncestrySHA256 = "df6211ef58e6a23e4224a4300a068d37e3245ab43f65276d2bd1e7346223ee9a"

// StartupOwnershipCandidate supplies the verified startup ownership local build.
const StartupOwnershipCandidate = "dolgorae-startup-ownership-177a42b3b695"
const StartupOwnershipSHA256 = "177a42b3b69563a7eae9bfa067412adcb992c08942880594d346415a36c5cd81"

// FinalCodex169Candidate is Dolgorae's release candidate for Gul E16.
const FinalCodex169Candidate = "dolgorae-gul-e16-close-be172e77f689"
const FinalCodex169SHA256 = "ce76fa928e29ed801305b9e8bd2ffc4396d57949f95362199daf5610d152f706"

// StartupQuiescenceCandidate is the release candidate with the dedicated startup fix.
const StartupQuiescenceCandidate = "dolgorae-gul-e16-startup-cb10d05f4e1b"
const StartupQuiescenceSHA256 = "cb10d05f4e1b1e075c13dd5e7d0ea123eba6e982e1ff4480162b281c33bea1d0"

// PreviousH3ReleaseCandidate retains the prior effort-override H3 baseline for upgrade comparison.
const PreviousH3ReleaseCandidate = "dolgorae-gul-e16-h3-8fb6a3578ae3"
const PreviousH3ReleaseCommit = "4e7f7d12c4fe93f51bd342c17b8e30b2612a5c44"
const PreviousH3ReleaseSHA256 = "8fb6a3578ae3719cf69acbb218d4ae2b1caff8fee60353846233aff79fbd532c"

// H3ReleaseCandidate is the EPIC-024 / TASK-098 Dolgorae v0.1.4 H3 release candidate.
const H3ReleaseCandidate = "dolgorae-gul-e16-h3-3d3355e8481e"
const H3ReleaseCommit = "4d69005fee698e96d2f5a879189d8f359ed24f2f"
const H3ReleaseSHA256 = "3d3355e8481e08c014409b7369d0e730f885a1ee75abd96efa7e0f7e1fefd017"

func developmentCandidateDigest(selection string) (string, bool) {
	switch selection {
	case FixedH3Candidate:
		return FixedH3SHA256, true
	case CurrentQualificationCandidate:
		return CurrentQualificationSHA256, true
	case NativeSpecialistCandidate:
		return NativeSpecialistSHA256, true
	case Codex169Candidate:
		return Codex169SHA256, true
	case StartRecoveryCandidate:
		return StartRecoverySHA256, true
	case StartupAncestryCandidate:
		return StartupAncestrySHA256, true
	case StartupOwnershipCandidate:
		return StartupOwnershipSHA256, true
	case FinalCodex169Candidate:
		return FinalCodex169SHA256, true
	case StartupQuiescenceCandidate:
		return StartupQuiescenceSHA256, true
	case PreviousH3ReleaseCandidate:
		return PreviousH3ReleaseSHA256, true
	case H3ReleaseCandidate:
		return H3ReleaseSHA256, true
	default:
		return "", false
	}
}

// ValidateDevelopmentCandidate is admission, not permission to execute native
// work. test-live additionally checks the approved private roots and native HOME.
// Release builds retain the explicit fixed-H3 and approved Codex169 profiles.
func ValidateDevelopmentCandidate(selection, home string) error {
	if _, known := developmentCandidateDigest(selection); !known || !developmentCandidates && selection != FixedH3Candidate && selection != Codex169Candidate && selection != StartRecoveryCandidate && selection != StartupAncestryCandidate && selection != StartupOwnershipCandidate && selection != FinalCodex169Candidate && selection != StartupQuiescenceCandidate && selection != PreviousH3ReleaseCandidate && selection != H3ReleaseCandidate {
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
