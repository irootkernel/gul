package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
)

func TestUsageInvokeWithAuthenticatedSession(t *testing.T) {
	for _, scenario := range []string{"stream slots full", "revoked before start", "registration replaced before start", "disconnect after start"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			f := newAuthFixture(t, true)
			creds, err := f.boundary.Sessions.Issue(ctx, "owner")
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			binary, started := filepath.Join(root, "gaebokchi"), filepath.Join(root, "started")
			const script = `#!/bin/sh
if [ "$*" = "version --json" ]; then
    printf '%s\n' '{"name":"gaebokchi","version":"v0.1.2","read_schemas":[{"command":"","schema":"gaebokchi.usage-snapshot/v1","remote":true,"class":"read_with_effect","effects":["provider-network"],"target":"none"}],"errors":[{"exit_code":1,"action_class":"operator_repair","retryable":false},{"exit_code":2,"action_class":"operator_repair","retryable":false},{"exit_code":130,"action_class":"empty","retryable":false},{"exit_code":143,"action_class":"empty","retryable":false}]}'
    exit
fi
[ "$*" = "--json" ] || exit 2
printf '%s\n' "private stderr" >&2
if [ -f "$HOME/wait" ]; then
    publish() {
        printf '%s\n' '{"results":[{"target_id":"codex:0","provider":"codex","account":"<work>","status":"ok","used_percent":6,"private":"private field"},{"target_id":"grok:0","provider":"grok","status":"cancelled","used_percent":100}]}'
        exit 143
    }
    trap publish TERM
    : > "$HOME/started"
    while :; do /bin/sleep 0.05; done
fi
: > "$HOME/started"
printf '%s\n' '{"results":[{"target_id":"codex:0","provider":"codex","account":"<work>","status":"ok","used_percent":3}]}'
`
			if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			reg := domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true, Remote: true,
				Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
				Pin:     domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"},
				CLI: &domain.ToolCLI{TargetMode: domain.TargetNone, DeadlineMillis: 60_000,
					Environment: map[string]string{"HOME": root, "TMPDIR": root, "PATH": root}}}
			tool, err := clirunner.New().Register(ctx, reg)
			if err != nil {
				t.Fatal(err)
			}
			var replaced atomic.Bool
			var registrationChecks atomic.Int32
			entered := make(chan struct{})
			proceed := make(chan struct{})
			unblock := sync.OnceFunc(func() { close(proceed) })
			defer unblock()
			pause := func() {
				close(entered)
				select {
				case <-proceed:
				case <-ctx.Done():
				}
			}
			target := router.Target{Registration: reg, CLI: tool, CurrentRegistration: func() bool {
				// The first call accepts the resolved target. The second is
				// Authorize, immediately before the runner starts the child.
				if scenario == "registration replaced before start" && registrationChecks.Add(1) == 2 {
					pause()
				}
				return !replaced.Load()
			}}
			r := router.New(func(reqCtx context.Context, _ domain.ToolID, _ string, _ bool) (router.Target, error) {
				if deadline, ok := reqCtx.Deadline(); ok && time.Until(deadline) <= 10*time.Second {
					// The HTTP request comes from t.Context() without the test's
					// coordination timer. Only the session expiry should bound it.
					t.Errorf("Usage got the Library read deadline: %s", time.Until(deadline))
				}
				if scenario == "stream slots full" || scenario == "revoked before start" {
					pause()
				}
				return target, nil
			})
			r.ConfigureUsage(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
				return router.Target{Registration: reg}, nil
			}, nil)
			routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Cockpit: r})
			if err != nil {
				t.Fatal(err)
			}
			post := func(requestCtx context.Context, operation string) *httptest.ResponseRecorder {
				req := authenticatedPost(requestCtx, cockpitTestRemote, cockpitInvokePath,
					`{"tool":"gaebokchi","operation":"`+operation+`"}`, creds)
				out := httptest.NewRecorder()
				routes.ServeHTTP(out, WithVerifiedServe(req))
				return out
			}
			if scenario == "stream slots full" {
				streamCtx := budgetContext(t, f, creds.Token)
				for range 3 {
					release, err := f.boundary.reserveStream(streamCtx)
					if err != nil {
						t.Fatal(err)
					}
					defer release()
				}
				if out := post(t.Context(), "snapshot"); out.Code != 200 || strings.TrimSpace(out.Body.String()) != `{"state":"empty"}` {
					t.Fatalf("cold Usage snapshot under stream saturation: %d %s", out.Code, out.Body)
				}
			}
			requestCtx, disconnect := context.WithCancel(t.Context())
			defer disconnect()
			if scenario == "disconnect after start" {
				// Populate a prior result through the same authenticated boundary.
				if out := post(requestCtx, ""); out.Code != 200 {
					t.Fatalf("initial refresh: %d %s", out.Code, out.Body)
				}
				if err := os.Remove(started); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "wait"), nil, 0600); err != nil {
					t.Fatal(err)
				}
				// The second refresh uses the authenticated Mac ingress.
			}
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				if scenario == "disconnect after start" {
					req := authenticatedPost(requestCtx, f.server.URL, cockpitInvokePath, `{"tool":"gaebokchi","operation":""}`, creds)
					out := httptest.NewRecorder()
					routes.ServeHTTP(out, req)
					done <- out
					return
				}
				done <- post(requestCtx, "")
			}()
			if scenario == "disconnect after start" {
				ticker := time.NewTicker(10 * time.Millisecond)
				defer ticker.Stop()
				for {
					if _, err := os.Stat(started); err == nil {
						break
					} else if !errors.Is(err, os.ErrNotExist) {
						t.Fatal(err)
					}
					select {
					case <-ticker.C:
					case <-ctx.Done():
						t.Fatal("usage subprocess did not start")
					}
				}
				disconnect()
			} else {
				select {
				case <-entered:
				case <-ctx.Done():
					select {
					case out := <-done:
						t.Fatalf("refresh did not reach the pre-start gate: %d %s", out.Code, out.Body)
					default:
						t.Fatal("refresh did not reach the pre-start gate")
					}
				}
				switch scenario {
				case "stream slots full":
					assertUsageRejection(t, post(t.Context(), ""), "busy")
				case "revoked before start":
					if err := f.boundary.Sessions.Revoke(ctx, creds.Token); err != nil {
						t.Fatal(err)
					}
				case "registration replaced before start":
					replaced.Store(true)
				}
				unblock()
			}
			var out *httptest.ResponseRecorder
			select {
			case out = <-done:
			case <-ctx.Done():
				t.Fatal("refresh did not finish")
			}
			switch scenario {
			case "stream slots full":
				var result router.Result
				if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &result) != nil || result.State != "ready" || result.ObservedAt == nil {
					t.Fatalf("active authenticated refresh: %d %s", out.Code, out.Body)
				}
				cooldown := post(t.Context(), "")
				assertUsageRejection(t, cooldown, "usage_cooldown")
				if at := cooldown.Header().Get("X-Gul-Usage-Fetched-At"); at != result.ObservedAt.UTC().Format(time.RFC3339) {
					t.Fatalf("cooldown fetched-at=%q, snapshot=%s", at, result.ObservedAt)
				}
			case "disconnect after start":
				cached := post(t.Context(), "snapshot")
				var interrupted, snapshot router.Result
				if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &interrupted) != nil ||
					interrupted.State != "cancelled" || interrupted.ObservedAt == nil ||
					cached.Code != 200 || json.Unmarshal(cached.Body.Bytes(), &snapshot) != nil || snapshot.State != "ready" ||
					snapshot.ObservedAt == nil || !snapshot.ObservedAt.Equal(*interrupted.ObservedAt) ||
					string(snapshot.Data) != string(interrupted.Data) || !strings.Contains(cached.Body.String(), `"used_percent":6`) ||
					!strings.Contains(cached.Body.String(), `"status":"cancelled"`) ||
					!strings.Contains(cached.Body.String(), `"account":"\u003cwork\u003e"`) ||
					strings.Contains(cached.Body.String(), "private") || strings.Contains(cached.Body.String(), `"used_percent":100`) {
					t.Fatalf("cache after disconnect: %d %s", cached.Code, cached.Body)
				}
			default:
				if _, err := os.Stat(started); out.Code != 403 || !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("obsolete authority reached CLI: %d %s, started=%v", out.Code, out.Body, err)
				}
			}
		})
	}
}

func assertUsageRejection(t *testing.T, out *httptest.ResponseRecorder, code string) {
	t.Helper()
	var failure contracts.RemoteError
	if out.Code != http.StatusTooManyRequests || json.Unmarshal(out.Body.Bytes(), &failure) != nil ||
		failure.Code != code || failure.Class != contracts.ActionUnavailable || failure.Retryable {
		t.Fatalf("usage rejection want %s: %d %s", code, out.Code, out.Body)
	}
}
