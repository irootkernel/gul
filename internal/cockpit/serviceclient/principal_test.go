package serviceclient

import (
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestPrincipalCleanupIdempotencyModes(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		allowed bool
		keyed   bool
	}{
		{mode: "none"},
		{mode: "key-replay-only"},
		{mode: ""},
		{mode: "natural", allowed: true},
		{mode: "key-optional", allowed: true, keyed: true},
		{mode: "key-required", allowed: true, keyed: true},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			key := uuid.New()
			wantKey := ""
			if tc.keyed {
				wantKey = key.String()
			}
			dispatched := 0
			client := &Client{
				origin: "http://127.0.0.1",
				operations: map[string]contracts.Operation{
					"end": {ID: "end", Method: "POST", Path: "/end", PrincipalEnd: true, Idempotency: tc.mode},
				},
				http: &http.Client{Transport: fixtureTransport{handler: func(w http.ResponseWriter, r *http.Request) {
					dispatched++
					if r.Header.Get("Idempotency-Key") != wantKey || r.Header.Get(PrincipalRefHeader) != "gul-session:fixture" {
						t.Error("incorrect cleanup request headers")
					}
					w.WriteHeader(http.StatusNoContent)
				}}},
			}
			if client.AllowsPrincipalCleanup("end", "") != tc.allowed {
				t.Fatal("cleanup idempotency admission", tc.mode)
			}
			if _, err := client.PrincipalEndOperation(); errors.Is(err, ErrOperation) == tc.allowed {
				t.Fatal("manifest principal_end admission", tc.mode, err)
			}
			for range 2 {
				reason, err := client.CleanupPrincipal(t.Context(), "end", "gul-session:fixture", "", "", key)
				if err != nil || (reason == "") != tc.allowed {
					t.Fatal("cleanup dispatch result", tc.mode, reason, err)
				}
			}
			if tc.allowed && dispatched != 2 || !tc.allowed && dispatched != 0 {
				t.Fatal("unexpected cleanup dispatch count", dispatched)
			}
		})
	}
}

func TestPrincipalCleanupRejectionPolicy(t *testing.T) {
	entries := []contracts.ErrorEntry{
		{Code: "DENIED", HTTPStatus: new(503), ActionClass: contracts.ActionDenied, Retryable: new(false)},
		{Code: "BAD_INPUT", HTTPStatus: new(400), ActionClass: contracts.ActionFixRequest, Retryable: new(false)},
		{Code: "BAD_CONTRACT", HTTPStatus: new(409), ActionClass: contracts.ActionIncompatible, Retryable: new(false)},
		{Code: "BUSY", HTTPStatus: new(503), ActionClass: contracts.ActionRetry, Retryable: new(true)},
	}
	for _, tc := range []struct {
		name   string
		status int
		body   string
		reason string
		retry  bool
	}{
		{"denied even on 503", 503, `{"request_id":"fixture","error":{"code":"DENIED","retryable":false,"message":"private native text","details":{}}}`, "tool_cleanup_denied", false},
		{"fix request", 400, `{"request_id":"fixture","error":{"code":"BAD_INPUT","message":"fixture","retryable":false,"details":{}}}`, "tool_cleanup_fix_request", false},
		{"incompatible", 409, `{"request_id":"fixture","error":{"code":"BAD_CONTRACT","message":"fixture","retryable":false,"details":{}}}`, "tool_cleanup_incompatible", false},
		{"declared retry", 503, `{"request_id":"fixture","error":{"code":"BUSY","retryable":true,"message":"fixture","details":{}}}`, "", true},
		{"retry bit disagreement", 503, `{"request_id":"fixture","error":{"code":"BUSY","retryable":false,"message":"fixture","details":{}}}`, "tool_cleanup_retry_not_authorized", false},
		{"status disagreement", 500, `{"request_id":"fixture","error":{"code":"BUSY","retryable":true,"message":"fixture","details":{}}}`, "tool_cleanup_operator_repair", false},
		{"unknown error", 503, `{"request_id":"fixture","error":{"code":"UNKNOWN","retryable":true,"message":"fixture","details":{}}}`, "tool_cleanup_operator_repair", false},
		{"gateway outage", 503, "unavailable", "", true},
		{"gateway JSON without tool envelope", 502, `{"error":"bad gateway"}`, "", true},
		{"unstructured rejection", 403, "forbidden", "tool_cleanup_http_403", false},
		{"acknowledged", 204, "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &Client{origin: "http://127.0.0.1", errorProfile: contracts.ProfileHaeryong, operationErrors: entries,
				operations: map[string]contracts.Operation{"end": {ID: "end", Method: "POST", Path: "/end", Idempotency: "natural"}},
				http: &http.Client{Transport: fixtureTransport{handler: func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(tc.status)
					if tc.body != "" {
						_, _ = w.Write([]byte(tc.body))
					}
				}}},
			}
			reason, err := client.CleanupPrincipal(t.Context(), "end", "gul-session:fixture", "", "", uuid.Nil)
			if reason != tc.reason || (err != nil) != tc.retry {
				t.Fatalf("cleanup result = %q, %v, want %q, retry %v", reason, err, tc.reason, tc.retry)
			}
		})
	}
}

func TestPrincipalEndOmitsAquariumOriginRemote(t *testing.T) {
	var seenOrigin []string
	client := &Client{
		tool:   domain.ToolHaeryong,
		origin: "http://127.0.0.1",
		operations: map[string]contracts.Operation{
			"render-principal-end": {ID: "render-principal-end", Method: http.MethodPost, Path: HaeryongPrincipalEndPath, PrincipalEnd: true, Idempotency: "natural"},
		},
		http: &http.Client{Transport: fixtureTransport{handler: func(w http.ResponseWriter, r *http.Request) {
			seenOrigin = r.Header.Values("Aquarium-Origin")
			w.WriteHeader(http.StatusNoContent)
		}}},
	}
	if reason, err := client.CleanupPrincipal(t.Context(), "render-principal-end", "gul-session:fixture", "", "", uuid.Nil); err != nil || reason != "" {
		t.Fatalf("principal-end cleanup failed: %q %v", reason, err)
	}
	if len(seenOrigin) != 0 {
		t.Fatalf("principal-end emitted Aquarium-Origin=%v, want omitted", seenOrigin)
	}
}
