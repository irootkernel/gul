package fixturerenderer

import (
	"bytes"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/delivery/api"
)

//go:embed viewer.js
var loader []byte

//go:embed page.html
var pageHTML string

var pageTemplate = template.Must(template.New("artifact").Parse(pageHTML))

const deliveryCookiePrefix = "hyr_view_" + VersionID + "_"

func (f *Fixture) Renderer(origin, shell string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path == "/__haeryong/handoff" && r.Method == http.MethodPost {
			f.handoff(w, r, origin, shell)
			return
		}
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/lib-viewer.js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			_, _ = w.Write(loader)
			return
		}
		page := strings.TrimPrefix(r.URL.Path, "/")
		if !contracts.LibraryPage(page) {
			http.NotFound(w, r)
			return
		}
		f.mu.Lock()
		version := VersionID
		if origin == f.mapped[0] || origin == f.mapped[1] {
			version = MappedVersionID
		}
		f.mu.Unlock()
		if topLevelNavigation(r) && strings.HasSuffix(page, ".html") {
			redirectDocument(w, shell, page, version)
			return
		}
		f.mu.Lock()
		if _, err := r.Cookie(api.SessionCookie); err == nil && r.TLS != nil {
			f.counts.SharedCookie = true
		}
		var allowed bool
		for _, cookie := range r.Cookies() {
			id, ok := strings.CutPrefix(cookie.Name, deliveryCookiePrefix)
			if !ok {
				continue
			}
			d := f.sessions[id]
			if d != nil && d.active && d.origin == origin && time.Now().Before(d.lease) &&
				d.cookie != "" && subtle.ConstantTimeCompare([]byte(d.cookie), []byte(cookie.Value)) == 1 {
				allowed = true
				break
			}
		}
		f.mu.Unlock()
		if !allowed {
			http.Error(w, "fixture render lease unavailable", http.StatusGone)
			return
		}
		if page == "card.svg" {
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg" width="160" height="80"><text x="10" y="25">Fixture card</text></svg>`)
			return
		}
		var out bytes.Buffer
		if pageTemplate.Execute(&out, map[string]string{"Document": DocumentID, "Version": version, "Page": page, "Shell": shell}) != nil {
			http.Error(w, "fixture page unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(out.Bytes())
	})
}

func (f *Fixture) handoff(w http.ResponseWriter, r *http.Request, origin, shell string) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	origins := r.Header.Values("Origin")
	uri, valid := artifactURL(r.URL.Query().Get("page"))
	if !valid || len(origins) != 1 || origins[0] != shell || r.ParseForm() != nil || len(r.PostForm["secret"]) != 1 {
		http.Error(w, "invalid fixture handoff", http.StatusForbidden)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, err := r.Cookie(api.SessionCookie); err == nil && r.TLS != nil {
		f.counts.SharedCookie = true
	}
	secret := r.PostFormValue("secret")
	for id, d := range f.sessions {
		if d.secret == "" || d.secret != secret || d.origin != origin || d.shell != shell || !d.active ||
			!time.Now().Before(d.handoffExpires) || !time.Now().Before(d.lease) {
			continue
		}
		d.secret = ""
		d.cookie = auth.NewSecret()
		f.counts.Handoffs++
		http.SetCookie(w, &http.Cookie{Name: deliveryCookiePrefix + id, Value: d.cookie, Path: "/", HttpOnly: true,
			Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, uri.String(), http.StatusSeeOther)
		return
	}
	http.Error(w, "fixture handoff refused", http.StatusForbidden)
}

func topLevelNavigation(r *http.Request) bool {
	dest, mode := r.Header.Get("Sec-Fetch-Dest"), r.Header.Get("Sec-Fetch-Mode")
	if dest != "" || mode != "" {
		return dest == "document" && mode == "navigate"
	}
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		return false
	}
	for _, c := range r.Cookies() {
		if strings.HasPrefix(c.Name, deliveryCookiePrefix) {
			return false
		}
	}
	return true
}

func redirectDocument(w http.ResponseWriter, shell, page, version string) {
	route, _ := json.Marshal(shell + contracts.LibraryLogicalPrefix + DocumentID + "/" + version)
	entry, _ := json.Marshal(page)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Library Reader</title><script>
((base,page)=>{const q=new URLSearchParams();q.set("page",page);
if(location.search.length>1)q.set("page_query",location.search.slice(1));
if(location.hash.length>1)q.set("page_fragment",location.hash.slice(1));
location.replace(base+"?"+q.toString());})(%s,%s)</script>`, route, entry)
}
