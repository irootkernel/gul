package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/domain"
)

func configRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	return root
}
func initial() Record { return Record{Schema: Schema, Revision: 1, Port: 17423} }
func TestConversationRetentionLoadsLegacyAndSurvivesSettingsUpdates(t *testing.T) {
	root := configRoot(t)
	store, err := Open(root, initial())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if retention, err := saved.ConversationRetention(); err != nil || retention != 30*24*time.Hour {
		t.Fatal("legacy settings lost the default retention", err)
	}
	saved, err = store.Update(saved.Revision, func(r *Record) error {
		r.ConversationRetentionDays = 7
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Update(saved.Revision, func(r *Record) error {
		r.Defaults.Model = "model"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	saved, err = Load(root)
	if err != nil {
		t.Fatal(err)
	}
	effective := Effective(saved, Record{Port: 17425}, map[string]bool{"port": true})
	if retention, err := effective.ConversationRetention(); err != nil || retention != 7*24*time.Hour || effective.Defaults.Model != "model" {
		t.Fatal("settings save or flag precedence lost the retention", err)
	}
	before, err := os.ReadFile(filepath.Join(root, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(saved.Revision, func(r *Record) error {
		r.ConversationRetentionDays = 106752
		return nil
	}); !errors.Is(err, ErrInvalid) {
		t.Fatal("overflowing retention was accepted", err)
	}
	after, err := os.ReadFile(filepath.Join(root, "config.json"))
	if err != nil || string(before) != string(after) {
		t.Fatal("invalid retention rewrote saved settings", err)
	}
}

func TestConversationRetentionRejectsInvalidJSONAndDurationOverflow(t *testing.T) {
	for _, value := range []string{"-1", "0.5", "4294967296", "106752"} {
		t.Run(value, func(t *testing.T) {
			root := configRoot(t)
			body := `{"schema":"gul.config/v1","revision":1,"port":17423,"conversation_retention_days":` + value + `}`
			if err := os.WriteFile(filepath.Join(root, "config.json"), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(root); !errors.Is(err, ErrInvalid) {
				t.Fatal("invalid retention loaded", err)
			}
		})
	}
	if duration, err := (Record{ConversationRetentionDays: 106751}).ConversationRetention(); err != nil || duration <= 0 {
		t.Fatal("representable retention rejected", err)
	}
}

func TestConfigCASDurableAcrossStoresAndFlagPrecedence(t *testing.T) {
	root := configRoot(t)
	a, err := Open(root, initial())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(root, Record{Port: 9})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	success, conflicts := 0, 0
	for _, s := range []*Store{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Update(1, func(r *Record) error { r.Defaults.Model = "model"; return nil })
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				success++
			} else if errors.Is(err, ErrConflict) {
				conflicts++
			} else {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if success != 1 || conflicts != 1 {
		t.Fatalf("success %d conflicts %d", success, conflicts)
	}
	r, err := Load(root)
	if err != nil || r.Revision != 2 || r.Port != 17423 || r.Defaults.Model != "model" {
		t.Fatal(r, err)
	}
	_, err = a.Update(r.Revision, func(r *Record) error { r.Port = 17424; return nil })
	if err != nil {
		t.Fatal(err)
	}
	saved, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	overridden := Effective(saved, Record{Port: 17425}, map[string]bool{"port": true})
	if overridden.Port != 17425 || saved.Port != 17424 || Effective(saved, Record{}, nil).Port != 17424 {
		t.Fatal("flag/saved/restart precedence")
	}
	for _, name := range []string{"config.json", "config.lock"} {
		info, err := os.Stat(filepath.Join(root, name))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal(info, err)
		}
	}
}
func TestConfigRejectsUnsafeOrAmbiguousStateWithoutRepair(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(string) error
	}{
		{"public file", func(root string) error { return os.WriteFile(filepath.Join(root, "config.json"), []byte("{}"), 0644) }},
		{"duplicate key", func(root string) error {
			return os.WriteFile(filepath.Join(root, "config.json"), []byte(`{"schema":"gul.config/v1","revision":1,"port":17423,"port":17424}`), 0600)
		}},
		{"case alias duplicate", func(root string) error {
			return os.WriteFile(filepath.Join(root, "config.json"), []byte(`{"schema":"gul.config/v1","revision":1,"port":17423,"Port":17424}`), 0600)
		}},
		{"oversized", func(root string) error {
			return os.WriteFile(filepath.Join(root, "config.json"), make([]byte, maximumBytes+1), 0600)
		}},
		{"root readable by group", func(root string) error {
			if err := os.WriteFile(filepath.Join(root, "config.json"), []byte(`{"schema":"gul.config/v1","revision":1,"port":17423}`), 0600); err != nil {
				return err
			}
			return os.Chmod(root, 0750)
		}},
		{"unknown field", func(root string) error {
			return os.WriteFile(filepath.Join(root, "config.json"), []byte(`{"schema":"gul.config/v1","revision":1,"port":17423,"secret":"not-allowed"}`), 0600)
		}},
		{"symlink", func(root string) error {
			p := filepath.Join(root, "elsewhere")
			if err := os.WriteFile(p, []byte("{}"), 0600); err != nil {
				return err
			}
			return os.Symlink(p, filepath.Join(root, "config.json"))
		}},
		{"hardlink", func(root string) error {
			p := filepath.Join(root, "elsewhere")
			if err := os.WriteFile(p, []byte("{}"), 0600); err != nil {
				return err
			}
			return os.Link(p, filepath.Join(root, "config.json"))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := configRoot(t)
			if err := tc.prepare(root); err != nil {
				t.Fatal(err)
			}
			before, _ := os.Lstat(filepath.Join(root, "config.json"))
			if _, err := Open(root, initial()); err == nil {
				t.Fatal("accepted unsafe state")
			}
			after, _ := os.Lstat(filepath.Join(root, "config.json"))
			if !os.SameFile(before, after) {
				t.Fatal("replaced rejected input")
			}
		})
	}
}
func TestConfigRejectedPatchAndReturnedSlicesDoNotChangeSavedState(t *testing.T) {
	root := configRoot(t)
	seed := initial()
	seed.WorkspaceRoots = []string{root}
	s, err := Open(root, seed)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Get()
	if err != nil {
		t.Fatal(err)
	}
	r.WorkspaceRoots[0] = "/foreign"
	_, err = s.Update(1, func(r *Record) error { r.WorkspaceRoots = []string{"/a/.dolgorae/private"}; return nil })
	if !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	got, err := Load(root)
	if err != nil || got.Revision != 1 || got.WorkspaceRoots[0] != root {
		t.Fatal(got, err)
	}
}

func TestToolsPersistInPrivateRevisionedConfig(t *testing.T) {
	root := configRoot(t)
	path := filepath.Join(root, "config.json")
	if err := os.WriteFile(path, []byte(`{"schema":"gul.config/v1","revision":9,"port":17423,"defaults":{"model":"existing"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(root, initial())
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := store.Get()
	if err != nil || len(legacy.Tools) != 0 || legacy.Defaults.Model != "existing" {
		t.Fatal(legacy, err)
	}
	reg := domain.ToolRegistration{
		ID: domain.ToolGaori, Enabled: true,
		Locator:      domain.ToolLocator{Kind: domain.LocatorBinary, Path: filepath.Join(root, "gaori")},
		Pin:          domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1", Max: "3"},
		WorkspaceIDs: []string{"ws"},
		CLI:          &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--repo", HandshakeArgv: []string{"version", "--json"}, Environment: map[string]string{"PATH": ""}},
	}
	saved, err := store.Update(legacy.Revision, func(rec *Record) error {
		rec.Tools = map[domain.ToolID]domain.ToolRegistration{reg.ID: reg}
		return nil
	})
	if err != nil || saved.Revision != 10 {
		t.Fatal(saved, err)
	}
	saved.Tools[reg.ID].WorkspaceIDs[0] = "modified"
	saved.Tools[reg.ID].CLI.HandshakeArgv[0] = "modified"
	saved.Tools[reg.ID].CLI.Environment["PATH"] = "modified"
	if reg.WorkspaceIDs[0] != "ws" || reg.CLI.HandshakeArgv[0] != "version" || reg.CLI.Environment["PATH"] != "" {
		t.Fatal("commit result aliases nested caller fields")
	}
	reopened, err := Open(root, Record{})
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := reopened.Get()
	if err != nil || persisted.Tools[reg.ID].WorkspaceIDs[0] != "ws" || persisted.Tools[reg.ID].CLI.Environment["PATH"] != "" {
		t.Fatal(persisted, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = reopened.Update(9, func(*Record) error { t.Fatal("stale mutation ran"); return nil })
	if !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	_, err = reopened.Update(10, func(rec *Record) error { rec.Tools[domain.ToolDolgorae] = reg; return nil })
	if !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatal("rejected updates changed config", err)
	}
}

func TestDolgoraeModeDefaultsAndExplicitFalseRoundTrip(t *testing.T) {
	root := configRoot(t)
	store, err := Open(root, initial())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if enabled, autoStart := saved.DolgoraeMode(); !enabled || !autoStart || saved.DolgoraeEnabled != nil || saved.DolgoraeAutoStart != nil {
		t.Fatalf("legacy mode = %v %v with record %+v", enabled, autoStart, saved)
	}
	off := false
	saved, err = store.Update(saved.Revision, func(r *Record) error {
		r.DolgoraeEnabled = &off
		r.DolgoraeAutoStart = &off
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(saved.Revision, func(r *Record) error { r.Defaults.Theme = "dark"; return nil }); err != nil {
		t.Fatal(err)
	}
	saved, err = Load(root)
	if err != nil {
		t.Fatal(err)
	}
	host := Effective(saved, Record{Port: 17425}, map[string]bool{"port": true})
	if enabled, autoStart := host.DolgoraeMode(); enabled || autoStart || host.Port != 17425 {
		t.Fatalf("saved mode = %v %v, effective port = %d", enabled, autoStart, host.Port)
	}
}

func TestHaeryongLegacyConfigMigration(t *testing.T) {
	root := configRoot(t)
	store, err := Open(root, initial())
	if err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root, Profile: "fixture"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: "sha256:" + strings.Repeat("a", 64)}}
	if _, err := store.Update(1, func(r *Record) error {
		r.Tools = map[domain.ToolID]domain.ToolRegistration{reg.ID: reg}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "config.json")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	duplicate := append(original[:len(original)-1:len(original)-1], []byte(`,"haeryong_owner_pairing":null,"HAERYONG_OWNER_PAIRING":null}`)...)
	if err := os.WriteFile(path, duplicate, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Load accepted duplicate retired keys: %v", err)
	}
	if _, err := Open(root, initial()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Open accepted duplicate retired keys: %v", err)
	}
	if bytes, err := os.ReadFile(path); err != nil || string(bytes) != string(duplicate) {
		t.Fatal("duplicate-key rejection rewrote config")
	}
	body := append(original[:len(original)-1:len(original)-1], []byte(`,"HAERYONG_OWNER_PAIRING":{"credential_file":"/fixture/never-open","origin":"http://127.0.0.1:1"}}`)...)
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	before, err := Load(root)
	if err != nil || before.Revision != 2 || !reflect.DeepEqual(before.Tools[reg.ID], reg) {
		t.Fatalf("read-only legacy record: %+v, %v", before, err)
	}
	readback, _ := os.ReadFile(path)
	if string(readback) != string(body) {
		t.Fatal("Load changed config bytes")
	}
	store, err = Open(root, initial())
	if err != nil {
		t.Fatal(err)
	}
	after, err := store.Get()
	if err != nil || after.Revision != 3 || !reflect.DeepEqual(after.Tools[reg.ID], reg) {
		t.Fatalf("migrated record: %+v, %v", after, err)
	}
	raw, _ := os.ReadFile(path)
	var got, want map[string]json.RawMessage
	if json.Unmarshal(raw, &got) != nil || json.Unmarshal(original, &want) != nil {
		t.Fatal("invalid config bytes")
	}
	want["revision"] = json.RawMessage("3")
	if !reflect.DeepEqual(got, want) {
		t.Fatal("migration changed another config field")
	}
	if _, err := Open(root, initial()); err != nil {
		t.Fatal(err)
	}
	if after, err := store.Get(); err != nil || after.Revision != 3 {
		t.Fatalf("reopen revision: %d, %v", after.Revision, err)
	}
}

func TestLegacySanhoNonStandardHandshakeLoadsWithoutStartupFailure(t *testing.T) {
	root := configRoot(t)
	legacy := domain.ToolRegistration{
		ID:      domain.ToolSanho,
		Enabled: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: "/tmp/fixture/sanho"},
		Pin:     domain.ToolPin{Kind: domain.PinVersionRange, Min: "v0.2.10"},
		CLI: &domain.ToolCLI{
			TargetMode:    domain.TargetCWD,
			HandshakeArgv: []string{"version", "--custom", "--json"},
			Environment:   map[string]string{"PATH": "/usr/bin:/bin", "SANHO_HOME": "/tmp/sanho", "GIT_OPTIONAL_LOCKS": "0"},
		},
	}
	rec := initial()
	rec.Tools = map[domain.ToolID]domain.ToolRegistration{domain.ToolSanho: legacy}
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "config.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root)
	if err != nil {
		t.Fatalf("legacy non-standard Sanho handshake crashed config Load: %v", err)
	}
	if got := loaded.Tools[domain.ToolSanho].CLI.HandshakeArgv; !reflect.DeepEqual(got, legacy.CLI.HandshakeArgv) {
		t.Fatalf("handshake_argv = %q, want %q", got, legacy.CLI.HandshakeArgv)
	}
	store, err := Open(root, initial())
	if err != nil {
		t.Fatalf("legacy non-standard Sanho handshake crashed config Open: %v", err)
	}
	persisted, err := store.Get()
	if err != nil || !reflect.DeepEqual(persisted.Tools[domain.ToolSanho].CLI.HandshakeArgv, legacy.CLI.HandshakeArgv) {
		t.Fatalf("store Get after Open: %+v, %v", persisted.Tools[domain.ToolSanho], err)
	}
}

func TestStoredHaepariCarrierRegistrationFailsClosed(t *testing.T) {
	mulgae := domain.ToolRegistration{ID: domain.ToolMulgae, Enabled: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: "/tmp/fixture/mulgae"},
		Pin:     domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"},
	}
	for name, environment := range map[string]map[string]string{
		"declared": {"HAEPARI_HOME": ""}, "parent": {"HAEPARI_PARENT_CONTEXT": ""}, "grant": {"HAEPARI_LOCK_GRANT": "stored-grant"},
	} {
		t.Run(name, func(t *testing.T) {
			root := configRoot(t)
			record := initial()
			mulgae.CLI = &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--project-root", Environment: environment}
			record.Tools = map[domain.ToolID]domain.ToolRegistration{domain.ToolMulgae: mulgae}
			body, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "config.json"), body, 0600); err != nil {
				t.Fatal(err)
			}
			_, err = Load(root)
			if name == "declared" && err != nil || name != "declared" && !errors.Is(err, ErrInvalid) {
				t.Fatalf("load: %v", err)
			}
		})
	}
}

// A Mulgae row saved before E26-T2 may lack PATH or use the `--contract`
// probe. Settings refuses such a row at save time, but a stored one must still
// load: only Reviews reports incompatible (REQ-MULGAE-001).
func TestStoredLegacyMulgaeRowsLoad(t *testing.T) {
	for name, cli := range map[string]*domain.ToolCLI{
		"PATH-less":        {TargetMode: domain.TargetFlag, TargetFlag: "--project-root"},
		"--contract probe": {TargetMode: domain.TargetFlag, TargetFlag: "--project-root", HandshakeArgv: []string{"version", "--contract", "--json"}, Environment: map[string]string{"PATH": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			root := configRoot(t)
			legacy := domain.ToolRegistration{ID: domain.ToolMulgae, Enabled: true,
				Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: "/tmp/fixture/mulgae"},
				Pin:     domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"}, CLI: cli}
			if domain.MulgaeSaveValid(legacy) {
				t.Fatal("fixture row should fail the save-time rule")
			}
			rec := initial()
			rec.Tools = map[domain.ToolID]domain.ToolRegistration{domain.ToolMulgae: legacy}
			raw, err := json.Marshal(rec)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "config.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			store, err := Open(root, initial())
			if err != nil {
				t.Fatalf("legacy Mulgae row broke config Open: %v", err)
			}
			persisted, err := store.Get()
			if err != nil || !reflect.DeepEqual(persisted.Tools[domain.ToolMulgae], legacy) {
				t.Fatalf("store Get after Open: %+v, %v", persisted.Tools[domain.ToolMulgae], err)
			}
		})
	}
}
