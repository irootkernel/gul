package host

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"

	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/workspace"
	fixturerenderer "github.com/rootkernel/gul/test/acceptance/library/fixture-renderer"
)

func TestHaeryongLegacyConfigNoTCPOrCredential(t *testing.T) {
	tcp, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	scratch, err := os.MkdirTemp("/tmp", "gul-e21-legacy-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(scratch) })
	root, err := filepath.EvalSymlinks(scratch)
	if err != nil {
		t.Fatal(err)
	}
	credential := filepath.Join(root, "retired-token")
	const canaryToken = "isolated-credential-canary"
	if err := os.WriteFile(credential, []byte(canaryToken), 0600); err != nil {
		t.Fatal(err)
	}
	ago := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(credential, ago, ago); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(credential)
	if err != nil {
		t.Fatal(err)
	}
	tool := domain.ToolRegistration{ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root, Profile: "legacy"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: "sha256:db3db640d7c93868f524601fd5c4e1c90dd8838b9d9422a57c34fae09c0e06a3"}}
	record := settingsconfig.Record{Schema: settingsconfig.Schema, Revision: 4, Port: 17423, Tools: map[domain.ToolID]domain.ToolRegistration{tool.ID: tool}}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	origin := "http://" + tcp.Addr().String()
	fields["haeryong_owner_pairing"], _ = json.Marshal(map[string]string{
		"profile": tool.Locator.Profile, "library_id": "legacy-library", "origin": origin,
		"credential_file": credential, "token_fingerprint": contracts.RawDigest([]byte(canaryToken)),
	})
	raw, _ = json.Marshal(fields)
	if err := os.WriteFile(filepath.Join(root, "config.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := settingsconfig.Open(root, record)
	if err != nil {
		t.Fatal(err)
	}
	registry := newCockpitRegistry(store, nil, principalTools{}, nil, nil)
	defer registry.close()
	if got := registry.health(t.Context(), tool, workspace.Attachment{}, domain.ToolRegistered); got != domain.ToolIncompatible {
		t.Fatalf("legacy pin health = %s", got)
	}
	if _, err := registry.resolve(t.Context(), tool.ID, "", true); !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("legacy pin resolve = %v", err)
	}
	migrated, err := store.Get()
	if err != nil || migrated.Revision != 5 || !reflect.DeepEqual(migrated.Tools[tool.ID], tool) {
		t.Fatalf("D18 registration was not preserved: revision %d, %v", migrated.Revision, err)
	}
	current := tool
	current.Pin.Value = contracts.HaeryongSchemaPin
	if _, err := store.Update(migrated.Revision, func(r *settingsconfig.Record) error {
		r.Tools[tool.ID] = current
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.resolve(t.Context(), tool.ID, "", true); !errors.Is(err, serviceclient.ErrUnavailable) {
		t.Fatalf("absent K2 socket resolved: %v", err)
	}
	// An injected registration cannot bypass the credential ceiling either.
	var credentialReads atomic.Int32
	pin := contracts.HaeryongAPIPin()
	index, err := contracts.HaeryongContract()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []serviceclient.CredentialKind{"owner-pairing", serviceclient.DedicatedClient} {
		_, err := serviceclient.Connect(t.Context(), serviceclient.Registration{
			Tool: current, APIPin: pin, ManifestContract: index,
			Endpoint: serviceclient.Endpoint{Transport: serviceclient.LoopbackCredential, Origin: origin,
				Credential: &serviceclient.CredentialBinding{Tool: tool.ID, Path: credential, Origin: origin, Kind: kind,
					DescribePath: "/aquarium/v1/describe", AllowedManifestPaths: []string{contracts.HaeryongManifestPath},
					VerifyToken: func([]byte) bool { credentialReads.Add(1); return true },
				}},
		})
		if !errors.Is(err, serviceclient.ErrCredential) {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	after, err := os.Stat(credential)
	if err != nil || !reflect.DeepEqual(before.Sys(), after.Sys()) || credentialReads.Load() != 0 {
		t.Fatalf("retired credential touched: %d reads, err %v", credentialReads.Load(), err)
	}
	if err := tcp.SetDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	acceptCount := 0
	for {
		conn, err := tcp.AcceptTCP()
		if err != nil {
			if !errors.Is(err, os.ErrDeadlineExceeded) && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			break
		}
		acceptCount++
		_ = conn.Close()
	}
	if acceptCount != 0 {
		t.Fatalf("legacy TCP canary accepted %d connections", acceptCount)
	}
}

func TestHaeryongReturnedClientStopsOnRegistrationChange(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fresh bool
	}{
		{"cached remote disabled", false},
		{"fresh profile changed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scratch, err := os.MkdirTemp("/tmp", "gul-e21-reg-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(scratch) })
			root, err := filepath.EvalSymlinks(scratch)
			if err != nil {
				t.Fatal(err)
			}
			producer, registration, err := fixturerenderer.StartProducer(root, true)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = producer.Close() })
			tool := registration.Tool
			initial := settingsconfig.Record{Schema: settingsconfig.Schema, Revision: 1, Port: 17423,
				Tools: map[domain.ToolID]domain.ToolRegistration{tool.ID: tool}}
			store, err := settingsconfig.Open(root, initial)
			if err != nil {
				t.Fatal(err)
			}
			registry := newCockpitRegistry(store, nil, principalTools{}, nil, nil)
			defer registry.close()
			target, err := registry.resolveMode(t.Context(), tool.ID, "", true, tc.fresh)
			if err != nil {
				t.Fatal(err)
			}
			defer target.Service.CloseIdleConnections()
			if !tc.fresh {
				cached, err := registry.resolve(t.Context(), tool.ID, "", true)
				if err != nil || cached.Service != target.Service {
					t.Fatalf("did not resolve same cached client: %v", err)
				}
			}
			// Change the stored row between resolver return and the first business
			// request, before the Settings invalidation callback can run.
			if _, err := store.Update(initial.Revision, func(record *settingsconfig.Record) error {
				if tc.fresh {
					tool.Locator.Path = filepath.Join(root, "other-profile")
				} else {
					tool.Remote = false
				}
				record.Tools[tool.ID] = tool
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			response, err := target.Service.Do(t.Context(), "library-status", serviceclient.Request{})
			if response != nil {
				_ = response.Body.Close()
			}
			if response != nil || !errors.Is(err, serviceclient.ErrInstanceChanged) || producer.Counts().Business != 0 {
				t.Fatalf("stale client: err=%v, old socket business=%d", err, producer.Counts().Business)
			}
		})
	}
}
