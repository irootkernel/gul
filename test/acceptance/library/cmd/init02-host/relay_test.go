package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRendererRelayPreservesContentFetchMetadataAndHandoff(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			fields := map[string]string{
				"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "iframe",
				"Cookie": "campaign=placeholder",
			}
			var input string
			if method == http.MethodPost {
				fields["Origin"] = "https://" + fixtureHost + ":24443"
				fields["Content-Type"] = "application/x-www-form-urlencoded"
				input = "fixture=handoff"
			}
			request := httptest.NewRequest(method, "/render/content?mode=fixture", strings.NewReader(input))
			request.Host = fixtureHost + ":24444"
			for name, value := range fields {
				request.Header.Set(name, value)
			}
			cookies := []string{"first=placeholder; HttpOnly", "second=placeholder; Secure"}
			proxy := rendererRelay(roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != method || r.Host != request.Host || r.URL.String() != "http://127.0.0.1:23480/render/content?mode=fixture" {
					t.Fatal("renderer method, target or wire Host was changed")
				}
				for name, value := range fields {
					if r.Header.Get(name) != value {
						t.Fatalf("renderer relay changed %s", name)
					}
				}
				if method == http.MethodGet && r.Header.Get("Origin") != "" {
					t.Fatal("renderer relay synthesized Origin for a content GET")
				}
				if r.Body != nil {
					body, err := io.ReadAll(r.Body)
					if err != nil || string(body) != input {
						t.Fatal("renderer relay changed the form body", err)
					}
				}
				return &http.Response{Request: r, StatusCode: http.StatusOK, Header: http.Header{"Set-Cookie": cookies,
					"Content-Security-Policy": {"frame-ancestors https://" + fixtureHost + ":24443"}},
					Body: io.NopCloser(strings.NewReader("response"))}, nil
			}))
			response := httptest.NewRecorder()
			proxy.ServeHTTP(response, request)
			if response.Code != http.StatusOK || response.Body.String() != "response" ||
				!slices.Equal(response.Header().Values("Set-Cookie"), cookies) ||
				response.Header().Get("Content-Security-Policy") != "frame-ancestors https://"+fixtureHost+":24443" {
				t.Fatal("renderer relay changed the response body, CSP or individual Set-Cookie fields")
			}
		})
	}
}

func TestTrackARelayRejectsOpenAndProviderCallsBeforeUpstream(t *testing.T) {
	const id = "10000000-0000-0000-0000-000000000001"
	forwarded := 0
	relay, err := newK2Relay("A", roundTripFunc(func(r *http.Request) (*http.Response, error) {
		forwarded++
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/v1/search?q=fixture" {
			t.Fatalf("unexpected upstream request: %s %s", r.Method, r.URL.RequestURI())
		}
		return &http.Response{Request: r, StatusCode: http.StatusOK, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader("read back"))}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string]string{
		"post-versions-id-render-sessions": "/api/v1/versions/" + id + "/render-sessions",
		"post-drafts-id-render-sessions":   "/api/v1/drafts/" + id + "/render-sessions",
		"post-drafts-id-retry":             "/api/v1/drafts/" + id + "/retry",
		"post-generations":                 "/api/v1/generations",
		"post-jobs-id-resume":              "/api/v1/jobs/" + id + "/resume",
		"post-scans":                       "/api/v1/scans",
		"post-versions-id-questions":       "/api/v1/versions/" + id + "/questions",
	}
	for op, target := range calls {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, target, nil)
		request.Host = "localhost"
		relay.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden || relay.counts.Attempted[op] != 1 || relay.counts.Forwarded[op] != 0 {
			t.Fatalf("%s: HTTP %d, attempted %d, forwarded %d", op, response.Code, relay.counts.Attempted[op], relay.counts.Forwarded[op])
		}
	}
	for _, target := range []string{
		"/render/content", "/api/v1/not-a-route", "/api/v1/search/../capabilities",
		"/api/v1/%73earch", "//api/v1/search", "http://localhost/api/v1/search",
	} {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, target, nil)
		request.Host = "localhost"
		relay.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden {
			t.Fatalf("unexpected relay admission for %s: HTTP %d", target, response.Code)
		}
	}
	if forwarded != 0 {
		t.Fatalf("denied requests made %d upstream calls", forwarded)
	}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=fixture", nil)
	request.Host = "localhost"
	relay.ServeHTTP(response, request)
	if forwarded != 1 || response.Code != http.StatusOK || response.Body.String() != "read back" {
		t.Fatal("allowed read did not pass through the same relay")
	}
}
