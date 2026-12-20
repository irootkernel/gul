package fixturerenderer

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
)

//go:embed viewer.js
var loader []byte

//go:embed page.html
var pageHTML string

var pageTemplate = template.Must(template.New("artifact").Parse(pageHTML))

func (f *Fixture) Renderer(origin, shell string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == contracts.RenderLoaderPath {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			if r.Method == http.MethodGet {
				_, _ = w.Write(loader)
			}
			return
		}
		kind, token, page, ok := contracts.ParseRenderProxyPath(r.URL.EscapedPath())
		if !ok || (kind != "version" && kind != "draft") {
			http.NotFound(w, r)
			return
		}
		if page == "" {
			page = "index.html"
		}
		if topLevelNavigation(r) {
			w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox; frame-ancestors 'none'")
			http.Error(w, "render document cannot open top-level", http.StatusForbidden)
			return
		}
		f.mu.Lock()
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Gul-Library-Grant") != "" {
			f.counts.SharedCookie = true
		}
		activeShell := shell
		if activeShell == "" {
			activeShell = r.Header.Get("Aquarium-Shell-Origin")
		}
		d := f.tokens[sha256Hex(token)]
		allowed := d != nil && d.active && !d.closed && time.Now().Before(d.lease) &&
			(d.origin == "" || d.origin == origin) && (d.shell == "" || d.shell == activeShell)
		sessionID := ""
		version := VersionID
		if d != nil {
			sessionID = ""
			for id, s := range f.sessions {
				if s == d {
					sessionID = id
					break
				}
			}
			if d.version != "" {
				version = d.version
			}
		}
		f.mu.Unlock()
		if !allowed {
			http.Error(w, "fixture render lease unavailable", http.StatusGone)
			return
		}
		if page == "card.svg" {
			w.Header().Set("Content-Type", "image/svg+xml")
			if r.Method == http.MethodGet {
				_, _ = fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg" width="160" height="80"><text x="10" y="25">Fixture card</text></svg>`)
			}
			return
		}
		if page == "nested.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if r.Method == http.MethodGet {
				_, _ = fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><p id="nested-ready">Nested child content</p>`)
			}
			return
		}
		var out bytes.Buffer
		if pageTemplate.Execute(&out, map[string]string{
			"Document": DocumentID, "Version": version, "Page": page, "Shell": activeShell, "Session": sessionID,
		}) != nil {
			http.Error(w, "fixture page unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method == http.MethodGet {
			_, _ = w.Write(out.Bytes())
		}
	})
}

func topLevelNavigation(r *http.Request) bool {
	dest, mode := r.Header.Get("Sec-Fetch-Dest"), r.Header.Get("Sec-Fetch-Mode")
	if dest != "" || mode != "" {
		return dest == "document" && mode == "navigate"
	}
	return false
}
