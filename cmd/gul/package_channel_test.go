//go:build darwin

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/rootkernel/gul/internal/gateway"
	"github.com/rootkernel/gul/internal/host"
)

func candidatePackage(t *testing.T) {
	t.Helper()
	previous := packageChannel
	packageChannel = "candidate"
	t.Cleanup(func() { packageChannel = previous })
}

func TestPackagedCandidateDefaultsAndAdmission(t *testing.T) {
	candidatePackage(t)
	data, port, logs := packageDefaults("/home")
	if data != "/home/Library/Application Support/Gul-candidate-h3" || port != 17431 || logs != "/home/Library/Logs/Gul-candidate-h3" {
		t.Fatal(data, port, logs)
	}
	privateHome := data + "-provider"
	shortHome := candidateProviderHome("/home")
	previousHome := filepath.Join("/home", ".gul-candidate")
	previousData := filepath.Join("/home", "Library", "Application Support", "Gul-candidate")
	if err := guardDeliveryCommand("/home", "desktop", gateway.Codex169Candidate, shortHome, "", data, "/production", ""); err != nil {
		t.Fatal("default candidate provider HOME refused", err)
	}
	if err := guardDeliveryCommand("/home", "desktop", gateway.StartRecoveryCandidate, shortHome, "", data, "/production", ""); err != nil {
		t.Fatal("Start recovery candidate provider HOME refused", err)
	}
	freshData := filepath.Join("/home", "startup-ancestry-check")
	if err := guardDeliveryCommand("/home", "desktop", gateway.StartupAncestryCandidate, freshData+"-provider", "/image", freshData, "/production", ""); err != nil {
		t.Fatal("isolated startup ancestry candidate refused", err)
	}
	if err := guardDeliveryCommand("/home", "desktop", gateway.StartupOwnershipCandidate, freshData+"-provider", "/image", freshData, "/production", ""); err != nil {
		t.Fatal("isolated startup ownership candidate refused", err)
	}
	if err := guardDeliveryCommand("/home", "desktop", gateway.StartupOwnershipCandidate, previousHome+"-provider", "/image", previousHome, "/production", ""); !errors.Is(err, gateway.ErrIdentity) {
		t.Fatal("startup ancestry candidate reused the original provider HOME as Gul data", err)
	}
	if err := guardDeliveryCommand("/home", "desktop", gateway.StartupOwnershipCandidate, shortHome, "", previousData, "/production", ""); !errors.Is(err, gateway.ErrIdentity) {
		t.Fatal("startup ownership candidate reused the original Gul data", err)
	}
	if err := guardDeliveryCommand("/home", "desktop", gateway.FinalCodex169Candidate, shortHome, "", data, "/production", ""); err != nil {
		t.Fatal("final candidate offline wizard refused", err)
	}
	if err := guardDeliveryCommand("/home", "desktop", gateway.FinalCodex169Candidate, "/home/.gul-candidate-ar", "/image", data, "/production", ""); !errors.Is(err, gateway.ErrIdentity) {
		t.Fatal("final candidate admitted retained approval state", err)
	}
	for _, retained := range []string{
		filepath.Join("/home", ".gul-candidate-f"),
		filepath.Join("/home", "Library", "Application Support", "Gul-candidate-final"),
		filepath.Join("/home", ".gul-candidate-q"),
		filepath.Join("/home", "Library", "Application Support", "Gul-candidate-quiescence"),
	} {
		if err := guardDeliveryCommand("/home", "desktop", gateway.H3ReleaseCandidate, retained, "/image", data, "/production", ""); !errors.Is(err, gateway.ErrIdentity) {
			t.Fatal("H3 release candidate reused an earlier candidate root as provider HOME", err)
		}
		if err := guardDeliveryCommand("/home", "desktop", gateway.H3ReleaseCandidate, shortHome, "/image", retained, "/production", ""); !errors.Is(err, gateway.ErrIdentity) {
			t.Fatal("H3 release candidate reused an earlier candidate root as Gul data", err)
		}
	}
	if len(filepath.Join(shortHome, "Library", "Caches", "Gul", "runtime", "g-4294967295", "rpc.sock")) >= 104 {
		t.Fatal("candidate default exceeds macOS socket budget")
	}
	if err := guardDeliveryCommand("/home", "desktop", gateway.Codex169Candidate, privateHome, "", data, "/production", ""); err != nil {
		t.Fatal("offline wizard refused", err)
	}
	for _, input := range []struct{ mode, selection, home, image, tailnet string }{
		{"diagnose", gateway.Codex169Candidate, privateHome, "", ""},
		{"desktop", "", privateHome, "", ""},
		{"desktop", gateway.FixedH3Candidate, privateHome, "/image", ""},
		{"desktop", gateway.StartupAncestryCandidate, previousHome, "/image", ""},
		{"desktop", gateway.StartupOwnershipCandidate, previousHome, "/image", ""},
		{"desktop", gateway.StartupOwnershipCandidate, previousData, "/image", ""},
		{"desktop", gateway.Codex169Candidate, "/other", "", ""},
		{"desktop", gateway.Codex169Candidate, filepath.Join(data, "provider-home"), "", ""},
		{"desktop", gateway.Codex169Candidate, privateHome, "relative", ""},
		{"desktop", gateway.Codex169Candidate, privateHome, "/image", "host.ts.net:443"},
	} {
		if err := guardDeliveryCommand("/home", input.mode, input.selection, input.home, input.image, data, "/production", input.tailnet); !errors.Is(err, gateway.ErrIdentity) {
			t.Fatalf("unsafe candidate admitted: %+v %v", input, err)
		}
	}
}

func TestPackagedCandidateOfflineDesktopWithoutQualificationFlags(t *testing.T) {
	candidatePackage(t)
	// Keep checks runnable while another candidate owns its default port.
	c := commandConfig(t)
	home := filepath.Dir(c.DataDirectory)
	if err := os.MkdirAll(filepath.Join(home, "Library", "Application Support"), 0700); err != nil {
		t.Fatal(err)
	}
	opened := false
	err := runCommand(t.Context(), []string{"--port", strconv.Itoa(c.Port)}, func(view host.Attachment, closeWindow func()) error {
		opened = true
		if view.Origin != "https://127.0.0.1:"+strconv.Itoa(c.Port) || view.SetupCredential == "" || view.DesktopCredential == "" {
			t.Fatal("offline first-run attachment unavailable")
		}
		if err := gateway.ValidateDevelopmentCandidate(gateway.H3ReleaseCandidate, candidateProviderHome(home)); err != nil {
			t.Fatal("candidate provider namespace not protected", err)
		}
		closeWindow()
		return nil
	})
	if err != nil || !opened {
		t.Fatal("no-flags candidate did not open", err)
	}
	if _, err := os.Lstat(filepath.Join(home, "Library", "Application Support", "Gul")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("candidate touched production data", err)
	}
}
