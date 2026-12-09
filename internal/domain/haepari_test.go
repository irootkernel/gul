package domain

import (
	"strings"
	"testing"
	"time"
)

func TestHaepariCarriersRejectedAsDeclaredEnvironment(t *testing.T) {
	binary := ToolLocator{Kind: LocatorBinary, Path: "/tmp/fixture/tool"}
	sum := ToolPin{Kind: PinDigest, Value: strings.Repeat("a", 64)}
	for _, key := range HaepariCarrierEnvironment {
		for _, value := range []string{"", "literal"} {
			reg := ToolRegistration{ID: ToolPodway, Locator: binary, Pin: sum,
				CLI: &ToolCLI{TargetMode: TargetFlag, TargetFlag: "--worktree", Environment: map[string]string{"PATH": "", key: value}}}
			if err := reg.Validate(); err == nil {
				t.Fatalf("accepted declared carrier %s=%q", key, value)
			}
		}
	}
	// Mulgae's Haepari home is not a carrier and stays declarable.
	reg := ToolRegistration{ID: ToolMulgae, Locator: binary, Pin: ToolPin{Kind: PinSchemaRange, Min: "1"},
		CLI: &ToolCLI{TargetMode: TargetFlag, TargetFlag: "--project-root", Environment: map[string]string{"HAEPARI_HOME": ""}}}
	if err := reg.Validate(); err != nil {
		t.Fatalf("HAEPARI_HOME rejected: %v", err)
	}
}

func TestHaepariIDAndObserverPageQuery(t *testing.T) {
	for _, id := range []string{"job-1", "e26.local", "A", strings.Repeat("a", 128)} {
		if !HaepariID.MatchString(id) {
			t.Errorf("rejected %q", id)
		}
	}
	for _, id := range []string{"", "-job", ".job", "a/b", "a b", strings.Repeat("a", 129), "aq:haepari:x"} {
		if HaepariID.MatchString(id) {
			t.Errorf("accepted %q", id)
		}
	}
	store := NewPageTokens()
	now := time.Now()
	binding := PageBinding{SourceIdentity: "haepari", AccountID: "a", SessionID: "s", Query: HaepariObserverQuery, ProjectionVersion: 1}
	token, err := store.Issue(PageScope{PageBinding: binding, SnapshotID: "install"}, PagePosition{ProviderCursor: "native"}, now, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	page, err := store.Resolve(binding, token, now)
	if err != nil || page.SnapshotID != "install" || page.Position.ProviderCursor != "native" {
		t.Fatalf("page=%+v err=%v", page, err)
	}
}
