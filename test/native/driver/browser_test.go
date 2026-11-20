package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/gateway"
)

func TestBrowserCookieUsesActualProtectedAttributes(t *testing.T) {
	cookie := &http.Cookie{Name: "__Host-gul-session", Value: "synthetic-fixture-only", Path: "/", Secure: true, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: 3600, Expires: time.Now().Add(time.Hour).Truncate(time.Second)}
	state, err := browserState("https://127.0.0.1:18443", cookie)
	if err != nil {
		t.Fatal(err)
	}
	row := state["cookies"].([]any)[0].(map[string]any)
	if row["expires"] != cookie.Expires.Unix() || row["sameSite"] != "Strict" {
		t.Fatal("actual cookie attributes not preserved")
	}
	for _, mutate := range []func(*http.Cookie){
		func(c *http.Cookie) { c.Secure = false }, func(c *http.Cookie) { c.HttpOnly = false },
		func(c *http.Cookie) { c.Domain = "127.0.0.1" }, func(c *http.Cookie) { c.Path = "/other" },
		func(c *http.Cookie) { c.SameSite = http.SameSiteLaxMode }, func(c *http.Cookie) { c.Expires = time.Now().Add(-time.Second) },
	} {
		changed := *cookie
		mutate(&changed)
		if _, err := browserState("https://127.0.0.1:18443", &changed); err == nil {
			t.Fatal("unsafe actual cookie accepted")
		}
	}
	for _, origin := range []string{"http://127.0.0.1:18443", "https://example.com", "https://127.0.0.1:18443/other"} {
		if _, err := browserState(origin, cookie); err == nil {
			t.Fatal("unowned browser origin accepted")
		}
	}
}

func TestBrowserFailureNeverReplacesStartedOrUnknownUIClose(t *testing.T) {
	root := t.TempDir()
	calls, observations := 0, 0
	expected := errors.New("unknown original Close")
	dispatch := func() { calls++ }
	observe := func() error { observations++; return expected }
	if err := settleBrowserFailure(root, dispatch, observe); err != expected || calls != 1 || observations != 1 {
		t.Fatal("unstarted cleanup did not use single Close then observe")
	}
	marker := filepath.Join(root, "ui-close-started")
	if err := os.WriteFile(marker, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := settleBrowserFailure(root, dispatch, observe); err != expected || calls != 1 || observations != 2 {
		t.Fatal("started UI Close was replaced or uncertainty lost")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "missing"), marker); err != nil {
		t.Fatal(err)
	}
	if err := settleBrowserFailure(root, dispatch, observe); err != expected || calls != 1 || observations != 3 {
		t.Fatal("ambiguous marker allowed replacement Close")
	}
}

func TestFreshBrowserTupleKeepsOtherCasesSeparate(t *testing.T) {
	images := map[string]image{
		"h3":        {Path: "/h3", SHA256: gateway.Codex169SHA256},
		"codex":     {Path: "/codex", SHA256: "739cda86e15d30a6e2b40cf8dcbbfb988aaf48b305b27065573bb8e9fd41d002"},
		"companion": {Path: "/companion", SHA256: "10feae2abe764bcf2273e241ace67aecc360eb8c28a82a2988bf1d8498a9bacf"},
		"gul":       {Path: "/gul", SHA256: gateway.Codex169SHA256},
		"driver":    {Path: "/driver", SHA256: gateway.Codex169SHA256},
	}
	if err := browserCandidate(browserRequestSchema, []string{freshBrowserCase}, gateway.Codex169Candidate, gateway.Codex169Commit, images); err != nil {
		t.Fatal(err)
	}
	for _, selected := range []string{"existing-session", publicationCase, "core"} {
		if err := browserCandidate(browserRequestSchema, []string{selected}, gateway.Codex169Candidate, gateway.Codex169Commit, images); err == nil {
			t.Fatal("successor tuple expanded another case", selected)
		}
	}
	images["companion"] = image{Path: "/companion", SHA256: gateway.FixedH3SHA256}
	if err := browserCandidate(browserRequestSchema, []string{freshBrowserCase}, gateway.Codex169Candidate, gateway.Codex169Commit, images); err == nil {
		t.Fatal("wrong companion admitted")
	}
}

func TestBrowserTupleDoesNotAdmitFunctionalRequests(t *testing.T) {
	if err := browserCandidate(functionalRequestSchema, []string{"core"}, "", "", nil); err == nil {
		t.Fatal("functional dispatch admitted")
	}
}
