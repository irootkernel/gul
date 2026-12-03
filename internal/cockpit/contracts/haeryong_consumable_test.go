package contracts

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestHaeryongConsumablePins(t *testing.T) {
	root := "../../../frontend/vendor/haeryong-k2/consumable"
	names := []string{"index.d.ts", "index.mjs", "manifest.json", "screens.css", "screens.json"}
	expected := []string{
		"3290fd084e869ff19dfd7843b3ddbd830de1a249957c45783c6bab9ad676a736",
		"3dfbddb502964bcd8f0f706fb2d073b00cda522213fa66d0502945736c931ba0",
		"44fb005c74122a7a1534c641bf6aeb454fbf0bb58b6efb63f3a91c2114a4621a",
		"16caa5c1917673f81189eb8ae1c8caf7978e6f0420ad5520129985cfeaffdd8f",
		"35958aa974920790aedd98598262a24bd27c04527a90228083ca0fab626232bf",
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != len(names) {
		t.Fatalf("K2 inventory: %v", err)
	}
	sum := sha256.New()
	var manifest map[string]any
	for i, name := range names {
		if files[i].Name() != name || !files[i].Type().IsRegular() {
			t.Fatalf("K2 file %s differs", name)
		}
		raw, err := os.ReadFile(filepath.Join(root, name))
		digest := fmt.Sprintf("%x", sha256.Sum256(raw))
		if err != nil || digest != expected[i] {
			t.Fatalf("K2 input pin %s: %v", name, err)
		}
		if name == "manifest.json" {
			manifest, err = RequestObject(raw)
			if err != nil {
				t.Fatal(err)
			}
		} else {
			fmt.Fprintf(sum, "%s\x00%s\n", name, digest)
		}
	}
	build := fmt.Sprintf("sha256:%x", sum.Sum(nil))
	if build != "sha256:c299906fed2f448ed40a9fbd5bdfc72de2d1f58e35a22b815caf55327fca5a03" ||
		manifest["build_sha256"] != build || manifest["interface_sha256"] != "sha256:"+expected[0] ||
		manifest["inputs_digest"] != "b6ee80c0d489325b7eec8df63028f6754bda903023d4117202d8403dc35b9998" {
		t.Fatal("K2 aggregate, interface or input pin drift")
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
