//go:build unix

package clirunner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestGaoriCLIExcerptAttemptEvidence(t *testing.T) {
	const content = "<b>failure</b>\n/host/private-canary.log"
	const run = "scoped.run.command"
	digest := contracts.RawDigest([]byte(content))
	envelope := func(id, data string) string {
		_, schema := contracts.GaoriReadBinding(id)
		return fmt.Sprintf(`{"schema":%q,"tool_version":%q,"source":{"revision":"fixture"},"data":%s}`, schema, fixtureVersion, data)
	}
	for _, tc := range []struct {
		name, attempt, digest, body string
		excerptAttempt, status      string
		calls                       int
		change                      string
	}{
		{"verified", "a1", digest, content, "a1", "verified", 2, ""},
		{"legacy", "a1", "", "", "", "legacy_unverified", 1, ""},
		{"scoped attempt replaced", "a2", digest, "", "", "", 1, ""},
		{"different decoded bytes", "a1", digest, content + " ", "a1", "", 2, ""},
		{"excerpt attempt missing", "a1", digest, content, "", "", 2, ""},
		{"excerpt attempt replaced", "a1", digest, content, "a2", "", 2, ""},
		{"native excerpt digest differs", "a1", digest, content, "a1", "", 2, "digest"},
		{"native digest unverified", "a1", digest, content, "a1", "", 2, "status"},
		{"native legacy excerpt", "a1", digest, content, "a1", "legacy_unverified", 2, "legacy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			digestJSON := "null"
			if tc.digest != "" {
				digestJSON = fmt.Sprintf("%q", tc.digest)
			}
			show := fmt.Sprintf(`{"native_id":%q,"attempt_id":%q,"redaction_configured":false,"failures":[{"id":"f1","excerpt_sha256":%s}]}`, run, tc.attempt, digestJSON)
			excerpt := map[string]string{"native_id": run, "failure_id": "f1", "content": tc.body, "digest_status": "verified", "excerpt_sha256": digest}
			if tc.excerptAttempt != "" {
				excerpt["attempt_id"] = tc.excerptAttempt
			}
			switch tc.change {
			case "digest":
				excerpt["excerpt_sha256"] = contracts.RawDigest([]byte("different"))
			case "status":
				excerpt["digest_status"] = "legacy_unverified"
			}
			reply := fixtureReply{Body: envelope("excerpt", string(jsonValue(t, excerpt)))}
			if tc.change == "legacy" {
				reply = fixtureReply{Exit: 3, Body: fmt.Sprintf(`{"schema":"gaori.error/v1","tool_version":%q,"error":{"code":"excerpt_unverified_legacy","retryable":false}}`, fixtureVersion)}
			}
			table := `[{"code":"excerpt_unverified_legacy","exit_code":3,"action_class":"target_incompatible","retryable":false}]`
			f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, table),
				Scripted: []fixtureReply{{Body: envelope("runs show", show)}, reply}})
			target := newGitTarget(t)
			req := userRead("excerpt", target)
			req.Remote = true
			req.Params = ReadParams{RunID: run, AttemptID: "a1", FindingID: "f1"}
			tool := registerFixture(t, testRunner(), f)
			got, err := tool.Read(t.Context(), req, Snapshot{})
			events := f.events(t, "read")
			if len(events) != tc.calls || !slices.Equal(events[0].Argv, []string{"runs", "show", "--attempt-id", "a1", run, "--json", "--repo", target.Root}) ||
				len(events) == 2 && !slices.Equal(events[1].Argv, []string{"excerpt", "--attempt-id", "a1", run, "f1", "--json", "--repo", target.Root}) {
				t.Fatalf("unexpected reads: %+v", events)
			}
			if tc.status == "" {
				if !errors.Is(err, contracts.ErrGaoriExcerptEvidence) || got.Read.HasData() {
					t.Fatalf("mismatched evidence was accepted: %+v, %v", got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if health := tool.Health(target); health != domain.ToolCompatible {
				t.Fatalf("excerpt changed worktree health: %v", health)
			}
			dto, err := got.ProjectRemote()
			if err != nil || !bytes.Contains(dto, []byte(`"digest_status":"`+tc.status+`"`)) ||
				!bytes.Contains(dto, []byte(`"redaction_configured":false`)) || bytes.Contains(dto, []byte("private-canary")) ||
				(tc.status == "verified") != bytes.Contains(dto, []byte(`\u003cb\u003e`)) {
				t.Fatalf("excerpt DTO: %s, %v", dto, err)
			}
		})
	}
}

