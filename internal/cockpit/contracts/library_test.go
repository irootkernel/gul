package contracts

import "testing"

func TestLibraryOriginAndHandoffParsing(t *testing.T) {
	const remote = "https://reader.example.ts.net:9443"
	const loopbackTLS = "https://127.0.0.1:17423"
	if normalized, err := normalizeOrigin("https://READER.EXAMPLE.TS.NET:443"); err != nil || normalized != "https://reader.example.ts.net" {
		t.Fatalf("default HTTPS port or hostname not normalized: %s (%v)", normalized, err)
	}
	for _, unsafe := range []string{"https://127.1:9443", "https://reader.example.ts.net/extra", "https://user@reader.example.ts.net:9443",
		"https://reader.example.ts.net#", "https://reader.example.ts.net?"} {
		if _, err := normalizeOrigin(unsafe); err == nil {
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
