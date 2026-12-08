// Package gaebokchifixture isolates the E24 Gaebokchi binary from host providers.
package gaebokchifixture

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

const BinaryPath = "/tmp/init04-isolated-bins/gaebokchi-v0.1.1"
const binarySHA256 = "9fb792b52a1de7a5de87546811911546a805f05c900a870d9ca640bac62433ff"

type Scenario int

const (
	Complete Scenario = iota
	Incomplete
	InvalidConfig
	SlowCodex
)

type Fixture struct {
	Registration domain.ToolRegistration
	calls        string
}

func New(t *testing.T, scenario Scenario) Fixture {
	t.Helper()
	binary := os.Getenv("GUL_E24_GAEBOKCHI_BIN")
	if binary == "" {
		t.Skip("GUL_E24_GAEBOKCHI_BIN is unset")
	}
	if binary != BinaryPath {
		t.Fatalf("expected isolated Gaebokchi binary at %s, got %s", BinaryPath, binary)
	}
	raw, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if digest := fmt.Sprintf("%x", sha256.Sum256(raw)); digest != binarySHA256 {
		t.Fatalf("Gaebokchi SHA-256 = %s, want %s", digest, binarySHA256)
	}
	tmp, err := filepath.EvalSymlinks("/tmp")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	home, scratch, path := t.TempDir(), t.TempDir(), t.TempDir()
	configDir := filepath.Join(home, ".config", "gaebokchi")
	for _, dir := range []string{configDir, filepath.Join(home, "codex"), filepath.Join(home, "grok")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	config := "codex:\n  - name: work\n    path: ~/codex\ngrok:\n  - name: weekly\n    path: ~/grok\n"
	quota := "printf '%s\\n' '" + codexQuota + "'"
	billing := grokWeekly
	switch scenario {
	case Incomplete:
		quota = `printf '%s\n' '{"id":3,"error":{"code":-32603,"message":"fixture quota failure"}}'`
		billing = strings.Replace(billing, `"creditUsagePercent":33.0,`, "", 1)
	case InvalidConfig:
		config = "invalid_fixture_key: true\n"
	case SlowCodex:
		quota = "exec /bin/sleep 60"
	}
	write := func(file, body string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(file, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(configDir, "config.yaml"), config, 0600)
	write(filepath.Join(path, "codex"), strings.Replace(codexScript, "#QUOTA#", quota, 1), 0700)
	write(filepath.Join(path, "grok"), strings.Replace(grokScript, "#BILLING#", billing, 1), 0700)
	return Fixture{
		Registration: domain.ToolRegistration{
			ID: domain.ToolGaebokchi, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
			Pin:     domain.ToolPin{Kind: domain.PinExactVersion, Value: "v0.1.1"},
			CLI: &domain.ToolCLI{TargetMode: domain.TargetNone, DeadlineMillis: domain.GaebokchiDefaultDeadlineMillis,
				Environment: map[string]string{"HOME": home, "TMPDIR": scratch, "PATH": path}},
		},
		calls: filepath.Join(home, "provider-calls"),
	}
}

func (f Fixture) Calls(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(f.calls)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return strings.Fields(string(raw))
}

// Responses follow codexOK and grokWeekly from the pinned producer's
// test/integration/e2e_test.go.
const codexQuota = `{"id":3,"result":{"rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":{"usedPercent":37,"windowDurationMins":10080,"resetsAt":1790411774},"secondary":null}}}}`
const grokWeekly = `{"jsonrpc":"2.0","id":3,"result":{"config":{"creditUsagePercent":33.0,"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","start":"2026-09-19T15:52:30Z","end":"2026-09-26T15:52:30Z"}}}}`

const codexScript = `#!/bin/sh
printf '%s\n' codex >> "$HOME/provider-calls"
while IFS= read -r request; do
    case "$request" in
        *'"method":"initialize"'*) printf '%s\n' '{"id":1,"result":{"platformOs":"macos"}}' ;;
        *'"method":"account/read"'*) printf '%s\n' '{"id":2,"result":{"account":{"type":"chatgpt","email":"fixture@example.com","planType":"pro"}}}' ;;
        *'"method":"account/rateLimits/read"'*) #QUOTA# ;;
    esac
done
`

const grokScript = `#!/bin/sh
printf '%s\n' grok >> "$HOME/provider-calls"
while IFS= read -r request; do
    case "$request" in
        *'"method":"initialize"'*) printf '%s\n' '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"authMethods":[{"id":"cached_token","name":"cached_token"},{"id":"grok.com","name":"Grok"}],"defaultAuthMethodId":"cached_token"}}' ;;
        *'"method":"authenticate"'*) printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"_meta":{"auth_mode":"Oidc","subscription_tier":"SuperGrok Heavy"}}}' ;;
        *'"method":"_x.ai/billing"'*) printf '%s\n' '#BILLING#' ;;
    esac
done
`
