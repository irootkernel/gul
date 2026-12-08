//go:build unix

// Package gaebokchifixture isolates the E24 Gaebokchi binary from host providers.
package gaebokchifixture

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/domain"
)

const (
	BinaryEnv    = "GUL_E24_GAEBOKCHI_BIN"
	BinaryPath   = "/tmp/init04-isolated-bins/gaebokchi-v0.1.1"
	BinaryCommit = "8c06acf2ea8c22afd977fef103a4d582330b9a7c"
	BinarySHA256 = "9fb792b52a1de7a5de87546811911546a805f05c900a870d9ca640bac62433ff"

	EPIC016BinaryEnv    = "GUL_E25_GAEBOKCHI_BIN"
	EPIC016BinaryPath   = "/tmp/init04-isolated-bins/gaebokchi-epic016"
	EPIC016BinaryCommit = "5b81368c7124c7cdc8535f3e2eec914df79c3de1"
	EPIC016BinarySHA256 = "017ae27b30cfc5b9aaa2b2e9ddd8b84665408706b9001f4c66a75c79a2eb80e1"

	DisplayText = "<script>"
)

type Scenario int

const (
	Complete Scenario = iota
	Incomplete
	InvalidConfig
	SlowCodex
	BlockedForBusy
	HangNoOutput
)

type Fixture struct {
	Root         string
	Registration domain.ToolRegistration
	binary       string
}

func requirePinnedBinary(t *testing.T, envName, wantPath, wantSHA string) string {
	t.Helper()
	binary := os.Getenv(envName)
	if binary == "" {
		t.Skip(envName + " is unset")
	}
	if binary != wantPath {
		t.Fatalf("%s must identify %s", envName, wantPath)
	}
	info, err := os.Stat(binary)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		t.Fatalf("Gaebokchi pin %s is not executable: %v", binary, err)
	}
	raw, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if digest := fmt.Sprintf("%x", sha256.Sum256(raw)); digest != wantSHA {
		t.Fatalf("Gaebokchi SHA-256 = %s, want %s", digest, wantSHA)
	}
	return binary
}

// RequireBinary verifies the opt-in v0.1.1 executable before any fixture uses it.
func RequireBinary(t *testing.T) string {
	t.Helper()
	return requirePinnedBinary(t, BinaryEnv, BinaryPath, BinarySHA256)
}

// RequireEPIC016Binary verifies the opt-in EPIC-016 v0.1.2 executable before any fixture uses it.
func RequireEPIC016Binary(t *testing.T) string {
	t.Helper()
	return requirePinnedBinary(t, EPIC016BinaryEnv, EPIC016BinaryPath, EPIC016BinarySHA256)
}

func New(t *testing.T, scenario Scenario) Fixture {
	t.Helper()
	return newWithBinary(t, RequireBinary(t), domain.ToolPin{Kind: domain.PinExactVersion, Value: "v0.1.1"}, scenario)
}

func NewEPIC016(t *testing.T, scenario Scenario) Fixture {
	t.Helper()
	return newWithBinary(t, RequireEPIC016Binary(t), domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"}, scenario)
}

func newWithBinary(t *testing.T, binary string, pin domain.ToolPin, scenario Scenario) Fixture {
	t.Helper()
	tmp, err := filepath.EvalSymlinks("/tmp")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	root, err := os.MkdirTemp(tmp, "gul-e25-gaebokchi-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Errorf("remove Gaebokchi fixture: %v", err)
		}
		if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Gaebokchi fixture root did not reach ENOENT: %v", err)
		}
	})
	home, scratch, path := filepath.Join(root, "home"), filepath.Join(root, "tmp"), filepath.Join(root, "providers")
	configDir := filepath.Join(home, ".config", "gaebokchi")
	for _, dir := range []string{configDir, filepath.Join(home, "provider-env"), filepath.Join(home, "codex"), filepath.Join(home, "grok"), scratch, path} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	f := Fixture{
		Root: root, binary: binary,
		Registration: domain.ToolRegistration{
			ID: domain.ToolGaebokchi, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
			Pin:     pin,
			CLI: &domain.ToolCLI{TargetMode: domain.TargetNone, DeadlineMillis: domain.GaebokchiDefaultDeadlineMillis,
				Environment: map[string]string{"HOME": home, "TMPDIR": scratch, "PATH": path}},
		},
	}
	write(t, filepath.Join(path, "codex"), codexScript, 0700)
	write(t, filepath.Join(path, "grok"), grokScript, 0700)
	f.SetScenario(t, scenario)
	t.Cleanup(func() { f.AssertChildrenExited(t) })
	return f
}

