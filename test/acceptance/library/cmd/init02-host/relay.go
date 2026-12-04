package main

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

const fixtureHost = "gul-e21.fixture.ts.net"

var providerCalls = []string{
	"post-drafts-id-retry", "post-generations", "post-jobs-id-resume", "post-scans", "post-versions-id-questions",
}

var localWrites = strings.Fields(
	"configuration-plan-create configuration-plan-commit lifecycle-plan-create lifecycle-plan-commit " +
		"delete-annotations-id patch-annotations-id post-versions-id-annotations put-documents-id-revisit " +
		"put-versions-id-review put-versions-id-reading-position put-versions-id-page-position " +
		"put-versions-id-reader-preference post-jobs-id-cancel post-uploads upload-entry-put " +
		"post-uploads-id-complete post-uploads-id-abandon post-imports")

var reads = strings.Fields(
	"library-capabilities library-status library-documents library-document library-versions library-version " +
		"library-projects library-files library-file library-search library-review library-revisit library-annotations " +
		"get-configuration get-annotations-id get-annotations-id-body get-annotations-id-history get-lifecycle-plans-id " +
		"get-versions-id-review-history get-versions-id-reader-preference get-versions-id-page-position " +
		"get-versions-id-reading-position get-versions-id-metadata get-versions-id-references " +
		"get-versions-id-references-resolve get-versions-id-related get-versions-id-backlinks " +
		"get-versions-id-render-bootstrap get-uploads-id get-uploads-id-ranges get-jobs get-jobs-id " +
		"get-jobs-id-maintenance-report get-trash operation-outcome events")

type route struct {
	id, method string
	pattern    *regexp.Regexp
	permitted  bool
}

type relayCounts struct {
	Attempted         map[string]int `json:"attempted"`
	Forwarded         map[string]int `json:"forwarded"`
	Responses         map[string]int `json:"acknowledged"`
	Rejected          int            `json:"rejected"`
	BodylessCASDelete int            `json:"bodyless_cas_delete"`
}

type k2Relay struct {
	routes            []route
	relay             http.Handler
	mu                sync.Mutex
	counts            relayCounts
	positionPrincipal string
}

func newK2Relay(track string, transport http.RoundTripper) (*k2Relay, error) {
	var manifest contracts.Manifest
	raw := contracts.HaeryongManifestBytes()
	if contracts.RawDigest(raw) != contracts.HaeryongManifestPin || json.Unmarshal(raw, &manifest) != nil {
		return nil, errors.New("K2 relay requires the pinned operation manifest")
	}
	p := &k2Relay{counts: relayCounts{Attempted: map[string]int{}, Forwarded: map[string]int{}, Responses: map[string]int{}}}
	for _, endpoint := range []string{"/aquarium/v1/describe", contracts.HaeryongManifestPath} {
		p.routes = append(p.routes, route{endpoint, http.MethodGet, regexp.MustCompile("^" + regexp.QuoteMeta(endpoint) + "$"), true})
	}
	providerCount := 0
	for _, op := range manifest.Operations {
		open := op.Method == http.MethodPost && strings.HasSuffix(op.Path, "/render-sessions")
		provider := slices.Contains(providerCalls, op.ID)
		if provider {
			if op.Cost != "provider" || op.Requires != "features.ai" {
				return nil, errors.New("K2 provider cost policy differs from its pin")
			}
			providerCount++
		}
		allowed := slices.Contains(reads, op.ID) || slices.Contains(localWrites, op.ID)
		if op.Method == http.MethodHead {
			for _, get := range manifest.Operations {
				if get.Method == http.MethodGet && get.Path == op.Path && slices.Contains(reads, get.ID) {
					allowed = true
					break
				}
			}
		}
		if track == "B" && op.Cost == "" && (open || strings.Contains(op.Path, "/render-sessions/") || op.PrincipalEnd) {
			allowed = true
		}
		if !allowed && !open && !provider {
			continue
		}
		parts := strings.Split(op.Path, "/")
		for i, part := range parts {
			if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
				parts[i] = "[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"
			} else {
				parts[i] = regexp.QuoteMeta(part)
			}
		}
		p.routes = append(p.routes, route{op.ID, op.Method, regexp.MustCompile("^" + strings.Join(parts, "/") + "$"), allowed})
	}
	if providerCount != len(providerCalls) {
		return nil, errors.New("K2 manifest lacks a provider operation")
	}
	p.relay = &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(req *httputil.ProxyRequest) {
			target := &url.URL{Scheme: "http", Host: "localhost"}
			req.SetURL(target)
			req.Out.URL.RawQuery = req.In.URL.RawQuery
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				id := p.match(resp.Request).id
				p.mu.Lock()
				p.counts.Responses[id]++
				p.mu.Unlock()
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "isolated producer unavailable", http.StatusBadGateway)
		},
	}
	return p, nil
}

