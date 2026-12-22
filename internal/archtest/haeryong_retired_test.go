package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHaeryongK2VendorRetired(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, retired := range []string{
		filepath.Join(root, "frontend", "vendor", "haeryong-k2"),
		filepath.Join(root, "frontend", "scripts", "check-haeryong-consumable.mjs"),
	} {
		if _, err := os.Stat(retired); !os.IsNotExist(err) {
			t.Fatalf("legacy Haeryong K2 vendor artifact must be retired (%s): %v", retired, err)
		}
	}
	err := filepath.WalkDir(filepath.Join(root, "frontend", "src"), func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		if ext := filepath.Ext(path); ext != ".ts" && ext != ".tsx" && ext != ".css" && ext != ".mjs" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(raw)
		for _, forbidden := range []string{"vendor/haeryong-k2", "mountHaeryongScreens", "consumable/screens.css"} {
			if strings.Contains(text, forbidden) {
				t.Errorf("%s still references retired K2 vendor symbol %q", path, forbidden)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
