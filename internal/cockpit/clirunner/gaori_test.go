//go:build unix

package clirunner

import (
	"bytes"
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
	digest := strings.TrimPrefix(contracts.RawDigest([]byte(content)), "sha256:")
	envelope := func(id, data string) string {
		_, schema := contracts.GaoriReadBinding(id)
		return fmt.Sprintf(`{"schema":%q,"tool_version":%q,"source":{"revision":"fixture"},"data":%s}`, schema, fixtureVersion, data)
	}
	for _, tc := range []struct {
		name, attempt, digest, body string
		excerptAttempt, status      string
		calls                       int
	}{
		{"verified", "a1", digest, content, "a1", "verified", 2},
		{"legacy", "a1", "", "", "", "legacy_unverified", 1},
		{"scoped attempt replaced", "a2", digest, "", "", "", 1},
		{"different decoded bytes", "a1", digest, content + " ", "a1", "", 2},
		{"excerpt attempt missing", "a1", digest, content, "", "", 2},
		{"excerpt attempt replaced", "a1", digest, content, "a2", "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			show := fmt.Sprintf(`{"attempt_id":%q,"redaction_configured":false,"failures":[{"id":"f1","excerpt_sha256":%q}]}`, tc.attempt, tc.digest)
			excerpt := map[string]string{"failure_id": "f1", "content": tc.body}
			if tc.excerptAttempt != "" {
				excerpt["attempt_id"] = tc.excerptAttempt
			}
			f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, "[]"),
				Scripted: []fixtureReply{{Body: envelope("runs show", show)}, {Body: envelope("excerpt", string(jsonValue(t, excerpt)))}}})
			target := newGitTarget(t)
			req := userRead("excerpt", target)
			req.Remote = true
			req.Params = ReadParams{RunID: run, AttemptID: "a1", FindingID: "f1"}
			got, err := registerFixture(t, testRunner(), f).Read(t.Context(), req, Snapshot{})
			events := f.events(t, "read")
			if len(events) != tc.calls || !slices.Equal(events[0].Argv, []string{"runs", "show", run, "--json", "--repo", target.Root}) ||
				len(events) == 2 && !slices.Equal(events[1].Argv, []string{"excerpt", run, "f1", "--json", "--repo", target.Root}) {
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
				if _, err := registeredReads(reg, hs); !errors.Is(err, contracts.ErrIncompatible) {
					t.Fatalf("incomplete remote read set accepted: %v", err)
				}
			}
		})
	}
}

func TestGaoriRepoReadRejectsTargetNone(t *testing.T) {
	for _, id := range []string{"runs list", "runs show", "excerpt"} {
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
		{"unbound", "", `{}`, false},
		{"matched", "a1", `{"attempt_id":"a1"}`, false},
		{"replaced", "a1", `{"attempt_id":"a2"}`, true},
		{"absent", "a1", `{}`, true},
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
			if len(events) != 1 || !slices.Equal(events[0].Argv, []string{"runs", "show", req.Params.RunID, "--json", "--repo", target.Root}) {
				t.Fatalf("unexpected producer arguments: %+v", events)
			}
		})
	}
}