func (p *k2Relay) match(r *http.Request) route {
	for _, route := range p.routes {
		if route.method == r.Method && route.pattern.MatchString(r.URL.Path) {
			return route
		}
	}
	return route{}
}

func (p *k2Relay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	route := p.match(r)
	canonical := r.ProtoMajor == 1 && r.ProtoMinor == 1 && r.Host == "localhost" && r.URL.Scheme == "" &&
		r.URL.Host == "" && r.URL.RawPath == "" && path.Clean(r.URL.Path) == r.URL.Path &&
		!strings.ContainsAny(r.URL.Path, "%\\") && strings.HasPrefix(r.RequestURI, "/") &&
		!strings.HasPrefix(r.URL.Path, "/render/") && r.Header.Get("Upgrade") == ""
	p.mu.Lock()
	if route.id != "" {
		p.counts.Attempted[route.id]++
	}
	if !canonical || !route.permitted {
		p.counts.Rejected++
		p.mu.Unlock()
		http.Error(w, "operation outside campaign relay policy", http.StatusForbidden)
		return
	}
	if route.id == "put-versions-id-reading-position" {
		p.positionPrincipal = r.Header.Get("Aquarium-Principal-Ref")
	}
	if route.id == "delete-annotations-id" && r.ContentLength == 0 &&
		strings.HasPrefix(r.Header.Get("If-Match"), `"`) && strings.HasSuffix(r.Header.Get("If-Match"), `"`) &&
		contracts.ConsoleUUID(r.Header.Get("Idempotency-Key")) {
		p.counts.BodylessCASDelete++
	}
	p.counts.Forwarded[route.id]++
	p.mu.Unlock()
	p.relay.ServeHTTP(w, r)
}

func (p *k2Relay) principal(w io.Writer) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return json.NewEncoder(w).Encode(map[string]string{"principal": p.positionPrincipal})
}

func (p *k2Relay) snapshot(w io.Writer) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return json.NewEncoder(w).Encode(p.counts)
}

type sameUserListener struct{ net.Listener }

func (l sameUserListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if serviceclient.VerifyPeerUID(conn) == nil {
			return conn, nil
		}
		_ = conn.Close()
	}
}

func unixListener(socket string) (net.Listener, error) {
	if len(socket) > 103 {
		return nil, errors.New("campaign Unix socket exceeds sun_path")
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return nil, err
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		listener.Close()
		return nil, err
	}
	return sameUserListener{listener}, nil
}

func rendererRelay(transport http.RoundTripper) http.Handler {
	proxy := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(req *httputil.ProxyRequest) {
			req.SetURL(&url.URL{Scheme: "http", Host: "127.0.0.1:23480"})
			req.Out.Host = req.In.Host
			req.Out.URL.RawQuery = req.In.URL.RawQuery
			for name, values := range req.In.Header {
				if strings.HasPrefix(http.CanonicalHeaderKey(name), "Sec-Fetch-") {
					req.Out.Header[name] = slices.Clone(values)
				}
			}
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "isolated renderer unavailable", http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != fixtureHost+":24444" || !strings.HasPrefix(r.RequestURI, "/") || r.URL.IsAbs() ||
			(r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost) ||
			r.Header.Get("Upgrade") != "" {
			http.Error(w, "invalid renderer relay request", http.StatusForbidden)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}
