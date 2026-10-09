package controller

import (
	"errors"
	"os"
	"path/filepath"
)

// RefuseFreshDatabase prevents a lost Gul database from silently allocating a
// new installation beside retained credentials. It only observes directory
// metadata, never reads or repairs any carrier.
func RefuseFreshDatabase(database, home string) error {
	info, err := os.Lstat(database)
	if err == nil && info.Size() > 0 {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if home == "" {
		home, err = os.UserHomeDir()
		if err != nil {
			return err
		}
	}
	if !filepath.IsAbs(home) {
		return errors.New("invalid provider HOME")
	}
	root := filepath.Join(home, ".dolgorae", "controller-carriers", "gul")
	if _, err = os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("restore the Gul database before using retained carrier directories")
}
