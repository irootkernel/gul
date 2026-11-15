package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	authcore "github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/delivery/api"
)

func TestFunctionalHistoricalBootstrapRejectsWrongProofAndCredentials(t *testing.T) {
	instance, challenge, credential := authcore.NewSecret(), authcore.NewSecret(), authcore.NewSecret()
	valid := map[string]string{"instance": instance, "challenge": challenge, "setupCredential": credential}
	body, _ := json.Marshal(valid)
	if got, err := decodeHistoricalBootstrap(body, instance, challenge); err != nil || got != credential {
		t.Fatal("valid historical proof rejected")
	}
	for _, field := range []string{"instance", "challenge", "setupCredential", "desktopCredential", "unknown"} {
		changed := map[string]string{}
		for k, v := range valid {
			changed[k] = v
		}
		changed[field] = "PRIVATE-CREDENTIAL"
		body, _ = json.Marshal(changed)
		if _, err := decodeHistoricalBootstrap(body, instance, challenge); err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatal("invalid historical proof admitted or exposed", field)
		}
	}
	for _, body := range [][]byte{append(append([]byte(nil), body...), []byte("{}")...), []byte(strings.Repeat(" ", 4097))} {
		if _, err := decodeHistoricalBootstrap(body, instance, challenge); err == nil {
			t.Fatal("unbounded or trailing response admitted")
		}
	}
}

func TestFunctionalHistoricalOwnerIsPrivateAndBoundToSpawnedPID(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "core.json")
	owner := historicalOwner{Version: 1, PID: os.Getpid(), Origin: "https://127.0.0.1:12345", Instance: authcore.NewSecret(), Capability: authcore.NewSecret()}
	body, _ := json.Marshal(owner)
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := historicalOwnerFor(root, owner.Origin, owner.PID); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		origin string
		pid    int
	}{{owner.Origin, owner.PID + 1}, {"https://127.0.0.1:23456", owner.PID}} {
		if _, err := historicalOwnerFor(root, test.origin, test.pid); err == nil {
			t.Fatal("foreign owner admitted")
		}
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := historicalOwnerFor(root, owner.Origin, owner.PID); err == nil {
		t.Fatal("public owner file admitted")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Link(path, alias); err != nil {
		t.Fatal(err)
	}
	if _, err := historicalOwnerFor(root, owner.Origin, owner.PID); err == nil {
		t.Fatal("hardlinked owner admitted")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(alias, path); err != nil {
		t.Fatal(err)
	}
	if _, err := historicalOwnerFor(root, owner.Origin, owner.PID); err == nil {
		t.Fatal("symlink owner admitted")
	}
}

func TestFunctionalHistoricalWorkspaceUsesOnlyBoundPublicRoute(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method != http.MethodPost || q.URL.Path != historicalWorkspaceRoute || q.Header.Get("Origin") == "" ||
			q.Header.Get(api.BrowserHeader) != "1" || q.Header.Get("Cookie") != "session=test" || q.Header.Get(api.CSRFHeader) != "csrf-test" ||
			q.Header.Get("Connect-Protocol-Version") != "1" || q.Header.Get("X-Gul-Native-Host") != "" {
			t.Error("wrong historical route or auth boundary")
		}
		var body map[string]string
		if json.NewDecoder(q.Body).Decode(&body) != nil || len(body) != 2 || body["rootId"] != "root-1" || body["relativePath"] != "." {
			t.Error("wrong historical workspace request")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{\"workspace\":{\"workspaceId\":\"historical-workspace\"}}"))
	}))
	defer server.Close()
	r := &runner{http: server.Client(), origin: server.URL, cookie: "session=test", csrf: "csrf-test"}
	if id, err := r.registerHistoricalWorkspace(context.Background()); err != nil || id != "historical-workspace" {
		t.Fatal(id, err)
	}
}

func TestFunctionalBuildReplacementImageSelectionIsCaseOnly(t *testing.T) {
	images := map[string]image{}
	for i, name := range []string{"gul", "h3", "codex", "companion", "driver", "previous_gul"} {
		images[name] = image{Path: "/private/" + name, SHA256: strings.Repeat(string(rune('a'+i)), 64)}
	}
	if names, err := functionalImageNames("gul-build-replacement", previousGulCommit, images); err != nil || len(names) != 6 {
		t.Fatal(names, err)
	}
	for _, selected := range []string{"core", "worker-recovery", "accepted-loss-draft", "accepted-deadline-draft"} {
		if _, err := functionalImageNames(selected, previousGulCommit, images); err == nil {
			t.Fatal("historical path entered another case", selected)
		}
	}
	if _, err := functionalImageNames("gul-build-replacement", "wrong", images); err == nil {
		t.Fatal("unknown historical source admitted")
	}
	previous := images["previous_gul"]
	images["previous_gul"] = images["gul"]
	if _, err := functionalImageNames("gul-build-replacement", previousGulCommit, images); err == nil {
		t.Fatal("same image admitted")
	}
	images["previous_gul"] = previous
	delete(images, "h3")
	if _, err := functionalImageNames("gul-build-replacement", previousGulCommit, images); err == nil {
		t.Fatal("incomplete inventory admitted")
	}
}
