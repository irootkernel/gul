package main

import (
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

func TestNativeEnvironmentEndsBeforeAppleLaunchMetadata(t *testing.T) {
	const image = "/private/pinned/codex"
	raw := func(env, trailer string) []byte {
		body := binary.NativeEndian.AppendUint32(nil, 2)
		return append(body, []byte(image+"\x00\x00"+image+"\x00app-server\x00"+env+"\x00\x00"+trailer)...)
	}
	env := "HOME=/Users/actual\x00CODEX_HOME=/private/owned/codex"
	trailer := "dyld_file=kernel-file-identity\x00HOME=/wrong\x00OPENAI_API_KEY=trailer-only\x00"
	values, err := capturedRunEnvironment(raw(env, trailer), image, "/private/owned/codex")
	if err != nil || len(values) != 2 || values["HOME"] != "/Users/actual" {
		t.Fatalf("Apple trailer was parsed as environment: %v", err)
	}
	for _, name := range []string{"DYLD_INSERT_LIBRARIES", "dyld_file", "OPENAI_API_KEY"} {
		if _, err := capturedRunEnvironment(raw(env+"\x00"+name+"=secret", trailer), image, "/private/owned/codex"); err == nil {
			t.Fatal("forbidden real environment accepted", name)
		}
	}
	if _, err := capturedRunEnvironment(raw("HOME=/Users/actual", "CODEX_HOME=/private/owned/codex\x00"), image, "/private/owned/codex"); !errors.Is(err, errUnrelatedNative) {
		t.Fatal("Apple trailer supplied private ownership", err)
	}
}

func TestNativeCandidatesExcludePreexistingSharedImageUsers(t *testing.T) {
	const image = "/private/pinned/codex"
	started := "Sun Nov 8 12:00:00 2026"
	table := "501 10 " + started + " " + image + "\n501 11 " + started + " " + image + "\n502 12 " + started + " " + image + "\n501 13 " + started + " /other/codex\n"
	candidates := nativeCandidates(table, image, 501, map[int]string{10: started})
	if len(candidates) != 1 || candidates[11] != started {
		t.Fatalf("unrelated or preexisting process selected: %v", candidates)
	}
	reused := nativeCandidates(table, image, 501, map[int]string{10: "Sun Nov 8 11:00:00 2026"})
	if reused[10] != started {
		t.Fatal("PID reused by a newly started process was excluded")
	}
}

func TestForeignNativeEnvironmentIsDiscardedBeforeCredentialValidation(t *testing.T) {
	const image = "/private/pinned/codex"
	raw := binary.NativeEndian.AppendUint32(nil, 2)
	raw = append(raw, []byte(image+"\x00\x00"+image+"\x00app-server\x00CODEX_HOME=/another/run\x00HOME=/Users/other\x00OPENAI_API_KEY=do-not-retain\x00")...)
	values, err := capturedRunEnvironment(raw, image, "/this/run")
	if !errors.Is(err, errUnrelatedNative) || values != nil {
		t.Fatalf("foreign environment was retained or treated as this run: %v", err)
	}
	if _, err := capturedRunEnvironment(raw, image, "/another/run"); err == nil || errors.Is(err, errUnrelatedNative) {
		t.Fatal("credential in the selected native process was accepted")
	}
}

func TestCapturedHomeUsesPinnedImageAndNULTerminatedEnvironment(t *testing.T) {
	const image = "/private/pinned/codex"
	arguments := func(executable string, argv []string, environment string) []byte {
		raw := binary.NativeEndian.AppendUint32(nil, uint32(len(argv)))
		return append(raw, []byte(executable+"\x00\x00"+strings.Join(argv, "\x00")+"\x00"+environment)...)
	}
	for _, test := range []struct {
		name, executable  string
		argv              []string
		environment, want string
	}{
		{"actual HOME with spaces", image, []string{image, "app-server"}, "CODEX_HOME=/other\x00HOME=/Users/disposable runner\x00USER=runner\x00", "/Users/disposable runner"},
		{"missing HOME", image, []string{image, "app-server"}, "CODEX_HOME=/Users/runner\x00", ""},
		{"duplicate empty HOME", image, []string{image, "app-server"}, "HOME=\x00HOME=/Users/other\x00", ""},
		{"duplicate HOME", image, []string{image, "app-server"}, "HOME=/Users/runner\x00HOME=/Users/other\x00", ""},
		{"truncated environment", image, []string{image, "app-server"}, "HOME=/Users/runner", ""},
		{"empty argv0 refused", image, []string{"", "app-server"}, "HOME=/Users/runner\x00", ""},
		{"argv HOME decoy ignored", image, []string{image, "HOME=/wrong"}, "HOME=/Users/runner\x00", "/Users/runner"},
		{"spoofed comm image refused", "/other/executable", []string{image, "app-server"}, "HOME=/Users/runner\x00", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			home, err := capturedHome(arguments(test.executable, test.argv, test.environment), image)
			if test.want == "" && err == nil || test.want != "" && (err != nil || home != test.want) {
				t.Fatalf("home=%q err=%v", home, err)
			}
		})
	}
	if _, err := capturedHome([]byte{2, 0, 0, 0, 'x'}, image); err == nil {
		t.Fatal("truncated process arguments were accepted")
	}
}

func TestCapturedEnvironmentKeepsOnlyApprovedFieldsAndRejectsSecrets(t *testing.T) {
	const image = "/private/pinned/codex"
	raw := func(env string) []byte {
		body := binary.NativeEndian.AppendUint32(nil, 2)
		return append(body, []byte(image+"\x00\x00"+image+"\x00app-server\x00"+env)...)
	}
	env := "HOME=/Users/actual\x00USER=actual\x00LOGNAME=actual\x00SHELL=/bin/zsh\x00TMPDIR=/var/folders/private/T/\x00CODEX_HOME=/private/tmp/owned/codex\x00UNRELATED=not-retained\x00"
	values, err := capturedEnvironment(raw(env), image)
	if err != nil || len(values) != 6 || values["CODEX_HOME"] != "/private/tmp/owned/codex" {
		t.Fatalf("approved environment not captured: %v", err)
	}
	for _, addition := range []string{"OPENAI_API_KEY=secret\x00", "DYLD_INSERT_LIBRARIES=secret\x00", "https_proxy=secret\x00", "BASH_ENV=secret\x00", "CODEX_HOME=/other\x00"} {
		if _, err := capturedEnvironment(raw(env+addition), image); err == nil {
			t.Fatal("unsafe native environment accepted")
		}
	}
}
