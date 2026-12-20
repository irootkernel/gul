package contracts

import "testing"

func TestLibraryOriginAndRenderProxyParsing(t *testing.T) {
	const loopbackTLS = "https://127.0.0.1:17423"
	if normalized, err := normalizeOrigin("https://READER.EXAMPLE.TS.NET:443"); err != nil || normalized != "https://reader.example.ts.net" {
		t.Fatalf("default HTTPS port or hostname not normalized: %s (%v)", normalized, err)
	}
	if !DesktopLibraryOrigin("http://127.0.0.1:17425") || DesktopLibraryOrigin(loopbackTLS) {
		t.Fatal("DesktopLibraryOrigin did not enforce http://127.0.0.1:<port>")
	}
	for _, unsafe := range []string{"https://127.1:9443", "https://reader.example.ts.net/extra", "https://user@reader.example.ts.net:9443",
		"https://reader.example.ts.net#", "https://reader.example.ts.net?"} {
		if _, err := normalizeOrigin(unsafe); err == nil {
			t.Errorf("unsafe published origin accepted: %q", unsafe)
		}
	}
	tok := "0123456789abcdef0123456789abcdef"
	for _, valid := range []struct {
		path, kind, token, rest string
	}{
		{"/__haeryong/loader.js", "loader", "", ""},
		{"/r/" + tok + "/", "version", tok, ""},
		{"/r/" + tok + "/index.html", "version", tok, "index.html"},
		{"/r/" + tok + "/nested/sub.html", "version", tok, "nested/sub.html"},
		{"/r/" + tok + "/nested/caf%C3%A9.html", "version", tok, "nested/caf%C3%A9.html"},
		{"/r/" + tok + "/my%20page.html", "version", tok, "my%20page.html"},
		{"/rd/" + tok + "/draft.html", "draft", tok, "draft.html"},
	} {
		kind, gotTok, rest, ok := ParseRenderProxyPath(valid.path)
		if !ok || kind != valid.kind || gotTok != valid.token || rest != valid.rest {
			t.Errorf("ParseRenderProxyPath(%q) = (%q,%q,%q,%t)", valid.path, kind, gotTok, rest, ok)
		}
	}
	for _, unsafe := range []string{
		"/__haeryong/handoff",
		"/r/short/index.html",
		"/r/" + tok,
		"/r/" + tok + "/../secret.html",
		"/rd/" + tok + "/dir//index.html",
		"/r/" + tok + "/%2e%2e/secret.html",
		"/r/" + tok + "/%2e/index.html",
		"/r/" + tok + "/a%2fb.html",
		"/r/" + tok + "/a%5cb.html",
		"/r/" + tok + "/%00index.html",
		"/r/" + tok + "/%252e%252e/secret.html",
		"/r/" + tok + "/%ZZ.html",
		"/r/" + tok + "/%FF.html",
		"/r/" + tok + "/%3afoo.html",
		"/rd/bad%2ftok/index.html",
	} {
		if IsRenderProxyPath(unsafe) {
			t.Errorf("unsafe render proxy path accepted: %q", unsafe)
		}
	}
}