func TestGaoriRequiresEveryRemoteRead(t *testing.T) {
	var declared []contracts.CLIRead
	if err := json.Unmarshal([]byte(listReads), &declared); err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolGaori, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"}}
	for i, entry := range declared {
		t.Run(entry.Command, func(t *testing.T) {
			missing := slices.Delete(slices.Clone(declared), i, i+1)
			private := slices.Clone(declared)
			private[i].Remote = new(false)
			for _, set := range [][]contracts.CLIRead{missing, private} {
				raw := published(domain.ToolGaori, string(jsonValue(t, set)), "[]")
				hs, err := contracts.ReadHandshake([]byte(raw), reg)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := registeredReads(reg, hs, false); !errors.Is(err, contracts.ErrIncompatible) {
					t.Fatalf("incomplete remote read set accepted: %v", err)
				}
			}
		})
	}
}

func TestGaoriRepoReadRejectsTargetNone(t *testing.T) {
	for _, id := range append(contracts.GaoriReadIDs(), contracts.GaoriConfigCheckID) {
		t.Run(id, func(t *testing.T) {
			key := fmt.Sprintf(`"command":%q,`, id)
			reads := strings.Replace(listReads, key, key+`"target":"none",`, 1)
			f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, reads, "[]")})
			if _, err := testRunner().Register(t.Context(), f.reg); !errors.Is(err, contracts.ErrIncompatible) {
				t.Fatalf("target-less %s registered: %v", id, err)
			}
		})
	}
}

func TestGaoriShowBindsOptionalAttempt(t *testing.T) {
	_, schema := contracts.GaoriReadBinding("runs show")
	for _, tc := range []struct {
		name, attempt, data string
		stale               bool
	}{
		{"unbound", "", `{"native_id":"scoped.run.command"}`, false},
		{"matched", "a1", `{"native_id":"scoped.run.command","attempt_id":"a1"}`, false},
		{"replaced", "a1", `{"native_id":"scoped.run.command","attempt_id":"a2"}`, true},
		{"absent", "a1", `{"native_id":"scoped.run.command"}`, true},
		{"wrong run", "", `{"native_id":"scoped.run.other"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"schema":%q,"tool_version":%q,"source":{"revision":"fixture"},"data":%s}`, schema, fixtureVersion, tc.data)
			f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, "[]"), Body: body})
			target := newGitTarget(t)
			req := userRead("runs show", target)
			req.Params = ReadParams{RunID: "scoped.run.command", AttemptID: tc.attempt}
			got, err := registerFixture(t, testRunner(), f).Read(t.Context(), req, Snapshot{})
			if tc.stale {
				if !errors.Is(err, contracts.ErrGaoriExcerptEvidence) || got.Read.HasData() {
					t.Fatalf("stale attempt returned data: %s, %v", got.Read.LocalData(), err)
				}
			} else if err != nil || !got.Read.HasData() {
				t.Fatalf("show failed: %v", err)
			}
			events := f.events(t, "read")
			want := []string{"runs", "show"}
			if tc.attempt != "" {
				want = append(want, "--attempt-id", tc.attempt)
			}
			want = append(want, req.Params.RunID, "--json", "--repo", target.Root)
			if len(events) != 1 || !slices.Equal(events[0].Argv, want) {
				t.Fatalf("unexpected producer arguments: %+v", events)
			}
		})
	}
}

