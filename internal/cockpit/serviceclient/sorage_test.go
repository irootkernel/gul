package serviceclient

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestValidateSorageCredentialPathRejectsStateDirAndSymlinks(t *testing.T) {
	base := t.TempDir()
	sorageHome := filepath.Join(base, "sorage-home")
	stateDir := filepath.Join(sorageHome, "state")
	stateSub := filepath.Join(stateDir, "sub")
	gulDir := filepath.Join(base, "gul-data")
	for _, dir := range []string{stateSub, gulDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	apiToken := filepath.Join(stateDir, "api-token")
	if err := os.WriteFile(apiToken, []byte("secret-api-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	validCred := filepath.Join(gulDir, "sorage-client.token")
	if err := os.WriteFile(validCred, []byte("session-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkToToken := filepath.Join(gulDir, "link-to-api-token")
	if err := os.Symlink(apiToken, linkToToken); err != nil {
		t.Fatal(err)
	}
	linkToState := filepath.Join(gulDir, "link-to-state")
	if err := os.Symlink(stateDir, linkToState); err != nil {
		t.Fatal(err)
	}
	linkToStateSub := filepath.Join(gulDir, "link-to-state-sub")
	if err := os.Symlink(stateSub, linkToStateSub); err != nil {
		t.Fatal(err)
	}
	linkToValid := filepath.Join(gulDir, "link-to-valid")
	if err := os.Symlink(validCred, linkToValid); err != nil {
		t.Fatal(err)
	}

	// R2-04: Assert apiToken has Nlink == 1 BEFORE creating any hard link so
	// direct state/api-token, parent-symlink + .., and APFS case-alias checks
	// genuinely exercise canonical path containment rather than Nlink != 1.
	assertNlink1 := func(path string) {
		t.Helper()
		fi, err := os.Lstat(path)
		if err != nil {
			t.Fatalf("Lstat(%q): %v", path, err)
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); !ok || st.Nlink != 1 {
			t.Fatalf("%q Nlink=%v, want 1 before path-alias tests", path, fi.Sys())
		}
	}
	assertNlink1(apiToken)

	if err := ValidateSorageCredentialPath(sorageHome, validCred); err != nil {
		t.Fatalf("valid credential rejected: %v", err)
	}
	// Sibling dir with prefix "state-" must NOT be treated as inside state/.
	siblingCred := filepath.Join(sorageHome, "state-other", "token")
	if err := ValidateSorageCredentialPath(sorageHome, siblingCred); err != nil {
		t.Fatalf("sibling state-other rejected: %v", err)
	}

	// Raw parent-symlink + ".." traversal (constructed without filepath.Join so
	// lexical Clean does not mask the kernel traversal into state/api-token).
	parentSymlinkTraversal := linkToStateSub + string(filepath.Separator) + ".." + string(filepath.Separator) + "api-token"
	parentSymlinkNonexistent := linkToStateSub + string(filepath.Separator) + ".." + string(filepath.Separator) + "missing-token"

	badCases := map[string]string{
		"direct api-token":              apiToken,
		"nested inside state":           filepath.Join(stateDir, "nested", "token"),
		"state dir itself":              stateDir,
		"symlink to api-token":          linkToToken,
		"through state symlink":         filepath.Join(linkToState, "api-token"),
		"parent symlink + .. traversal": parentSymlinkTraversal,
		"parent symlink + .. missing":   parentSymlinkNonexistent,
		"symlink to valid token":        linkToValid,
		"relative path":                 "sorage-client.token",
	}
	if runtime.GOOS == "darwin" {
		// macOS APFS case-alias for <SORAGE_HOME>/state/api-token.
		badCases["APFS case-alias STATE/api-token"] = filepath.Join(sorageHome, "STATE", "api-token")
		badCases["APFS case-alias StAtE/new-token"] = filepath.Join(sorageHome, "StAtE", "new-token")
	}
	for name, bad := range badCases {
		err := ValidateSorageCredentialPath(sorageHome, bad)
		if !errors.Is(err, ErrCredential) {
			t.Errorf("%s (%q): got %v, want ErrCredential", name, bad, err)
			continue
		}
		if name != "state dir itself" && strings.Contains(err.Error(), "hard link") {
			t.Errorf("%s (%q): unexpectedly short-circuited on hard-link check while Nlink==1: %v", name, bad, err)
		}
	}

	// R2-04: Run the hard-link test as a separate final subtest after all
	// Nlink == 1 canonical path-alias assertions have completed.
	t.Run("hard link to state/api-token", func(t *testing.T) {
		hardLinkToAPIToken := filepath.Join(gulDir, "hardlink-api-token")
		if err := os.Link(apiToken, hardLinkToAPIToken); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove(hardLinkToAPIToken) })
		if err := ValidateSorageCredentialPath(sorageHome, hardLinkToAPIToken); !errors.Is(err, ErrCredential) {
			t.Fatalf("hard link (%q): got %v, want ErrCredential", hardLinkToAPIToken, err)
		}
	})
}

func TestConnectSorageV1DaemonBindingHealthAndGuard(t *testing.T) {
	base := t.TempDir()
	sorageHome := filepath.Join(base, "sorage")
	runDir := filepath.Join(sorageHome, "run")
	stateDir := filepath.Join(sorageHome, "state")
	stateSub := filepath.Join(stateDir, "sub")
	gulDir := filepath.Join(base, "gul")
	for _, dir := range []string{runDir, stateSub, gulDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	apiToken := filepath.Join(stateDir, "api-token")
	if err := os.WriteFile(apiToken, []byte("secret-api-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	credPath := filepath.Join(gulDir, "sorage-client.token")
	const initialToken = "sorage-session-tok"
	if err := os.WriteFile(credPath, []byte(initialToken), 0o600); err != nil {
		t.Fatal(err)
	}
	const instID = "11111111-2222-4333-8444-555555555555"

	type observedReq struct {
		path string
		host string
		auth string
	}
	var mu sync.Mutex
	var reqs []observedReq
	resetReqs := func() {
		mu.Lock()
		reqs = nil
		mu.Unlock()
	}
	snapshotReqs := func() []observedReq {
		mu.Lock()
		defer mu.Unlock()
		out := make([]observedReq, len(reqs))
		copy(out, reqs)
		return out
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reqs = append(reqs, observedReq{path: r.URL.Path, host: r.Host, auth: r.Header.Get("Authorization")})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/health" {
			_, _ = w.Write([]byte(`{"ok":true,"data":{"installationId":"` + instID + `","version":"0.1.6"},"meta":{"requestId":"h1"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"data":[],"meta":{"requestId":"p1"}}`))
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	daemonPath := SorageDaemonRecordPath(sorageHome)
	writeRecord := func(rec SorageDaemonRecord) {
		raw, _ := json.Marshal(rec)
		if err := os.WriteFile(daemonPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reg := domain.ToolRegistration{
		ID:      domain.ToolSorage,
		Enabled: true,
		Remote:  true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: sorageHome},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageV016ContractPin},
	}

	// Missing daemon.json -> ErrUnavailable (never ErrIncompatible).
	if _, err := ConnectSorageV1(t.Context(), reg, credPath, nil); !errors.Is(err, ErrUnavailable) || errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("missing daemon.json: %v", err)
	}
	// Wrong contract pin -> ErrIncompatible.
	badPin := reg
	badPin.Pin.Value = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	if _, err := ConnectSorageV1(t.Context(), badPin, credPath, nil); !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("wrong pin: %v", err)
	}
	// Non-loopback host in daemon.json -> ErrUnavailable.
	writeRecord(SorageDaemonRecord{PID: 1234, Host: "0.0.0.0", Port: port, Version: "0.1.6", InstallationID: instID})
	if _, err := ConnectSorageV1(t.Context(), reg, credPath, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("non-loopback host: %v", err)
	}

	// F-02: Mismatched installationId -> ErrUnavailable and ZERO Authorization header sent!
	resetReqs()
	writeRecord(SorageDaemonRecord{PID: 1234, Host: "127.0.0.1", Port: port, Version: "0.1.6", InstallationID: "other"})
	if _, err := ConnectSorageV1(t.Context(), reg, credPath, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("mismatched installationId: %v", err)
	}
	got := snapshotReqs()
	if len(got) != 1 || got[0].path != "/api/v1/health" {
		t.Fatalf("mismatched installationId requests = %+v, want 1 /api/v1/health probe", got)
	}
	if got[0].auth != "" {
		t.Fatalf("F-02 violation: sent Authorization=%q before verifying installationId", got[0].auth)
	}

	// F-01 / R2-04: Verify direct state/api-token, parent-symlink/.., and APFS
	// case-alias while apiToken has Nlink == 1 (before creating any hard link),
	// then test hard-link separately — all with 0 HTTP calls.
	writeRecord(SorageDaemonRecord{PID: 1234, Host: "127.0.0.1", Port: port, Version: "0.1.6", InstallationID: instID})
	if fi, err := os.Lstat(apiToken); err != nil {
		t.Fatal(err)
	} else if st, ok := fi.Sys().(*syscall.Stat_t); !ok || st.Nlink != 1 {
		t.Fatalf("apiToken Nlink != 1 before path-alias checks")
	}
	linkToSub := filepath.Join(gulDir, "link-sub")
	if err := os.Symlink(stateSub, linkToSub); err != nil {
		t.Fatal(err)
	}
	nlink1BadCreds := []string{
		apiToken,
		linkToSub + string(filepath.Separator) + ".." + string(filepath.Separator) + "api-token",
	}
	if runtime.GOOS == "darwin" {
		nlink1BadCreds = append(nlink1BadCreds, filepath.Join(sorageHome, "STATE", "api-token"))
	}
	resetReqs()
	for _, badCred := range nlink1BadCreds {
		_, err := ConnectSorageV1(t.Context(), reg, badCred, nil)
		if !errors.Is(err, ErrCredential) {
			t.Fatalf("ConnectSorageV1(%q) = %v, want ErrCredential", badCred, err)
		}
		if strings.Contains(err.Error(), "hard link") {
			t.Fatalf("ConnectSorageV1(%q) unexpectedly hit hard-link check while Nlink==1: %v", badCred, err)
		}
	}
	if len(snapshotReqs()) != 0 {
		t.Fatalf("rejected Nlink==1 credential paths sent HTTP calls: %+v", snapshotReqs())
	}

	// Separate final hard-link check after Nlink==1 path-alias checks finish.
	hardLink := filepath.Join(gulDir, "hard-api-token")
	if err := os.Link(apiToken, hardLink); err != nil {
		t.Fatal(err)
	}
	resetReqs()
	if _, err := ConnectSorageV1(t.Context(), reg, hardLink, nil); !errors.Is(err, ErrCredential) {
		t.Fatalf("ConnectSorageV1(hardLink) = %v, want ErrCredential", err)
	}
	if len(snapshotReqs()) != 0 {
		t.Fatalf("rejected hard-link credential sent HTTP calls: %+v", snapshotReqs())
	}
	_ = os.Remove(hardLink)

	// F-03: Explicit wrong TokenSHA256 pin fails closed before network I/O.
	resetReqs()
	wrongDigest := sha256.Sum256([]byte("different-token"))
	if _, err := ConnectSorageV1WithOptions(t.Context(), reg, credPath, nil, SorageV1Options{TokenSHA256: &wrongDigest}); !errors.Is(err, ErrCredential) {
		t.Fatalf("wrong TokenSHA256 = %v, want ErrCredential", err)
	}
	if len(snapshotReqs()) != 0 {
		t.Fatalf("wrong TokenSHA256 sent HTTP calls: %+v", snapshotReqs())
	}

	// Valid daemon.json connects cleanly: unauthenticated /api/v1/health first,
	// then authenticated Do() sends exact Host + Bearer.
	resetReqs()
	rightDigest := sha256.Sum256([]byte(initialToken))
	client, err := ConnectSorageV1WithOptions(t.Context(), reg, credPath, nil, SorageV1Options{TokenSHA256: &rightDigest})
	if err != nil {
		t.Fatalf("ConnectSorageV1WithOptions: %v", err)
	}
	defer client.CloseIdleConnections()
	got = snapshotReqs()
	if len(got) != 1 || got[0].path != "/api/v1/health" || got[0].host != u.Host || got[0].auth != "" {
		t.Fatalf("health probe = %+v, want unauthenticated /api/v1/health with Host=%q", got, u.Host)
	}
	resp, err := client.Do(t.Context(), "project.list", Request{})
	if err != nil {
		t.Fatalf("client.Do(project.list): %v", err)
	}
	_ = resp.Body.Close()
	got = snapshotReqs()
	if len(got) != 2 || got[1].host != u.Host || got[1].auth != "Bearer "+initialToken {
		t.Fatalf("authenticated request = %+v, want Host=%q Bearer %s", got, u.Host, initialToken)
	}

	// F-03: In-place replacement of the credential file with a same-length
	// different token (even preserving mtime) must fail VerifyToken, send 0
	// requests, and invalidate VerifyBinding().
	origStat, err := os.Stat(credPath)
	if err != nil {
		t.Fatal(err)
	}
	swappedToken := "sorage-session-BAD" // exact same length as initialToken
	if len(swappedToken) != len(initialToken) {
		t.Fatalf("test setup error: swapped token length mismatch")
	}
	if err := os.WriteFile(credPath, []byte(swappedToken), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(credPath, origStat.ModTime(), origStat.ModTime()); err != nil {
		t.Fatal(err)
	}
	resetReqs()
	if _, err := client.Do(t.Context(), "project.list", Request{}); !errors.Is(err, ErrCredential) {
		t.Fatalf("in-place token swap: Do() = %v, want ErrCredential", err)
	}
	if len(snapshotReqs()) != 0 {
		t.Fatalf("in-place token swap sent requests: %+v", snapshotReqs())
	}
	if err := client.VerifyBinding(); err == nil {
		t.Fatal("VerifyBinding() remained valid after VerifyToken failure")
	}

	// Restore initialToken and reconnect to test request guard & daemon.json removal.
	if err := os.WriteFile(credPath, []byte(initialToken), 0o600); err != nil {
		t.Fatal(err)
	}
	client2, err := ConnectSorageV1(t.Context(), reg, credPath, nil)
	if err != nil {
		t.Fatalf("reconnect ConnectSorageV1: %v", err)
	}
	defer client2.CloseIdleConnections()

	// Request guard must forbid local_only / diagnostics / upload routes.
	for _, blocked := range [][2]string{
		{http.MethodGet, "/api/v1/diagnostics"},
		{http.MethodPost, "/api/v1/handoffs/upload"},
		{http.MethodPost, "/api/v1/handoffs/import-path"},
		{http.MethodPost, "/api/v1/handoffs/h1/revise"},
		{http.MethodPost, "/api/v1/handoffs/h1/artifact/reveal"},
		{http.MethodPost, "/api/v1/vault/move"},
		{http.MethodPost, "/api/v1/token/rotate"},
		{http.MethodPost, "/api/v1/projects"},
		{http.MethodPost, "/api/v1/projects/alpha/bindings"},
	} {
		if sorageRequestGuard(blocked[0], blocked[1]) == nil {
			t.Errorf("sorageRequestGuard admitted forbidden %s %s", blocked[0], blocked[1])
		}
	}
	// Removing daemon.json immediately invalidates VerifyBinding().
	if err := os.Remove(daemonPath); err != nil {
		t.Fatal(err)
	}
	if err := client2.VerifyBinding(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("VerifyBinding after daemon.json removal = %v", err)
	}
}

func TestConnectSorageV1AtomicInodeSwapDuringHealthProbeFailsClosed(t *testing.T) {
	base := t.TempDir()
	sorageHome := filepath.Join(base, "sorage")
	runDir := filepath.Join(sorageHome, "run")
	gulDir := filepath.Join(base, "gul")
	for _, dir := range []string{runDir, gulDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	credPath := filepath.Join(gulDir, "sorage-client.token")
	const token = "sorage-session-tok-r301"
	if err := os.WriteFile(credPath, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inodeAInfo, err := os.Lstat(credPath)
	if err != nil {
		t.Fatal(err)
	}
	inodeAStat := inodeAInfo.Sys().(*syscall.Stat_t)

	const instID = "11111111-2222-4333-8444-555555555556"
	var swapOnce sync.Once
	var swapErr error
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/health" {
			swapOnce.Do(func() {
				// Atomically swap credPath to a brand-new inode with IDENTICAL
				// token bytes while /api/v1/health is in flight.
				tmpPath := filepath.Join(gulDir, "sorage-client.token.swap")
				if err := os.WriteFile(tmpPath, []byte(token+"\n"), 0o600); err != nil {
					swapErr = err
					return
				}
				if err := os.Rename(tmpPath, credPath); err != nil {
					swapErr = err
					return
				}
			})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"data":{"installationId":"` + instID + `","version":"0.1.6"},"meta":{"requestId":"h-swap"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"data":[],"meta":{"requestId":"p-swap"}}`))
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	rawRec, err := json.Marshal(SorageDaemonRecord{
		PID:            1234,
		Host:           "127.0.0.1",
		Port:           port,
		Version:        "0.1.6",
		InstallationID: instID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SorageDaemonRecordPath(sorageHome), rawRec, 0o600); err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{
		ID:      domain.ToolSorage,
		Enabled: true,
		Remote:  true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: sorageHome},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageV016ContractPin},
	}

	type pinnedKey struct{ dev, ino uint64 }
	var pinsMu sync.Mutex
	var pinned []pinnedKey
	opts := SorageV1Options{
		PinInode: func(dev, ino uint64, _ [sha256.Size]byte) bool {
			pinsMu.Lock()
			pinned = append(pinned, pinnedKey{dev: dev, ino: ino})
			pinsMu.Unlock()
			return true
		},
	}

	// First connect sees inode A during pre-health verification, then credPath
	// swaps to inode B during /api/v1/health. Must fail closed rather than
	// binding the unpinned inode B.
	c, err := ConnectSorageV1WithOptions(t.Context(), reg, credPath, nil, opts)
	if swapErr != nil {
		t.Fatalf("atomic swap helper failed: %v", swapErr)
	}
	if c != nil {
		c.CloseIdleConnections()
		t.Fatal("ConnectSorageV1WithOptions bound swapped unpinned inode")
	}
	if !errors.Is(err, ErrCredential) || !errors.Is(err, ErrInstanceChanged) {
		t.Fatalf("ConnectSorageV1WithOptions err = %v, want ErrCredential + ErrInstanceChanged", err)
	}

	inodeBInfo, err := os.Lstat(credPath)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(inodeAInfo, inodeBInfo) {
		t.Fatal("test setup error: atomic rename did not produce a new inode")
	}
	inodeBStat := inodeBInfo.Sys().(*syscall.Stat_t)

	pinsMu.Lock()
	gotPins := append([]pinnedKey(nil), pinned...)
	pinsMu.Unlock()
	if len(gotPins) != 1 || gotPins[0] != (pinnedKey{dev: uint64(inodeAStat.Dev), ino: uint64(inodeAStat.Ino)}) {
		t.Fatalf("first connect pinned %+v, want only inode A (%d:%d)", gotPins, inodeAStat.Dev, inodeAStat.Ino)
	}

	// Subsequent retry (no swap during /api/v1/health) cleanly verifies & pins
	// inode B and succeeds.
	c2, err := ConnectSorageV1WithOptions(t.Context(), reg, credPath, nil, opts)
	if err != nil {
		t.Fatalf("retry ConnectSorageV1WithOptions: %v", err)
	}
	defer c2.CloseIdleConnections()

	pinsMu.Lock()
	gotPins = append([]pinnedKey(nil), pinned...)
	pinsMu.Unlock()
	if len(gotPins) != 2 || gotPins[1] != (pinnedKey{dev: uint64(inodeBStat.Dev), ino: uint64(inodeBStat.Ino)}) {
		t.Fatalf("retry connect pinned %+v, want inode B (%d:%d) as second pin", gotPins, inodeBStat.Dev, inodeBStat.Ino)
	}
}
