package contracts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHaeryongK2VendorRetired(t *testing.T) {
	for _, retired := range []string{
		"../../../frontend/vendor/haeryong-k2",
		"../../../frontend/scripts/check-haeryong-consumable.mjs",
	} {
		if _, err := os.Stat(retired); !os.IsNotExist(err) {
			t.Fatalf("legacy Haeryong K2 vendor artifact must be retired (%s): %v", retired, err)
		}
	}
	err := filepath.WalkDir("../../../frontend/src", func(path string, d os.DirEntry, walkErr error) error {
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

func TestConsoleLocationPrivacy(t *testing.T) {
	for _, value := range []string{"/Users/private", "%252FUsers%252Fsecret", "x:%252fVolumes%252fdata%", `\u002fUsers\u002fsecret`,
		`(/opt/secret/x)`, `"/private/var/foo"`, `“/other/private”`, `C:\dir\file`, "[%252fnonstandard%252fsecret]",
		"-/opt/secret/file", "foo./etc/passwd", "foo%2e%252fetc%252fpasswd", "/>private", "foo</b>/etc/passwd", `<hr title="-/opt/secret/file" />`,
		"https://example.test/a?token=value", "Bearer%20secret-value", "file:///my-profile", "[ref](https://x.test?a=1&authorization=secret)"} {
		if ConsoleText(value) {
			t.Error("unsafe representation passed")
		}
	}
	for _, value := range []string{"안녕하세요", `<a href="https://example.test">link</a> [mail](mailto:a@example.test)`,
		"Use 100% of the text", "Line<br />break<hr />", `<hr class="separator" />`, "&lt;br /&gt;"} {
		if !ConsoleText(value) {
			t.Errorf("literal text rejected: %q", value)
		}
	}
	for _, value := range []string{"../parent", "/root", "a//b", "C:/work", "%252e%252e%252fprivate", "a\\b", "https://x", "~/private"} {
		if ConsolePage(value) {
			t.Error("unsafe page passed")
		}
	}
	for _, value := range []string{"access=1&access=2", "mode=preview&mode=read", "MODE=preview", "mode=..", "chapter=1&unexpected=two", "token=abcd", "secret=%252fUsers", "page=..", "bad=https://x"} {
		if ConsolePageQuery(value) {
			t.Error("unsafe query passed")
		}
	}
	if !ConsolePage("폴더/index.html") || !ConsolePageQuery("mode=preview&part=a_2") || !ConsoleFragment("sec-1") || ConsoleFragment("region=sec-1") {
		t.Error("valid page tuple rejected")
	}
}

func TestConsoleNavigationFixtures(t *testing.T) {
	raw, err := os.ReadFile("../../../test/acceptance/library/navigation.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Page, Query, Fragment string
		Valid                 bool
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		if valid := ConsolePage(c.Page) && ConsolePageQuery(c.Query) && ConsoleFragment(c.Fragment); valid != c.Valid {
			t.Errorf("navigation fixture %d: got %t, want %t", i, valid, c.Valid)
		}
	}
}
