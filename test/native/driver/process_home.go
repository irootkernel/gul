package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var errUnrelatedNative = errors.New("native process belongs to another CODEX_HOME")

func capturedEnvironment(raw []byte, expectedImage string) (map[string]string, error) {
	return capturedRunEnvironment(raw, expectedImage, "")
}

func capturedRunEnvironment(raw []byte, expectedImage, expectedCodexHome string) (map[string]string, error) {
	if len(raw) < 5 || len(raw) > 1<<20 {
		return nil, errors.New("bounded native process arguments required")
	}
	argc := int(binary.NativeEndian.Uint32(raw[:4]))
	if argc < 1 || argc > 8192 {
		return nil, errors.New("invalid native argument count")
	}
	rest := raw[4:]
	end := bytes.IndexByte(rest, 0)
	if end < 0 {
		return nil, errors.New("missing native executable terminator")
	}
	if string(rest[:end]) != expectedImage {
		return nil, errors.New("captured native executable differs from the pinned image")
	}
	rest = bytes.TrimLeft(rest[end+1:], "\x00")
	for i := 0; i < argc; i++ {
		end = bytes.IndexByte(rest, 0)
		if end < 0 {
			return nil, errors.New("truncated native argv")
		}
		if i == 0 && string(rest[:end]) != expectedImage {
			return nil, errors.New("native argv0 differs from the required pinned Profile argv")
		}
		rest = rest[end+1:]
	}
	if len(rest) == 0 || rest[len(rest)-1] != 0 {
		return nil, errors.New("truncated native environment")
	}
	// KERN_PROCARGS2 can include Apple launch metadata after the environment's
	// empty terminator. It is not envp (for example, dyld_file is an Apple key).
	entries := bytes.Split(rest, []byte{0})
	for i, entry := range entries {
		if len(entry) == 0 {
			entries = entries[:i]
			break
		}
	}
	if expectedCodexHome != "" {
		home := ""
		seen := false
		for _, value := range entries {
			if bytes.HasPrefix(value, []byte("CODEX_HOME=")) {
				if seen {
					return nil, errors.New("duplicate native CODEX_HOME")
				}
				home = string(value[len("CODEX_HOME="):])
				seen = true
			}
		}
		if home != expectedCodexHome {
			return nil, errUnrelatedNative
		}
	}
	values := map[string]string{}
	wanted := map[string]bool{"HOME": true, "USER": true, "LOGNAME": true, "SHELL": true, "TMPDIR": true, "CODEX_HOME": true}
	for _, value := range entries {
		key, val, ok := strings.Cut(string(value), "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(key)
		if strings.HasSuffix(upper, "_PROXY") || strings.HasPrefix(upper, "DYLD_") ||
			upper == "OPENAI_API_KEY" || upper == "ANTHROPIC_API_KEY" || upper == "CODEX_API_KEY" ||
			upper == "OPENAI_BASE_URL" || upper == "ANTHROPIC_BASE_URL" || upper == "BASH_ENV" || upper == "ENV" || upper == "ZDOTDIR" {
			return nil, errors.New("forbidden native environment variable name")
		}
		if wanted[key] {
			if _, seen := values[key]; seen {
				return nil, errors.New("duplicate native environment field")
			}
			values[key] = val
		}
	}
	if values["HOME"] == "" {
		return nil, errors.New("native HOME was not captured")
	}
	return values, nil
}

func capturedHome(raw []byte, expectedImage string) (string, error) {
	values, err := capturedEnvironment(raw, expectedImage)
	return values["HOME"], err
}

func nativeCandidates(table, image string, uid int, excluded map[int]string) map[int]string {
	candidates := map[int]string{}
	for _, line := range strings.Split(table, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 8 || fields[0] != strconv.Itoa(uid) {
			continue
		}
		command := strings.Join(fields[7:], " ")
		started := strings.Join(fields[2:7], " ")
		pid, err := strconv.Atoi(fields[1])
		if err == nil && pid > 0 && command == image && excluded[pid] != started {
			candidates[pid] = started
		}
	}
	return candidates
}

func nativeProcessTable() []byte {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	table, err := exec.CommandContext(ctx, "/bin/ps", "-ww", "-axo", "uid=,pid=,lstart=,comm=").Output()
	must(err)
	return table
}

func (r *runner) observeNativeHome() {
	r.observeNativeCodeHome(r.input.CodexHome)
}

func (r *runner) observeNativeCodeHome(codexHome string) {
	deadline := time.Now().Add(120 * time.Second)
	for {
		table := nativeProcessTable()
		found := 0
		for pid := range nativeCandidates(string(table), r.input.Images["codex"].Path, os.Getuid(), r.preexistingNative) {
			// Exclude preexisting shared-image users before reading any environment.
			// Newly discovered candidates must also match this run's CODEX_HOME.
			raw, err := nativeProcessArguments(pid)
			if errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EINVAL) {
				continue // An exited candidate is not a captured native process.
			}
			must(err)
			values, err := capturedRunEnvironment(raw, r.input.Images["codex"].Path, codexHome)
			clear(raw)
			if errors.Is(err, errUnrelatedNative) {
				continue
			}
			must(err)
			for key, expected := range r.input.AccountEnvironment {
				if values[key] != expected {
					panic("actual pinned native account environment differs from approval")
				}
			}
			if len(r.input.AccountEnvironment) != 5 || values["CODEX_HOME"] != codexHome {
				panic("actual pinned native private CODEX_HOME differs from approval")
			}
			must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "captured-native-environment", "pid": pid, "environment": values, "observed_at": time.Now().UTC()}))
			found++
		}
		if found > 0 {
			return
		}
		if time.Now().After(deadline) {
			panic("no owned pinned native process captured within the 120s operation bound")
		}
		time.Sleep(100 * time.Millisecond)
	}
}