func TestGaoriEmptyListChecksConfigOnSameCheckout(t *testing.T) {
	list := fmt.Sprintf(`{"schema":%q,"tool_version":%q,"source":{"revision":"empty-list"},"data":{"runs":[],"skipped_runs":0},"page":{"next_cursor":null}}`, gaoriListSchema, fixtureVersion)
	valid := fmt.Sprintf(`{"schema":"gaori.config-check/v1","tool_version":%q,"source":{"revision":"configured"},"data":{"schema_version":2,"config_path":"/private/tester.yaml"}}`, fixtureVersion)
	const entries = `[{"code":"config_not_found","exit_code":2,"action_class":"empty","retryable":false},{"code":"config_invalid","exit_code":2,"action_class":"operator_repair","retryable":false}]`
	for _, tc := range []struct {
		name, nativeCode, errorCode string
		purpose                     Purpose
		params                      ReadParams
		skipped                     bool
		configRead                  bool
	}{
		{name: "configured first page", purpose: PurposeUserRequest, configRead: true},
		{name: "unconfigured first page", purpose: PurposeUserRequest, nativeCode: "config_not_found", errorCode: "config_not_found", configRead: true},
		{name: "invalid Invoke", purpose: PurposeUserRequest, nativeCode: "config_invalid", errorCode: "config_invalid", configRead: true},
		{name: "invalid Watch baseline", purpose: PurposePoll, nativeCode: "config_invalid", params: ReadParams{Scope: "all", IncludeRunning: true, Limit: 50}, configRead: true},
		{name: "filtered page", purpose: PurposeUserRequest, params: ReadParams{Scope: "all", RunID: "run"}},
		{name: "continuation", purpose: PurposeUserRequest, params: ReadParams{Cursor: "v1.cGFnZQ"}},
		{name: "skipped artifacts", purpose: PurposeUserRequest, skipped: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, config := list, fixtureReply{Body: valid}
			if tc.skipped {
				body = strings.Replace(body, `"skipped_runs":0`, `"skipped_runs":1`, 1)
			}
			if tc.nativeCode != "" {
				config = fixtureReply{Exit: 2, Body: fmt.Sprintf(
					`{"schema":"gaori.error/v1","tool_version":%q,"error":{"code":%q,"retryable":false}}`, fixtureVersion, tc.nativeCode)}
			}
			f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, entries),
				Scripted: []fixtureReply{{Body: body}, config}})
			target := newGitTarget(t)
			req := Request{ReadID: "runs list", Target: target, Params: tc.params, Purpose: tc.purpose,
				Authorize: func(context.Context) bool { return true }}
			tool := registerFixture(t, testRunner(), f)
			for _, remote := range []bool{false, true} {
				direct := Request{ReadID: contracts.GaoriConfigCheckID, Target: target, Remote: remote, Purpose: PurposeUserRequest}
				if _, err := tool.Read(t.Context(), direct, Snapshot{}); !errors.Is(err, ErrPurpose) {
					t.Fatalf("direct config read: %v", err)
				}
			}
			out, err := tool.Read(t.Context(), req, Snapshot{})
			failure, failed := out.Read.Failure()
			if err != nil || failed != (tc.errorCode != "") || failure.Code != tc.errorCode ||
				!failed && (!out.Read.HasData() || out.Read.Metadata().Revision != "empty-list") {
				t.Fatalf("list=%s failure=%+v err=%v", out.Read.LocalData(), failure, err)
			}
			events := f.events(t, "read")
			if !tc.configRead && len(events) != 1 ||
				tc.configRead && (len(events) != 2 || !slices.Equal(events[1].Argv, []string{"config", "check", "--json", "--repo", target.Root})) {
				t.Fatalf("list/config argv: %+v", events)
			}
		})
	}
}
