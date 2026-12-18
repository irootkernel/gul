package serviceclient

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func k2Registration(t *testing.T) Registration {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "gul-e21-k2-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	tool := domain.ToolRegistration{ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root, Profile: "fixture"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin}}
	reg, err := HaeryongK2Registration(tool)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(reg.Endpoint.SocketPath), 0700); err != nil {
		t.Fatal(err)
	}
	return reg
}

func k2Describe(reg Registration) contracts.Describe {
	pin := reg.APIPin
	return contracts.Describe{Schema: "aquarium.describe/v1", Tool: pin.Tool, ToolVersion: "1", InstanceID: "fixture",
		Manifest: contracts.HaeryongManifestPath, Events: []contracts.EventSource{HaeryongLibraryEvents},
		API: []contracts.API{{Base: pin.Base, Contract: pin.ContractKind, Envelope: pin.Envelope, Digest: pin.ContractDigest}},
	}
}

func serveK2(t *testing.T, path string, handler http.HandlerFunc) {
	t.Helper()
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	server := &http.Server{Handler: handler}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
}

func TestHaeryongK2SocketSwap(t *testing.T) {
	reg := k2Registration(t)
	path := reg.Endpoint.SocketPath
	listener := func(business, manifest, resumes *atomic.Int32) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case describePath:
				_ = json.NewEncoder(w).Encode(k2Describe(reg))
			case contracts.HaeryongManifestPath:
				manifest.Add(1)
				_, _ = w.Write(contracts.HaeryongManifestBytes())
			case HaeryongLibraryEvents.Path:
				business.Add(1)
				if r.Header.Get("Last-Event-ID") != "" {
					resumes.Add(1)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte(": ready\n\n"))
			default:
				business.Add(1)
				w.WriteHeader(http.StatusOK)
			}
		}
	}
	var oldBusiness, oldManifest, oldResume, business, manifest, resumes atomic.Int32
	serveK2(t, path, listener(&oldBusiness, &oldManifest, &oldResume))
	old, err := Connect(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	defer old.CloseIdleConnections()
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	serveK2(t, path, listener(&business, &manifest, &resumes))
	if response, err := old.Do(t.Context(), "library-projects", Request{}); !errors.Is(err, ErrInstanceChanged) {
		if response != nil {
			response.Body.Close()
		}
		t.Fatalf("stale read: %v", err)
	}
	if stream, err := old.OpenSSE(t.Context(), 0, Request{}, "old:42"); !errors.Is(err, ErrInstanceChanged) {
		if stream != nil {
			stream.Close()
		}
		t.Fatalf("stale SSE: %v", err)
	}
	if oldBusiness.Load() != 0 || business.Load() != 0 || manifest.Load() != 0 || resumes.Load() != 0 {
		t.Fatal("stale request crossed a socket generation")
	}
	fresh, err := Connect(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.CloseIdleConnections()
	response, err := fresh.Do(t.Context(), "library-projects", Request{})
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	stream, err := fresh.OpenSSE(t.Context(), 0, Request{}, "")
	if err != nil {
		t.Fatal(err)
	}
	stream.Close()
	if manifest.Load() != 1 || business.Load() != 2 || resumes.Load() != 0 || old.BindingIdentity() == fresh.BindingIdentity() {
		t.Fatal("fresh generation did not start after pin-verified discovery with a clean cursor")
	}
}

func TestHaeryongK2DescribeBindsBeforeManifest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		change  func(*contracts.Describe)
		fetches int32
	}{
		{"wrong manifest", func(d *contracts.Describe) { d.Manifest = "/api/v1/projects" }, 0},
		{"wrong API", func(d *contracts.Describe) { d.API[0].Envelope = "other" }, 0},
		{"missing instance", func(d *contracts.Describe) { d.InstanceID = "" }, 0},
		{"wrong resync", func(d *contracts.Describe) { d.Events[0].ResyncEvent = "wrong" }, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg := k2Registration(t)
			desc := k2Describe(reg)
			tc.change(&desc)
			var count atomic.Int32
			serveK2(t, reg.Endpoint.SocketPath, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == describePath {
					_ = json.NewEncoder(w).Encode(desc)
				} else {
					count.Add(1)
					_, _ = w.Write(contracts.HaeryongManifestBytes())
				}
			})
			if _, err := Connect(t.Context(), reg); !errors.Is(err, contracts.ErrIncompatible) || count.Load() != tc.fetches {
				t.Fatalf("discovery: %v, %d manifest fetches", err, count.Load())
			}
		})
	}
}

func TestHaeryongK2PathBytesAndResync(t *testing.T) {
	root := t.TempDir()
	physical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	// A UTF-8 component puts the physical path beyond sun_path.
	long := filepath.Join(physical, strings.Repeat("가", 36))
	if err := os.Mkdir(long, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := HaeryongSocketPath(long); !errors.Is(err, ErrSocketPathLength) {
		t.Fatalf("registration: %v", err)
	}
	if _, err := (&socketBinding{path: filepath.Join(long, "api.sock")}).dial(context.Background(), "", ""); !errors.Is(err, ErrSocketPathLength) || !errors.Is(err, ErrUnixSocketPathLength) || strings.Contains(err.Error(), "Haeryong") {
		t.Fatalf("dial: %v", err)
	}
	for _, tc := range []struct {
		id, data string
		ok       bool
	}{
		{"epoch:15", `{"stream_epoch":"epoch","head":"15","resume_cursor":"epoch:15"}`, true},
		{"other:15", `{"stream_epoch":"epoch","head":"15","resume_cursor":"epoch:15"}`, false},
		{"epoch:15", `{"stream_epoch":"different","head":"15","resume_cursor":"epoch:15"}`, false},
		{"epoch:15", `{"stream_epoch":"epoch","head":"16","resume_cursor":"epoch:15"}`, false},
		{"epoch:15", `{"stream_epoch":"epoch","head":"15","resume_cursor":"epoch:16"}`, false},
	} {
		got, err := HaeryongResyncCursor(SSEEvent{ID: tc.id, HasID: true, Resync: true, Data: tc.data})
		if (err == nil) != tc.ok || tc.ok && got != tc.id || !tc.ok && got != "" {
			t.Fatalf("resync %s: %q, %v", tc.data, got, err)
		}
	}
}
