package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"html"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

//go:embed dist
var embedded embed.FS

var assets = mustSub(embedded, "dist")

var assetDigests = bundleDigests()

func bundleDigests() map[string]string {
	data, err := fs.ReadFile(assets, "bundle-manifest.json")
	if err != nil {
		panic(err)
	}
	var manifest struct {
		Files []struct{ Path, SHA256 string }
	}
	if err = json.Unmarshal(data, &manifest); err != nil {
		panic(err)
	}
	digests := map[string]string{}
	for _, f := range manifest.Files {
		digests[f.Path] = f.SHA256
	}
	sum := sha256.Sum256(data)
	digests["bundle-manifest.json"] = hex.EncodeToString(sum[:])
	return digests
}

func acceptsGzip(header string) bool {
	for _, entry := range strings.Split(header, ",") {
		parts := strings.Split(strings.TrimSpace(entry), ";")
		if parts[0] != "gzip" {
			continue
		}
		allowed := true
		for _, p := range parts[1:] {
			if q, ok := strings.CutPrefix(strings.TrimSpace(p), "q="); ok {
				weight, err := strconv.ParseFloat(q, 64)
				allowed = err == nil && weight > 0 && weight <= 1
			}
		}
		if allowed {
			return true
		}
	}
	return false
}

const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; worker-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// Assets returns the one checked frontend bundle used by every delivery host.
func Assets() fs.FS {
	return assets
}

// BrowserHandler serves public checked assets. The shared host authenticates
// every RPC; these files contain no user state.
func BrowserHandler() http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Cache-Control", "no-cache")
		response.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		response.Header().Set("X-Content-Type-Options", "nosniff")
		if request.Method != http.MethodGet && request.Method != http.MethodHead {
			response.Header().Set("Allow", "GET, HEAD")
			http.Error(response, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}

		name := strings.TrimPrefix(path.Clean(request.URL.Path), "/")
		if name == "." || name == "" {
			name = "index.html"
		}
		content, err := fs.ReadFile(Assets(), name)
		if err != nil && isSPAFallback(request.URL.Path, name) {
			name = "index.html"
			content, err = fs.ReadFile(Assets(), name)
		}
		if err != nil {
			http.NotFound(response, request)
			return
		}

		if name == "index.html" && (request.URL.Path == "/cockpit/library" || strings.HasPrefix(request.URL.Path, "/cockpit/library/")) {
			response.Header().Set("Referrer-Policy", "no-referrer")
		}
		response.Header().Set("Content-Type", contentType(name))
		variant := name
		if _, ok := assetDigests[name+".gz"]; ok {
			response.Header().Set("Vary", "Accept-Encoding")
			if acceptsGzip(request.Header.Get("Accept-Encoding")) {
				compressed, e := fs.ReadFile(assets, name+".gz")
				if e == nil {
					content = compressed
					variant = name + ".gz"
					response.Header().Set("Content-Encoding", "gzip")
				}
			}
		}
		response.Header().Set("ETag", `"`+assetDigests[variant]+`"`)
		http.ServeContent(response, request, name, time.Time{}, bytes.NewReader(content))
	})
}

// LibraryDocument serves the checked entry point with this response's
// independently verified origin set. No viewer policy is shared with assets.
func LibraryDocument(w http.ResponseWriter, origins []string, key, returnOrigin string, scopes ...string) {
	content, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		http.Error(w, "Library document unavailable", http.StatusServiceUnavailable)
		return
	}
	sources := "'none'"
	if len(origins) != 0 {
		sources = strings.Join(origins, " ")
	}
	policy := strings.Replace(contentSecurityPolicy, "form-action 'none'", "form-action "+sources+"; frame-src "+sources, 1)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", policy)
	w.Header().Set("Content-Type", contentType("index.html"))
	// The renderer authenticates the handoff form by its Origin.
	w.Header().Set("Referrer-Policy", "strict-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	meta := `<meta name="gul-library-origins" content="` + html.EscapeString(key) + `">` +
		`<meta name="gul-library-return" content="` + html.EscapeString(returnOrigin) + `">` +
		`<meta name="gul-library-workspaces" content="` + html.EscapeString(strings.Join(scopes, " ")) + `">`
	_, _ = w.Write(bytes.Replace(content, []byte("</head>"), []byte(meta+"</head>"), 1))
}

func isSPAFallback(rawPath, name string) bool {
	for _, seg := range strings.Split(rawPath, "/") {
		if seg == ".." {
			return false
		}
	}
	if name == "manifest.webmanifest" || name == "sw.js" || name == "bundle-manifest.json" ||
		name == "_gul/library-save" || strings.HasPrefix(name, "_gul/library-save/") ||
		strings.HasPrefix(name, "assets/") || strings.HasPrefix(name, "icons/") ||
		strings.HasPrefix(name, "icon-") || strings.HasPrefix(name, "favicon") {
		return false
	}
	if path.Ext(name) == "" {
		return true
	}
	return strings.HasPrefix(name, "s/") || strings.HasPrefix(name, "w/")
}

func contentType(name string) string {
	switch path.Ext(name) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".webmanifest":
		return "application/manifest+json"
	case ".png":
		return "image/png"
	case ".json":
		return "application/json"
	default:
		return "application/octet-stream"
	}
}

func mustSub(root fs.FS, directory string) fs.FS {
	sub, err := fs.Sub(root, directory)
	if err != nil {
		panic(err)
	}
	return sub
}
