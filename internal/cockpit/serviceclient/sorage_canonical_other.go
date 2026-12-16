//go:build !darwin

package serviceclient

import "path/filepath"

const isDarwin = false

func descriptorPathFD(int) (string, error) {
	return "", nil
}

func canonicalExistingPath(target string) (string, error) {
	return filepath.EvalSymlinks(target)
}
