package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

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

func defaultLibraryPort(release bool) int {
	if release {
		return host.DefaultLibraryPort
	}
	return 17426
}

func developmentPortAllowed(port int) bool {
	return port > 0 && port <= 65535 && port != host.DefaultPort && port != host.DefaultLibraryPort
}

func guardDevelopment(home, data string, port int, release bool) error {
	if release {
		return nil
	}
	if !filepath.IsAbs(data) || filepath.Clean(data) != data || !developmentPortAllowed(port) {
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
	selected, production = strings.ToLower(selected), strings.ToLower(production)
	rel, err := filepath.Rel(production, selected)
	if err != nil || rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errDevelopmentState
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
