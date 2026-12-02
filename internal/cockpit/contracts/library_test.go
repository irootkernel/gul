package contracts

import (
	"slices"
	"testing"
)

func TestLibraryOriginsRejectCollisionAndSeparateIngress(t *testing.T) {
	const desktop = "http://127.0.0.1:18400"
	const remote = "https://reader.example.ts.net:9443"
	const loopbackTLS = "https://127.0.0.1:17423"
	reserved := []string{"http://127.0.0.1:17425", "https://shell.example.ts.net", loopbackTLS}
	published := []string{remote, desktop, "https://localhost:8443", remote}
	for _, local := range []bool{false, true} {
		want := remote
		if local {
			want = desktop
		}
		got, err := LibraryOrigins(published, reserved, local)
		if err != nil || !slices.Equal(got, []string{want}) {
			t.Fatalf("local=%t origins=%v error=%v", local, got, err)
		}
	}
	for _, unsafe := range []string{"http://127.0.0.1:017425", "https://SHELL.EXAMPLE.TS.NET:443", loopbackTLS,
		"https://127.1:9443", "https://reader.example.ts.net/extra", "https://user@reader.example.ts.net:9443",
		"https://reader.example.ts.net#", "https://reader.example.ts.net?"} {
		if _, err := LibraryOrigins([]string{unsafe}, reserved, false); err == nil {
			t.Errorf("unsafe published origin accepted: %q", unsafe)
		}
	}
	if _, _, ok := LibraryHandoff(remote, remote+"/__haeryong/handoff", []string{remote}); !ok {
		t.Fatal("published renderer handoff was denied")
	}
	for _, target := range []string{loopbackTLS + "/__haeryong/handoff", remote + "/other", remote + "/__haeryong/handoff?secret=x", remote + "/__haeryong/handoff#x"} {
		if _, _, ok := LibraryHandoff(remote, target, []string{remote}); ok {
			t.Errorf("unsafe handoff accepted: %q", target)
		}
	}
}