// SetScenario changes only fixture files. The registered CLI settings stay identical.
func (f Fixture) SetScenario(t *testing.T, scenario Scenario) {
	t.Helper()
	home := f.Registration.CLI.Environment["HOME"]
	account, err := json.Marshal("work " + DisplayText + " " + filepath.Join(home, "private-account-path"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"quota-ready", "quota-release"} {
		if err := os.Remove(filepath.Join(home, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	config := fmt.Sprintf("codex:\n  - name: %s\n    path: ~/codex\ngrok:\n  - name: weekly\n    path: ~/grok\n", account)
	quota, billing, action := codexQuota, grokWeekly, "reply"
	switch scenario {
	case Incomplete:
		quota = `{"id":3,"error":{"code":-32603,"message":"fixture quota failure"}}`
		billing = strings.Replace(billing, `"creditUsagePercent":33.0,`, "", 1)
	case InvalidConfig:
		config = "invalid_fixture_key: true\n"
	case SlowCodex:
		action = "slow"
	case BlockedForBusy, HangNoOutput:
		action = "gate"
		if scenario == HangNoOutput {
			action = "gate_exit"
		}
		gate := filepath.Join(home, "quota-release")
		if err := syscall.Mkfifo(gate, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(home, ".config", "gaebokchi", "config.yaml"), config, 0600)
	write(t, filepath.Join(home, "quota"), quota+"\n", 0600)
	write(t, filepath.Join(home, "billing"), billing+"\n", 0600)
	write(t, filepath.Join(home, "action"), action+"\n", 0600)
}

func (f Fixture) Calls(t *testing.T) []string {
	t.Helper()
	return strings.Fields(string(readOptional(t, filepath.Join(f.Registration.CLI.Environment["HOME"], "provider-calls"))))
}

// ProviderEnvironments returns the children’s received environment records.
func (f Fixture) ProviderEnvironments(t *testing.T) map[string][]string {
	t.Helper()
	records := make(map[string][]string)
	for _, path := range f.providerRecords(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		records[filepath.Base(path)] = strings.Split(strings.TrimSpace(string(raw)), "\n")
	}
	return records
}

// WaitForQuota waits for the fake Codex request and returns its owned PID.
func (f Fixture) WaitForQuota(t *testing.T) int {
	t.Helper()
	ready := filepath.Join(f.Registration.CLI.Environment["HOME"], "quota-ready")
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		pid, err := strconv.Atoi(strings.TrimSpace(string(readOptional(t, ready))))
		if err == nil && pid > 1 {
			return pid
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("fake Codex never reached the quota gate")
	return 0
}

// ReleaseQuota lets the waiting fake provider finish.
func (f Fixture) ReleaseQuota(t *testing.T) {
	t.Helper()
	gate := filepath.Join(f.Registration.CLI.Environment["HOME"], "quota-release")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		writer, err := os.OpenFile(gate, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if errors.Is(err, syscall.ENXIO) {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		_, err = writer.WriteString("release\n")
		if closeErr := writer.Close(); err != nil || closeErr != nil {
			t.Fatalf("release fake quota gate: %v %v", err, closeErr)
		}
		return
	}
	t.Fatal("fake Codex did not open the quota gate")
}

func (f Fixture) AssertChildrenExited(t *testing.T) {
	t.Helper()
	for _, path := range f.providerRecords(t) {
		_, id, _ := strings.Cut(filepath.Base(path), ".")
		pid, err := strconv.Atoi(id)
		if err != nil || pid <= 1 {
			t.Fatalf("invalid fake provider process record: %v", err)
		}
		deadline := time.Now().Add(time.Second)
		for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			if time.Now().After(deadline) {
				t.Errorf("fake provider PID %d did not exit", pid)
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func (f Fixture) providerRecords(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(f.Registration.CLI.Environment["HOME"], "provider-env", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func write(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func readOptional(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return raw
}

// Responses follow codexOK and grokWeekly from the pinned producer's
// test/integration/e2e_test.go.
const codexQuota = `{"id":3,"result":{"rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":{"usedPercent":37,"windowDurationMins":10080,"resetsAt":1790411774},"secondary":null}}}}`
const grokWeekly = `{"jsonrpc":"2.0","id":3,"result":{"config":{"creditUsagePercent":33.0,"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","start":"2026-09-19T15:52:30Z","end":"2026-09-26T15:52:30Z"}}}}`

const codexScript = `#!/bin/sh
/usr/bin/env > "$HOME/provider-env/codex.$$"
printf '%s\n' codex >> "$HOME/provider-calls"
while IFS= read -r request; do
    case "$request" in
        *'"method":"initialize"'*) printf '%s\n' '{"id":1,"result":{"platformOs":"macos"}}' ;;
        *'"method":"account/read"'*) printf '%s\n' '{"id":2,"result":{"account":{"type":"chatgpt","email":"fixture@example.com","planType":"pro"}}}' ;;
        *'"method":"account/rateLimits/read"'*)
            IFS= read -r action < "$HOME/action"
            case "$action" in
                slow) exec /bin/sleep 60 ;;
                gate|gate_exit)
                    printf '%s\n' "$$" > "$HOME/quota-ready"
                    IFS= read -r release < "$HOME/quota-release" || exit 91
                    [ "$release" = release ] || exit 92
                    if [ "$action" = gate_exit ]; then exit 0; fi ;;
            esac
            IFS= read -r quota < "$HOME/quota"
            printf '%s\n' "$quota" ;;
    esac
done
`

const grokScript = `#!/bin/sh
/usr/bin/env > "$HOME/provider-env/grok.$$"
printf '%s\n' grok >> "$HOME/provider-calls"
while IFS= read -r request; do
    case "$request" in
        *'"method":"initialize"'*) printf '%s\n' '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"authMethods":[{"id":"cached_token","name":"cached_token"},{"id":"grok.com","name":"Grok"}],"defaultAuthMethodId":"cached_token"}}' ;;
        *'"method":"authenticate"'*) printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"_meta":{"auth_mode":"Oidc","subscription_tier":"SuperGrok Heavy"}}}' ;;
        *'"method":"_x.ai/billing"'*)
            IFS= read -r billing < "$HOME/billing"
            printf '%s\n' "$billing" ;;
    esac
done
`
