package controller

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeSelectionOnlyNamesExactInstallationCarrier(t *testing.T) {
	store, _, base, _ := fixture(t)
	meta, err := store.Create(t.Context(), "account-1", "approved")
	if err != nil {
		t.Fatal(err)
	}
	carrier, err := store.Resolve(t.Context(), "account-1", meta.BindingID)
	if err != nil {
		t.Fatal(err)
	}
	if key, err := store.SelectionKey(t.Context(), carrier.AbsolutePath); err != nil || key != meta.CredentialKey {
		t.Fatal("exact native selection refused", err)
	}
	for _, path := range []string{meta.CredentialKey, filepath.Join(base, "outside.json"), store.root + "/../outside.json", filepath.Join(filepath.Dir(store.root), "other-installation", "carrier.json")} {
		if _, err := store.SelectionKey(t.Context(), path); err == nil {
			t.Fatal("selection escaped installation")
		}
	}
	// Selection only names a file. Validation separately rejects a symlink.
	link := filepath.Join(store.root, "symlink.json")
	if err := os.Symlink(carrier.AbsolutePath, link); err != nil {
		t.Fatal(err)
	}
	key, err := store.SelectionKey(t.Context(), link)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Validate(t.Context(), "account-1", key, carrier.ControllerID, carrier.Generation); err == nil {
		t.Fatal("native selection bypassed symlink guard")
	}
	if _, _, err := store.Validate(t.Context(), "different-account", meta.CredentialKey, carrier.ControllerID, carrier.Generation); err == nil {
		t.Fatal("native selection crossed account")
	}
}
