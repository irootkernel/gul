package main

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/rootkernel/gul/internal/gateway"
	"github.com/rootkernel/gul/internal/host"
)

var errDevelopmentState = errors.New("development builds refuse production data and port; use Gul-dev and an isolated port")

func commandDefaults(home string, release bool) (string, int, string) {
	name, port := "Gul-dev", 17424
	if release {
		name, port = "Gul", host.DefaultPort
	}
	return filepath.Join(home, "Library", "Application Support", name), port,
		filepath.Join(home, "Library", "Logs", name)
}

func guardDevelopment(home, data string, port int, release bool) error {
	if release {
		return nil
	}
	if !filepath.IsAbs(data) || filepath.Clean(data) != data || port < 1 || port > 65535 || port == host.DefaultPort {
		return errDevelopmentState
	}
	return guardDataOutside(data, filepath.Join(home, "Library", "Application Support", "Gul"))
}

func guardDataOutside(data, production string) error {
	selected, err := resolveFutureDirectory(data)
	if err != nil {
		return errDevelopmentState
	}
	production, err = resolveFutureDirectory(production)
	if err != nil {
		return errDevelopmentState
	}
	// Include case aliases on the supported macOS filesystems and descendants.
	selected, production = strings.ToLower(selected), strings.ToLower(production)
	rel, err := filepath.Rel(production, selected)
	if err != nil || rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errDevelopmentState
	}
	return nil
}

// Only the pinned successor may explicitly qualify a private desktop owner.
func guardCandidateCommand(mode string, release bool, selection, providerHome, executable, data, defaultData, tailnet string) error {
	if selection == "" {
		if providerHome != "" {
			return gateway.ErrIdentity
		}
		return nil
	}
	modeAllowed := mode == "serve" || mode == "desktop" && selection == gateway.Codex169Candidate
	if release && selection != gateway.FixedH3Candidate && selection != gateway.Codex169Candidate && selection != gateway.FinalCodex169Candidate && selection != gateway.StartupQuiescenceCandidate && selection != gateway.PreviousH3ReleaseCandidate && selection != gateway.H3ReleaseCandidate || !modeAllowed || data == defaultData || tailnet != "" ||
		!filepath.IsAbs(executable) || filepath.Clean(executable) != executable {
		return gateway.ErrIdentity
	}
	return gateway.ValidateDevelopmentCandidate(selection, providerHome)
}

// Both command passes apply this independently of the build-selected defaults.
func guardCandidateIsolation(selection, home, data, defaultData string, port int) error {
	if selection == "" {
		return nil
	}
	if !filepath.IsAbs(home) || !filepath.IsAbs(defaultData) || filepath.Clean(defaultData) != defaultData ||
		guardDevelopment(home, data, port, false) != nil || guardDataOutside(data, defaultData) != nil {
		return gateway.ErrIdentity
	}
	account, err := user.Current()
	if err != nil {
		return gateway.ErrIdentity
	}
	actualHome, err := filepath.EvalSymlinks(account.HomeDir)
	if err != nil || !filepath.IsAbs(actualHome) || guardDevelopment(actualHome, data, port, false) != nil {
		return gateway.ErrIdentity
	}
	return nil
}

func resolveFutureDirectory(path string) (string, error) {
	var suffix []string
	for {
		_, err := os.Lstat(path)
		if err == nil {
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return "", err
			}
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) || path == filepath.Dir(path) {
			return "", err
		}
		suffix = append(suffix, filepath.Base(path))
		path = filepath.Dir(path)
	}
}
