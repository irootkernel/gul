package anchors

import (
	"strings"
	"testing"
)

func TestParseWireRef(t *testing.T) {
	max := "aq:" + strings.Repeat("a", 32) + ":" + strings.Repeat("b", 32) + ":" + strings.Repeat("C", 187)
	for _, raw := range []string{max, "aq:git:commit:abc123", "aq:git:repo:Ab9", "aq:git:worktree:topic"} {
		if got, err := ParseWireRef(raw); got != Ref(raw) || err != nil {
			t.Errorf("ParseWireRef(%q) = %q, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"", max + "C", "aq:git:commit:abc/123", "aq:git:commit:abc123\n"} {
		if got, err := ParseWireRef(raw); got != "" || err == nil {
			t.Errorf("ParseWireRef(%q) = %q, %v", raw, got, err)
		}
	}
}

func TestParseRef(t *testing.T) {
	max := "aq:" + strings.Repeat("a", 32) + ":" + strings.Repeat("b", 32) + ":" + strings.Repeat("C", 187)
	if len(max) != 256 {
		t.Fatalf("max ref fixture has %d bytes", len(max))
	}
	for _, value := range []string{
		max, "aq:aquarium:task:E18-T9", "aq:other:a-b:Ab9._-",
		"aq:git:commit:" + strings.Repeat("a", 40),
		"aq:git:commit:" + strings.Repeat("9", 64),
		"aq:git:repo:" + strings.Repeat("b", 64),
		"aq:git:worktree:" + strings.Repeat("c", 64),
	} {
		if got, err := ParseRef(value); got != Ref(value) || err != nil {
			t.Errorf("ParseRef(%q) = %q, %v", value, got, err)
		}
	}
	for _, value := range []string{
		max + "C", "", " aq:aqua:task:id", "aq:aqua:task:id\n", "aq:aqua:task:id\x00",
		"aq:Other:task:id", "aq:other:Task:id", "aq:other:_task:id", "aq:other:task:_id",
		"aq:other:task:abc/def", "aq:other:task:é", "aq:other:task:abc:def",
		"aq:" + strings.Repeat("a", 33) + ":task:id",
		"aq:other:" + strings.Repeat("x", 33) + ":id",
		"aq:other:task:" + strings.Repeat("x", 188),
		"aq:git:commit:abc123",
		"aq:git:commit:" + strings.Repeat("a", 39),
		"aq:git:commit:" + strings.Repeat("A", 40),
		"aq:git:commit:" + strings.Repeat("g", 64),
		"aq:git:repo:" + strings.Repeat("a", 40),
		"aq:git:worktree:" + strings.Repeat("C", 64),
	} {
		if got, err := ParseRef(value); got != "" || err == nil {
			t.Errorf("invalid ref %q returned %q, %v", value, got, err)
		}
	}
}
