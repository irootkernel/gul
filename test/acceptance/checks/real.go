package checks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

type BinaryPin struct {
	Env, SHA256 string
}

var (
	OBSRV006 = BinaryPin{"GUL_E23_GAORI_BIN", "1212df7a28bcbf949410691d062966044e6c3192514945c6b1233f1380a85de1"}
	OBSRV005 = BinaryPin{"GUL_E23_GAORI_OBSRV005_BIN", "4583d287b8892aa68ed2482cace76d13d036f711933d7d90dd2767c45b5e6392"}
	V0120    = BinaryPin{"GUL_E22_GAORI_BIN", "6f9b60e12d8903b971e9e75ea9ab6a8aea695dae955c35bd2801080e82023360"}
)

// Require verifies the explicit binary before any subprocess or socket starts.
func (p BinaryPin) Require(t testing.TB) string {
	t.Helper()
	binary, set := os.LookupEnv(p.Env)
	if !set {
		t.Skipf("%s is unset", p.Env)
	}
	if !filepath.IsAbs(binary) {
		t.Fatalf("%s must specify an absolute binary path", p.Env)
	}
	file, err := os.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		t.Fatalf("%s is not an executable file", binary)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != p.SHA256 {
		t.Fatalf("%s SHA-256 = %s, want %s", p.Env, got, p.SHA256)
	}
	return binary
}

// IsolatedEnvironment gives fixture runs separate physical HOME, XDG and TMPDIR
// paths. It is also the declared environment for Gul's reads of that fixture.
func IsolatedEnvironment(t testing.TB) map[string]string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gul-gaori-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"PATH": "/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null",
	}
	for key, subdir := range map[string]string{
		"HOME": "home", "XDG_CONFIG_HOME": "config", "XDG_DATA_HOME": "data", "XDG_CACHE_HOME": "cache", "TMPDIR": "tmp",
	} {
		env[key] = filepath.Join(root, subdir)
		if err := os.Mkdir(env[key], 0700); err != nil {
			t.Fatal(err)
		}
	}
	return env
}

func Command(t testing.TB, env map[string]string, binary string, args ...string) *exec.Cmd {
	t.Helper()
	return command(t.Context(), env, binary, args...)
}

func command(ctx context.Context, env map[string]string, binary string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = "/"
	cmd.Env = make([]string, 0, len(env))
	for key, value := range env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	slices.Sort(cmd.Env)
	return cmd
}

func WriteTester(t testing.TB, repo, config string) {
	t.Helper()
	dir := filepath.Join(repo, ".gaori")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tester.yaml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
}
