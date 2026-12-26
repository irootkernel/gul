//go:build unix

package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	e31LiveAcceptanceEnv             = "GUL_E31_LIVE_ACCEPTANCE"
	e31PacketsDirEnv                 = "GUL_E31_PACKETS_DIR"
	e31EvidenceOutEnv                = "GUL_E31_EVIDENCE_OUT"
	e31CandidateAppEnv               = "GUL_E31_CANDIDATE_APP"
	e31ExternalConcurrentSiblingsEnv = "GUL_E31_EXTERNAL_CONCURRENT_SIBLINGS"

	e31GaoriRel  = "init07-bins/gaori-ctxrf/gaori"
	e31SorageRel = "init07-bins/sorage-epic028/sorage"
)

type e31PacketPins struct {
	PacketsDir string
	Dolgorae   string
	Podway     string
	Gaori      string
	Sorage     string
	Sanho      string
	Mulgae     string
	Haepari    string
	Haeryong   string
}

func e31ResolvePackets(t *testing.T) e31PacketPins {
	t.Helper()
	dir := os.Getenv(e31PacketsDirEnv)
	if dir == "" {
		abs, err := filepath.Abs(filepath.Join("..", "..", "..", ".producer-packets"))
		if err != nil {
			t.Fatalf("resolve default E31 packets dir: %v", err)
		}
		dir = abs
	}
	if !filepath.IsAbs(dir) {
		t.Fatalf("%s must be an absolute path: %q", e31PacketsDirEnv, dir)
	}
	verify := func(rel, wantSHA string) string {
		p := filepath.Join(dir, rel)
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("pinned E31 packet %s missing or not executable: %v", p, err)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read pinned E31 packet %s: %v", p, err)
		}
		sum := sha256.Sum256(raw)
		if digest := hex.EncodeToString(sum[:]); digest != wantSHA {
			t.Fatalf("packet %s SHA-256 = %s, want %s", rel, digest, wantSHA)
		}
		return p
	}
	return e31PacketPins{
		PacketsDir: dir,
		Dolgorae:   verify(e30DolgoraeRel, e30DolgoraeSHA),
		Podway:     verify(e30PodwayRel, e30PodwaySHA),
		Gaori:      verify(e31GaoriRel, e31GaoriSHA),
		Sorage:     verify(e31SorageRel, e31SorageSHA),
		Sanho:      verify(e30SanhoRel, e30SanhoSHA),
		Mulgae:     verify(e30MulgaeRel, e30MulgaeSHA),
		Haepari:    verify(e30HaepariRel, e30HaepariSHA),
		Haeryong:   verify(e30HaeryongRel, e30HaeryongSHA),
	}
}

// --- E30-FB-002 Hardened Protected-Tree Diff (Strict SQLite-only ~/.sorage tolerance) ---

func e31IsSQLiteRuntimeFile(rel string) bool {
	base := strings.ToLower(filepath.Base(rel))
	for _, suf := range []string{".db", ".db-wal", ".db-shm", ".sqlite", ".sqlite-wal", ".sqlite-shm", ".sqlite3", ".sqlite3-wal", ".sqlite3-shm"} {
		if strings.HasSuffix(base, suf) {
			return true
		}
	}
	return false
}

func e31CompareProtected(t *testing.T, before, after e30ProtectedSnapshot) e30ProtectedDiff {
	t.Helper()
	diff := e30ProtectedDiff{
		ImmutableViolations: []string{},
		HaepariSystemNotes:  []string{},
		SiblingViolations:   []string{},
		TreeEntryCounts:     map[string]int{},
	}
	for label, b := range before.Trees {
		a, ok := after.Trees[label]
		if !ok {
			diff.ImmutableViolations = append(diff.ImmutableViolations, label+": missing after snapshot")
			continue
		}
		diff.TreeEntryCounts[label] = len(a.Entries)
		isHaepariSys := strings.HasPrefix(label, "~/.haepari")
		if !isHaepariSys {
			diff.ImmutableTreesChecked++
		}
		if b.Exists != a.Exists {
			msg := fmt.Sprintf("%s: exists %t -> %t", label, b.Exists, a.Exists)
			if isHaepariSys {
				diff.HaepariSystemNotes = append(diff.HaepariSystemNotes, msg)
			} else {
				diff.ImmutableViolations = append(diff.ImmutableViolations, msg)
			}
			continue
		}
		if reflect.DeepEqual(b.Entries, a.Entries) {
			continue
		}

		// Collect per-entry granular changes.
		var added, removed, nonMtime, mtimeOnly int
		var changedPaths []string
		sqliteParentDirs := map[string]bool{}
		for k, bv := range b.Entries {
			av, exists := a.Entries[k]
			if !exists {
				removed++
				changedPaths = append(changedPaths, k)
				if e31IsSQLiteRuntimeFile(k) {
					sqliteParentDirs[filepath.Dir(k)] = true
				}
				continue
			}
			if bv != av {
				changedPaths = append(changedPaths, k)
				if e31IsSQLiteRuntimeFile(k) {
					sqliteParentDirs[filepath.Dir(k)] = true
				}
				if bv.Mode == av.Mode && bv.Size == av.Size && bv.IsDir == av.IsDir {
					mtimeOnly++
				} else {
					nonMtime++
				}
			}
		}
		for k := range a.Entries {
			if _, exists := b.Entries[k]; !exists {
				added++
				changedPaths = append(changedPaths, k)
				if e31IsSQLiteRuntimeFile(k) {
					sqliteParentDirs[filepath.Dir(k)] = true
				}
			}
		}
		summary := fmt.Sprintf("%s: added=%d removed=%d non_mtime=%d mtime_only=%d", label, added, removed, nonMtime, mtimeOnly)
		if isHaepariSys && added == 0 && removed == 0 && nonMtime == 0 {
			diff.HaepariSystemNotes = append(diff.HaepariSystemNotes, "concurrent-system-mtime-only: "+summary)
		} else if label == "~/.sorage" {
			// E30-FB-002: Narrow ~/.sorage tolerance strictly to SQLite DB/WAL/SHM files
			// (plus mtime-only on immediate parent directory of a changed SQLite file).
			allSQLite := len(changedPaths) > 0
			for _, rel := range changedPaths {
				if e31IsSQLiteRuntimeFile(rel) {
					continue
				}
				bv, hadB := b.Entries[rel]
				av, hadA := a.Entries[rel]
				isMtimeOnlyParentDir := hadB && hadA && bv.IsDir && av.IsDir && bv.Mode == av.Mode && sqliteParentDirs[rel]
				if !isMtimeOnlyParentDir {
					allSQLite = false
					break
				}
			}
			if allSQLite {
				diff.HaepariSystemNotes = append(diff.HaepariSystemNotes, "sorage-sqlite-runtime-only: "+summary)
			} else {
				diff.ImmutableViolations = append(diff.ImmutableViolations, summary)
			}
		} else {
			diff.ImmutableViolations = append(diff.ImmutableViolations, summary)
		}
	}
	allowedConcurrentSiblings := map[string]bool{}
	if raw := strings.TrimSpace(os.Getenv(e31ExternalConcurrentSiblingsEnv)); raw != "" {
		for tok := range strings.SplitSeq(raw, ",") {
			if name := strings.TrimSpace(tok); name != "" {
				allowedConcurrentSiblings[name] = true
			}
		}
	}
	for name, bStatus := range before.SiblingStatuses {
		diff.SiblingReposChecked++
		if aStatus := after.SiblingStatuses[name]; aStatus != bStatus {
			if allowedConcurrentSiblings[name] {
				diff.ConcurrentExternalSiblingNotes = append(diff.ConcurrentExternalSiblingNotes,
					fmt.Sprintf("external-concurrent-sibling: %s: git status changed during run (explicitly disclosed via %s; harness uses only ../.producer-packets/ binaries and /private/tmp/e31-*)", name, e31ExternalConcurrentSiblingsEnv))
			} else {
				diff.SiblingViolations = append(diff.SiblingViolations, fmt.Sprintf("sibling %s git status changed", name))
			}
		}
	}
	sort.Strings(diff.ImmutableViolations)
	sort.Strings(diff.HaepariSystemNotes)
	sort.Strings(diff.SiblingViolations)
	sort.Strings(diff.ConcurrentExternalSiblingNotes)
	return diff
}

func newE31CleanupTracker(t *testing.T, beforeProtected e30ProtectedSnapshot) *e30CleanupTracker {
	t.Helper()
	tr := &e30CleanupTracker{}
	// Register FIRST so Go executes this LIFO cleanup LAST, after all helper teardowns.
	t.Cleanup(func() {
		tr.mu.Lock()
		pgids := slices.Clone(tr.killPGIDs)
		manual := slices.Clone(tr.manualRoots)
		testingRoots := slices.Clone(tr.testingRoots)
		cb := tr.onFinalAudit
		tr.mu.Unlock()

		for _, pgid := range pgids {
			if pgid > 0 {
				_ = syscall.Kill(-pgid, syscall.SIGTERM)
			}
		}
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			alive := false
			for _, pgid := range pgids {
				if pgid > 0 && syscall.Kill(-pgid, 0) == nil {
					alive = true
					break
				}
			}
			if !alive {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		for _, pgid := range pgids {
			if pgid > 0 && syscall.Kill(-pgid, 0) == nil {
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
			}
		}
		for _, root := range manual {
			_ = os.RemoveAll(root)
		}

		allRoots := append(slices.Clone(manual), testingRoots...)
		audit := e30CleanupAudit{
			TrackedRoots:     len(allRoots),
			LeftoverProcs:    []string{},
			LeftoverSockets:  []string{},
			LeftoverTempDirs: []string{},
		}
		for attempt := 0; attempt < 20; attempt++ {
			audit.LeftoverProcs = audit.LeftoverProcs[:0]
			if out, err := exec.Command("/bin/ps", "-axo", "pid=,command=").Output(); err == nil {
				for line := range strings.Lines(string(out)) {
					fields := strings.Fields(line)
					if len(fields) < 2 {
						continue
					}
					pid, err := strconv.Atoi(fields[0])
					if err != nil || pid == os.Getpid() {
						continue
					}
					for _, root := range allRoots {
						if root != "" && strings.Contains(line, root) {
							audit.LeftoverProcs = append(audit.LeftoverProcs, strings.TrimSpace(line))
							break
						}
					}
				}
			}
			if len(audit.LeftoverProcs) == 0 {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		for _, root := range manual {
			if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
				audit.LeftoverTempDirs = append(audit.LeftoverTempDirs, filepath.Base(root))
			}
		}
		for _, root := range allRoots {
			if _, err := os.Lstat(root); err != nil {
				continue
			}
			_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
				if err == nil && d.Type()&os.ModeSocket != 0 {
					audit.LeftoverSockets = append(audit.LeftoverSockets, filepath.Base(p))
				}
				return nil
			})
		}
		audit.ZeroZeroZero = len(audit.LeftoverProcs) == 0 && len(audit.LeftoverSockets) == 0 && len(audit.LeftoverTempDirs) == 0

		afterProtected := e30CaptureProtected(t)
		pDiff := e31CompareProtected(t, beforeProtected, afterProtected)
		if !audit.ZeroZeroZero {
			t.Errorf("0/0/0 cleanup audit failed: procs=%v sockets=%v dirs=%v",
				audit.LeftoverProcs, audit.LeftoverSockets, audit.LeftoverTempDirs)
		}
		if len(pDiff.ImmutableViolations) > 0 {
			t.Errorf("protected immutable tree violations: %v", pDiff.ImmutableViolations)
		}
		if len(pDiff.SiblingViolations) > 0 {
			t.Errorf("sibling repo cleanliness violations: %v", pDiff.SiblingViolations)
		}
		if cb != nil {
			cb(audit, pDiff)
		}
	})
	return tr
}

// --- Self-Contained Fake Codex Shim with AQUARIUM_CONTEXT Recorder (Scenario 7 D37) ---

const e31FakeCodexScript = `#!/usr/bin/env python3
import json
import os
import sys
import uuid

if "--version" in sys.argv:
    print("codex-cli 0.172.0")
    sys.exit(0)

ctx_log = os.environ.get("E31_CODEX_CTX_LOG", "")
if ctx_log:
    try:
        with open(ctx_log, "a", encoding="utf-8") as fh:
            fh.write(json.dumps({
                "pid": os.getpid(),
                "aquarium_context": os.environ.get("AQUARIUM_CONTEXT", ""),
            }) + "\n")
    except Exception:
        pass

for raw in sys.stdin:
    line = raw.strip()
    if not line:
        continue
    try:
        msg = json.loads(line)
    except Exception:
        continue
    req_id = msg.get("id")
    method = msg.get("method", "")
    if req_id is None:
        continue
    if method == "initialize":
        resp = {"jsonrpc": "2.0", "id": req_id, "result": {"userAgent": "fake-codex/0.172.0"}}
    elif method in ("thread/start", "thread/resume"):
        tid = (msg.get("params") or {}).get("threadId") or ("thr-e31-" + uuid.uuid4().hex[:12])
        resp = {"jsonrpc": "2.0", "id": req_id, "result": {"thread": {"id": tid}}}
    elif method == "turn/start":
        resp = {"jsonrpc": "2.0", "id": req_id, "result": {"turn": {"id": "turn-e31-" + uuid.uuid4().hex[:12]}}}
    else:
        resp = {"jsonrpc": "2.0", "id": req_id, "result": {}}
    sys.stdout.write(json.dumps(resp) + "\n")
    sys.stdout.flush()
`

type e31DolgoraeDaemon struct {
	*e30DolgoraeDaemon
	ctxLogPath string
}

func startE31Dolgorae(t *testing.T, tracker *e30CleanupTracker, root, binSrc string, tel *e30Telemetry) *e31DolgoraeDaemon {
	t.Helper()
	binDir := filepath.Join(root, "dbin")
	home := filepath.Join(root, "dhome")
	dHome := filepath.Join(root, "dstate")
	runDir := filepath.Join(root, "drun")
	for _, dir := range []string{binDir, home, dHome, runDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(binDir, "dolgorae")
	copyAndVerifyBinary(t, binSrc, bin, e30DolgoraeSHA)
	fakeCodex := filepath.Join(binDir, "fake-codex")
	if err := os.WriteFile(fakeCodex, []byte(e31FakeCodexScript), 0o700); err != nil {
		t.Fatal(err)
	}
	ctxLogPath := filepath.Join(root, "dolgorae-codex-ctx.jsonl")
	realSock := filepath.Join(runDir, "r.sock")
	proxySock := filepath.Join(runDir, "p.sock")
	tracker.preflightCheck(t, "dolgorae.home", dHome, false)
	tracker.preflightCheck(t, "dolgorae.realSock", realSock, true)
	tracker.preflightCheck(t, "dolgorae.proxySock", proxySock, true)

	cmd := exec.Command(bin, "serve", "--home", dHome, "--socket", realSock)
	cmd.Dir = root
	cmd.Env = []string{
		"HOME=" + home,
		"TMPDIR=" + root,
		"XDG_CONFIG_HOME=" + filepath.Join(home, "xdg-cfg"),
		"XDG_DATA_HOME=" + filepath.Join(home, "xdg-data"),
		"XDG_CACHE_HOME=" + filepath.Join(home, "xdg-cache"),
		"DOLGORAE_HOME=" + dHome,
		"DOLGORAE_SOCKET=" + realSock,
		"DOLGORAE_CODEX_BIN=" + fakeCodex,
		"E31_CODEX_CTX_LOG=" + ctxLogPath,
		"PATH=/usr/bin:/bin",
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	logFile, err := os.OpenFile(filepath.Join(root, "dolgorae.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		t.Fatalf("start dolgorae serve: %v", err)
	}
	_ = logFile.Close()
	tracker.addKillPGID(cmd.Process.Pid)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	direct := dolgoraev2.NewClient(realSock)
	t.Cleanup(direct.CloseIdleConnections)
	readyCtx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for {
		health, err := direct.Health(readyCtx)
		if err == nil && health.Status == "ok" && health.APIVersion == "v2" {
			break
		}
		select {
		case exitErr := <-done:
			rawLog, _ := os.ReadFile(filepath.Join(root, "dolgorae.log"))
			t.Fatalf("dolgorae serve exited before ready: %v\n%s", exitErr, rawLog)
		case <-readyCtx.Done():
			rawLog, _ := os.ReadFile(filepath.Join(root, "dolgorae.log"))
			t.Fatalf("dolgorae serve not ready: %v\n%s", err, rawLog)
		case <-time.After(100 * time.Millisecond):
		}
	}
	caps, err := direct.Capabilities(readyCtx)
	if err != nil || !caps.ContextRefs.Supported {
		t.Fatalf("dolgorae capabilities missing context_refs.supported: %+v (%v)", caps, err)
	}
	startE30CountingUDSProxy(t, domain.ToolDolgorae, proxySock, realSock, tel)
	return &e31DolgoraeDaemon{
		e30DolgoraeDaemon: &e30DolgoraeDaemon{
			binary: bin, home: home, dHome: dHome,
			realSocket: realSock, proxySocket: proxySock,
			cmd: cmd, pid: cmd.Process.Pid, done: done, client: direct,
		},
		ctxLogPath: ctxLogPath,
	}
}

func newAttachedTLSClient(t *testing.T, certDER []byte) *http.Client {
	t.Helper()
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		t.Fatalf("parse attached Candidate.app cert: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			RootCAs:    pool,
			MinVersion: tls.VersionTLS13,
		},
	}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 15 * time.Second}
}

// --- 5-Worktree Sanho Setup (E30-FB-003) ---

type e31SanhoMultiWT struct {
	e30SanhoSetup
	linkedWorktrees []string
}

func setupE31SanhoRepoMultiWT(t *testing.T, tracker *e30CleanupTracker, root, sanhoSrc, wsMain string, linkedPaths []string) e31SanhoMultiWT {
	t.Helper()
	if len(linkedPaths) < 4 {
		t.Fatalf("E30-FB-003 requires >=4 linked worktrees (total >=5 worktrees), got %d", len(linkedPaths))
	}
	base := setupE30SanhoRepo(t, tracker, root, sanhoSrc, wsMain, linkedPaths[0])
	canonBare := filepath.Join(root, "canon.git")
	envList := make([]string, 0, len(base.env))
	for _, k := range slices.Sorted(maps.Keys(base.env)) {
		envList = append(envList, k+"="+base.env[k])
	}
	run := func(dir, prog string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), prog, args...)
		cmd.Dir = dir
		cmd.Env = envList
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("sanho multi-wt setup %s %v in %s failed: %v\n%s", filepath.Base(prog), args, dir, err, out)
		}
	}
	for i := 1; i < len(linkedPaths); i++ {
		branch := fmt.Sprintf("linked-%d", i+1)
		run(wsMain, "/usr/bin/git", "worktree", "add", "-q", "-b", branch, linkedPaths[i])
		run(linkedPaths[i], base.binary, "init", "--project", "e30-live", "--docs-repo-url", "file://"+canonBare,
			"--actor-email", "e30@gul.invalid", "--force", "-y")
	}
	return e31SanhoMultiWT{
		e30SanhoSetup:   base,
		linkedWorktrees: linkedPaths,
	}
}

// --- Live Sorage EPIC-028 Daemon + Counting UDS Proxy ---

type e31LiveSorage struct {
	workRoot      string
	binCopy       string
	sorageHome    string
	proxyRoot     string
	proxySock     string
	realSock      string
	port          int
	env           []string
	alphaID       string
	senderDir     string
	channelUUID   string
	handoffID     string
	joinRefOnlyID string
	foreignID     string
	memoID        string
	stopProxy     func()
	stopDaemon    func()
	lockToken     func()
	unlockToken   func()
}

func startE31LiveSorage(
	t *testing.T,
	tracker *e30CleanupTracker,
	root, binSrc string,
	tel *e30Telemetry,
	repoRef, taskRef, dolgSessRef, pwActiveRef, gaoriRunRef, mainWTRef, realLockReqRef string,
) *e31LiveSorage {
	t.Helper()
	// Allocate short /private/tmp/e31s-* root so <sorageHome>/run/daemon.sock <= 103B.
	workRoot, err := os.MkdirTemp("/private/tmp", "e31s-*")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(workRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	workRoot, err = filepath.EvalSymlinks(workRoot)
	if err != nil {
		t.Fatal(err)
	}
	tracker.addManualRoot(workRoot)
	t.Cleanup(func() { _ = os.RemoveAll(workRoot) })

	binCopy := filepath.Join(workRoot, "sorage")
	copyAndVerifyBinary(t, binSrc, binCopy, e31SorageSHA)

	homeDir := filepath.Join(workRoot, "h")
	sorageHome := filepath.Join(workRoot, "s")
	tmpDir := filepath.Join(workRoot, "t")
	senderDir := filepath.Join(workRoot, "ws", "alpha")
	recipientDir := filepath.Join(workRoot, "ws", "beta")
	for _, dir := range []string{homeDir, tmpDir, senderDir, recipientDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	sorageEnv := []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + homeDir,
		"TMPDIR=" + tmpDir,
		"SORAGE_HOME=" + sorageHome,
		"SORAGE_WEB_SUPPRESS_OPEN=1",
	}

	port := freeLoopbackPort(t)
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "init", "--non-interactive", "--port", strconv.Itoa(port), "--json")

	alphaOut := runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "project", "add", "--name", "Alpha", "--slug", "alpha", "--dir", senderDir, "--json")
	var alphaResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Project struct {
				ID string `json:"id"`
			} `json:"project"`
		} `json:"data"`
	}
	if err := json.Unmarshal(alphaOut, &alphaResp); err != nil || !alphaResp.OK || alphaResp.Data.Project.ID == "" {
		t.Fatalf("live sorage project add alpha: %s err=%v", alphaOut, err)
	}
	alphaID := alphaResp.Data.Project.ID
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "project", "add", "--name", "Beta", "--slug", "beta", "--dir", recipientDir, "--json")

	// Seed real open Channel for target-only aq:sorage:channel:<uuid> navigation!
	chOut := runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "create", "ops-e31-t2", "--title", "E31-T2 Target-Only Channel", "--main", "lead", "--json")
	var chResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Channel struct {
				ID string `json:"id"`
			} `json:"channel"`
		} `json:"data"`
	}
	if err := json.Unmarshal(chOut, &chResp); err != nil || !chResp.OK || chResp.Data.Channel.ID == "" {
		t.Fatalf("live sorage channel create: %s err=%v", chOut, err)
	}
	chanUUID := chResp.Data.Channel.ID
	chanRef := "aq:sorage:channel:" + chanUUID
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "add", "ops-e31-t2", "worker-1", "--role", "worker", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", "ops-e31-t2", "--from", "worker-1", "--kind", "report", "--ref", "E31-T2", "--body", "Live E31-T2 channel report", "--json")

	// Seed Handoff 1 (full correlated chain + channelRef + realLockReqRef) via live CLI `sorage send --context-ref`.
	h1Out := runIsolatedSorage(t, binCopy, senderDir, sorageEnv,
		"send", "--to", "beta", "--title", "E31-T2 Live Correlated Handoff",
		"--body", "# Live Sorage EPIC-028 Handoff\n\nCorrelated with Dolgorae, Podway, Gaori, Haepari, and Channel.\n",
		"--context-ref", repoRef,
		"--context-ref", taskRef,
		"--context-ref", dolgSessRef,
		"--context-ref", pwActiveRef,
		"--context-ref", gaoriRunRef,
		"--context-ref", mainWTRef,
		"--context-ref", chanRef,
		"--context-ref", realLockReqRef,
		"--json")
	var hResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Handoffs []struct {
				HandoffID string `json:"handoffId"`
			} `json:"handoffs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(h1Out, &hResp); err != nil || !hResp.OK || len(hResp.Data.Handoffs) != 1 || hResp.Data.Handoffs[0].HandoffID == "" {
		t.Fatalf("live sorage send h1: %s err=%v", h1Out, err)
	}
	handoffID := hResp.Data.Handoffs[0].HandoffID

	// Seed Handoff 2 (JoinRefs-only: solely carries realLockReqRef!) via live CLI.
	h2Out := runIsolatedSorage(t, binCopy, senderDir, sorageEnv,
		"send", "--to", "beta", "--title", "E31-T2 Live JoinRefs-Only Handoff",
		"--body", "# Solely carries live Haepari lock-request handle\n",
		"--context-ref", realLockReqRef,
		"--json")
	hResp.Data.Handoffs = nil
	if err := json.Unmarshal(h2Out, &hResp); err != nil || !hResp.OK || len(hResp.Data.Handoffs) != 1 || hResp.Data.Handoffs[0].HandoffID == "" {
		t.Fatalf("live sorage send h2: %s err=%v", h2Out, err)
	}
	joinRefOnlyID := hResp.Data.Handoffs[0].HandoffID

	// Seed Handoff 3 (Scenario 5 foreign_scope: carries repo-less roadmap anchor ONLY!).
	h3Out := runIsolatedSorage(t, binCopy, senderDir, sorageEnv,
		"send", "--to", "beta", "--title", "E31-T2 Live Foreign Scope Handoff",
		"--body", "# Repo-less roadmap task anchor\n",
		"--context-ref", "aq:aquarium:task:FOREIGN-T1",
		"--json")
	hResp.Data.Handoffs = nil
	if err := json.Unmarshal(h3Out, &hResp); err != nil || !hResp.OK || len(hResp.Data.Handoffs) != 1 || hResp.Data.Handoffs[0].HandoffID == "" {
		t.Fatalf("live sorage send h3: %s err=%v", h3Out, err)
	}
	foreignID := hResp.Data.Handoffs[0].HandoffID

	// Seed Memo 1 via live CLI `sorage memo add --context-ref` + D11 replay-only check with altered refs!
	memoKey := "11111111-1111-4111-8111-e31000000201"
	mOut := runIsolatedSorage(t, binCopy, workRoot, sorageEnv,
		"memo", "add", "--project", "alpha",
		"--title", "E31-T2 Live Correlated Memo",
		"--body", "Correlated live EPIC-028 memo",
		"--idempotency-key", memoKey,
		"--context-ref", repoRef,
		"--context-ref", taskRef,
		"--context-ref", dolgSessRef,
		"--context-ref", realLockReqRef,
		"--json")
	var mResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Memo struct {
				ID          string   `json:"id"`
				ContextRefs []string `json:"context_refs"`
			} `json:"memo"`
			Replayed bool `json:"replayed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(mOut, &mResp); err != nil || !mResp.OK || mResp.Data.Memo.ID == "" {
		t.Fatalf("live sorage memo add: %s err=%v", mOut, err)
	}
	memoID := mResp.Data.Memo.ID
	// D11 replay-only check with altered --context-ref: must replay cleanly with original refs!
	mReplayOut := runIsolatedSorage(t, binCopy, workRoot, sorageEnv,
		"memo", "add", "--project", "alpha",
		"--title", "E31-T2 Live Correlated Memo",
		"--body", "Correlated live EPIC-028 memo",
		"--idempotency-key", memoKey,
		"--replay-only",
		"--context-ref", "aq:aquarium:task:E31-ALTERED-D11",
		"--json")
	var mReplayResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Memo struct {
				ID          string   `json:"id"`
				ContextRefs []string `json:"context_refs"`
			} `json:"memo"`
			Replayed bool `json:"replayed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(mReplayOut, &mReplayResp); err != nil || !mReplayResp.OK ||
		!mReplayResp.Data.Replayed || mReplayResp.Data.Memo.ID != memoID ||
		!slices.Equal(mReplayResp.Data.Memo.ContextRefs, mResp.Data.Memo.ContextRefs) {
		t.Fatalf("D11 live Sorage memo replay-only with altered refs failed: %s err=%v", mReplayOut, err)
	}

	// Start isolated sorage-epic028 daemon!
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "daemon", "start", "--json")

	stateTokenPath := filepath.Join(sorageHome, "state", "api-token")
	lockToken := func() {
		t.Helper()
		if err := os.Chmod(stateTokenPath, 0o000); err != nil {
			t.Fatalf("chmod 0000 %s: %v", stateTokenPath, err)
		}
	}
	unlockToken := func() {
		_ = os.Chmod(stateTokenPath, 0o600)
	}

	var daemonStopped atomic.Bool
	stopDaemon := func() {
		if daemonStopped.Swap(true) {
			return
		}
		unlockToken()
		var pid int
		if raw, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome)); err == nil {
			var rec serviceclient.SorageDaemonRecord
			if json.Unmarshal(raw, &rec) == nil {
				pid = rec.PID
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binCopy, "daemon", "stop", "--json")
		cmd.Dir = workRoot
		cmd.Env = sorageEnv
		_, _ = cmd.CombinedOutput()
		if pid > 1 {
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if err := syscall.Kill(pid, 0); err != nil {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	t.Cleanup(stopDaemon)

	realSock, err := serviceclient.SorageSocketPath(sorageHome)
	if err != nil {
		t.Fatalf("live SorageSocketPath: %v", err)
	}
	tracker.preflightCheck(t, "sorage.realSock", realSock, true)

	// Verify §5.3 R1-28/SVC-009 explicit fields vs audit-only Aquarium-Context header
	// AND >16 explicit refs fail-closed 422 BEFORE locking api-token for Gul's lifecycle.
	e31VerifySorageI1CreationRules(t, realSock, port, sorageHome, senderDir, alphaID, pwActiveRef, taskRef, realLockReqRef)

	// Lock state/api-token to 0000 for Gul's entire UDS lifecycle.
	lockToken()

	// Mount counting UDS proxy at <proxyRoot>/run/daemon.sock with rewritten daemon.json.
	proxyRoot := filepath.Join(workRoot, "p")
	proxyRun := filepath.Join(proxyRoot, "run")
	if err := os.MkdirAll(proxyRun, 0o700); err != nil {
		t.Fatal(err)
	}
	proxySock := filepath.Join(proxyRun, "daemon.sock")
	tracker.preflightCheck(t, "sorage.proxySock", proxySock, true)
	stopProxy := startE30CountingUDSProxy(t, domain.ToolSorage, proxySock, realSock, tel)

	rawDaemon, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome))
	if err != nil {
		t.Fatalf("read live sorage daemon.json: %v", err)
	}
	var rec map[string]any
	if err := json.Unmarshal(rawDaemon, &rec); err != nil {
		t.Fatal(err)
	}
	rec["socketPath"] = proxySock
	proxyDaemonRaw, _ := json.Marshal(rec)
	if err := os.WriteFile(filepath.Join(proxyRun, "daemon.json"), proxyDaemonRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	return &e31LiveSorage{
		workRoot: workRoot, binCopy: binCopy, sorageHome: sorageHome,
		proxyRoot: proxyRoot, proxySock: proxySock, realSock: realSock,
		port: port, env: sorageEnv, alphaID: alphaID, senderDir: senderDir,
		channelUUID: chanUUID, handoffID: handoffID, joinRefOnlyID: joinRefOnlyID,
		foreignID: foreignID, memoID: memoID,
		stopProxy: stopProxy, stopDaemon: stopDaemon,
		lockToken: lockToken, unlockToken: unlockToken,
	}
}

func e31VerifySorageI1CreationRules(t *testing.T, realSock string, port int, sorageHome, senderDir, alphaID, pwRef, taskRef, lockRef string) {
	t.Helper()
	udsClient := e31NewUDSHTTPClient(realSock)
	rawTok, err := os.ReadFile(filepath.Join(sorageHome, "state", "api-token"))
	if err != nil {
		t.Fatalf("read isolated sorage api-token: %v", err)
	}
	rootToken := strings.TrimSpace(string(rawTok))
	rootBase := fmt.Sprintf("http://127.0.0.1:%d", port)
	rootClient := &http.Client{Timeout: 15 * time.Second}
	headerAuditOnly := "aq:aquarium:task:E31-T2-HEADER-AUDIT-ONLY"

	// 1. JSON POST /api/v1/handoffs/import-path + Aquarium-Context header
	jsonBody, _ := json.Marshal(map[string]any{
		"as": "alpha", "to": "beta", "title": "E31-T2 R1-28 JSON Handoff",
		"body": "JSON body", "senderPath": senderDir, "context_refs": []string{pwRef, lockRef},
	})
	req, _ := http.NewRequest(http.MethodPost, rootBase+"/api/v1/handoffs/import-path", bytes.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+rootToken)
	req.Header.Set("Aquarium-Context", headerAuditOnly)
	resp, err := rootClient.Do(req)
	if err != nil {
		t.Fatalf("Sorage JSON import-path: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("Sorage JSON import-path status=%d body=%s", resp.StatusCode, raw)
	}
	var hCreated struct {
		Data struct {
			Handoffs []struct {
				HandoffID string `json:"handoffId"`
			} `json:"handoffs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &hCreated); err != nil || len(hCreated.Data.Handoffs) != 1 {
		t.Fatalf("parse Sorage JSON import-path: %s", raw)
	}
	gReq, _ := http.NewRequest(http.MethodGet, "http://localhost/api/v1/handoffs/"+hCreated.Data.Handoffs[0].HandoffID+"?asUser=true", nil)
	gReq.Header.Set("Aquarium-Actor", "user")
	gResp, err := udsClient.Do(gReq)
	if err != nil {
		t.Fatal(err)
	}
	gRaw, _ := io.ReadAll(gResp.Body)
	_ = gResp.Body.Close()
	if !strings.Contains(string(gRaw), pwRef) || !strings.Contains(string(gRaw), lockRef) || strings.Contains(string(gRaw), headerAuditOnly) {
		t.Fatalf("R1-28/SVC-009 Sorage JSON handoff persisted wrong refs: %s", gRaw)
	}

	// 2. Multipart POST /api/v1/memos + Aquarium-Context header
	var mmBuf bytes.Buffer
	mmw := multipart.NewWriter(&mmBuf)
	metaJSON, _ := json.Marshal(map[string]any{
		"projectId": alphaID, "title": "E31-T2 R1-28 Multipart Memo",
		"context_refs": []string{taskRef, lockRef},
	})
	_ = mmw.WriteField("meta", string(metaJSON))
	_ = mmw.WriteField("body", "Multipart body\n")
	_ = mmw.Close()
	mmReq, _ := http.NewRequest(http.MethodPost, "http://localhost/api/v1/memos", &mmBuf)
	mmReq.Header.Set("Content-Type", mmw.FormDataContentType())
	mmReq.Header.Set("Aquarium-Actor", "user")
	mmReq.Header.Set("Aquarium-Context", headerAuditOnly)
	mmReq.Header.Set("Idempotency-Key", "99999999-9999-4999-8999-e31000000212")
	mmResp, err := udsClient.Do(mmReq)
	if err != nil {
		t.Fatal(err)
	}
	mmRaw, _ := io.ReadAll(mmResp.Body)
	_ = mmResp.Body.Close()
	if mmResp.StatusCode != http.StatusOK && mmResp.StatusCode != http.StatusCreated {
		t.Fatalf("Sorage multipart memo status=%d body=%s", mmResp.StatusCode, mmRaw)
	}
	if !strings.Contains(string(mmRaw), taskRef) || strings.Contains(string(mmRaw), headerAuditOnly) {
		t.Fatalf("R1-28/SVC-009 Sorage multipart memo persisted wrong refs: %s", mmRaw)
	}

	// 3. >16 explicit refs (including duplicate) fail-closed 422 before any domain record effect.
	over17 := make([]string, 17)
	for i := range over17 {
		idx := i
		if i == 16 {
			idx = 0 // duplicate to prove pre-dedup cap enforcement (§7.5)
		}
		over17[i] = fmt.Sprintf("aq:aquarium:task:E31-T2-OVER-%02d", idx)
	}
	badHBody, _ := json.Marshal(map[string]any{
		"as": "alpha", "to": "beta", "title": "E31-T2-OVER16-HANDOFF", "body": "x", "senderPath": senderDir, "context_refs": over17,
	})
	badHReq, _ := http.NewRequest(http.MethodPost, rootBase+"/api/v1/handoffs/import-path", bytes.NewReader(badHBody))
	badHReq.Header.Set("Content-Type", "application/json")
	badHReq.Header.Set("Authorization", "Bearer "+rootToken)
	badHResp, err := rootClient.Do(badHReq)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(badHResp.Body)
	_ = badHResp.Body.Close()
	if badHResp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on >16 Sorage handoff refs, got %d", badHResp.StatusCode)
	}
	badMBody, _ := json.Marshal(map[string]any{
		"projectId": alphaID, "title": "E31-T2-OVER16-MEMO", "body": "x", "context_refs": over17,
	})
	badMReq, _ := http.NewRequest(http.MethodPost, "http://localhost/api/v1/memos", bytes.NewReader(badMBody))
	badMReq.Header.Set("Content-Type", "application/json")
	badMReq.Header.Set("Aquarium-Actor", "user")
	badMReq.Header.Set("Idempotency-Key", "99999999-9999-4999-8999-e31000000299")
	badMResp, err := udsClient.Do(badMReq)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(badMResp.Body)
	_ = badMResp.Body.Close()
	if badMResp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on >16 Sorage memo refs, got %d", badMResp.StatusCode)
	}
}

// --- Loopback Telemetry Window Marker Server (E30-FB-002) ---

type e31MarkerServer struct {
	URL     string
	mu      sync.Mutex
	active  map[string]e30SnapshotMark
	windows map[string]map[string]e30ToolBreakdown
	close   func()
}

func startE31MarkerServer(t *testing.T, tel *e30Telemetry) *e31MarkerServer {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ms := &e31MarkerServer{
		URL:     "http://" + ln.Addr().String(),
		active:  map[string]e30SnapshotMark{},
		windows: map[string]map[string]e30ToolBreakdown{},
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			name := r.URL.Query().Get("name")
			if name == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			switch r.URL.Path {
			case "/window/start":
				ms.mu.Lock()
				ms.active[name] = tel.mark()
				ms.mu.Unlock()
				w.WriteHeader(http.StatusOK)
			case "/window/end":
				ms.mu.Lock()
				m, ok := ms.active[name]
				if ok {
					delete(ms.active, name)
				}
				ms.mu.Unlock()
				if !ok {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				h, s := tel.diff(m)
				ms.mu.Lock()
				ms.windows[name] = e30ClassifyDiff(h, s)
				ms.mu.Unlock()
				w.WriteHeader(http.StatusOK)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}),
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ln)
	}()
	ms.close = sync.OnceFunc(func() {
		_ = srv.Close()
		_ = ln.Close()
		<-done
	})
	t.Cleanup(ms.close)
	return ms
}

func (ms *e31MarkerServer) window(name string) (map[string]e30ToolBreakdown, bool) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	w, ok := ms.windows[name]
	return w, ok
}

// --- Packaged Gul Candidate.app Verification & Real `gul diagnose --json` Samples ---

type e31CandidateResult struct {
	AppPath              string         `json:"app_path"`
	ExecutableRel        string         `json:"executable_rel"`
	ExecutableSHA256     string         `json:"executable_sha256"`
	DesktopAuthorityTrue bool           `json:"desktop_authority_true"`
	DiagnoseSamples      map[string]any `json:"diagnose_samples"`
}

func verifyE31CandidateApp(t *testing.T, tracker *e30CleanupTracker, root, dolgSock, wsRoot string) e31CandidateResult {
	t.Helper()
	appPath := os.Getenv(e31CandidateAppEnv)
	if appPath == "" {
		// Automatically package an isolated Gul Candidate.app inside scratch root so
		// E31-T2 always verifies a real release-tagged Candidate.app with zero repo mutations.
		repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			t.Fatal(err)
		}
		pkgOut := filepath.Join(root, "cand-pkg")
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "bash", filepath.Join(repoRoot, "scripts", "package-app.sh"), pkgOut, "candidate")
		cmd.Dir = repoRoot
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("package Gul Candidate.app failed: %v\n%s", err, out)
		}
		appPath = filepath.Join(pkgOut, "Gul Candidate.app")
	}
	exePath := filepath.Join(appPath, "Contents", "MacOS", "gul")
	info, err := os.Stat(exePath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("Gul Candidate.app executable missing or not executable at %s: %v", exePath, err)
	}
	exeSHA, err := sha256File(exePath)
	if err != nil {
		t.Fatalf("hash Gul Candidate.app executable: %v", err)
	}

	candHome := filepath.Join(root, "cand-home")
	candData := filepath.Join(root, "cand-data")
	candTmp := filepath.Join(root, "cand-tmp")
	for _, dir := range []string{candHome, candTmp} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	candPort := freeLoopbackPort(t)
	candEnv := []string{
		"HOME=" + candHome,
		"TMPDIR=" + candTmp,
		"PATH=/usr/bin:/bin",
	}

	runDiag := func(extra ...string) (int, map[string]any) {
		t.Helper()
		args := append([]string{"diagnose", "--json", "--data-directory", candData}, extra...)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exePath, args...)
		cmd.Dir = root
		cmd.Env = candEnv
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code = exitErr.ExitCode()
			} else {
				t.Fatalf("run gul diagnose %v: %v (stderr=%s)", args, err, stderr.String())
			}
		}
		var doc map[string]any
		if decErr := json.Unmarshal(stdout.Bytes(), &doc); decErr != nil {
			t.Fatalf("parse gul diagnose JSON %v (exit=%d): %v\nstdout=%s\nstderr=%s", args, code, decErr, stdout.String(), stderr.String())
		}
		return code, doc
	}

	// Sample 1: not_running (before starting isolated gul serve).
	codeNotRun, docNotRun := runDiag()
	if codeNotRun == 0 || docNotRun["ok"] != false {
		t.Fatalf("expected not_running diagnose exit!=0 & ok=false, got code=%d doc=%v", codeNotRun, docNotRun)
	}

	// Start isolated packaged `Gul Candidate.app/Contents/MacOS/gul serve`.
	if err := os.MkdirAll(candData, 0o700); err != nil {
		t.Fatal(err)
	}
	serveCmd := exec.Command(exePath, "serve",
		"--data-directory", candData,
		"--port", strconv.Itoa(candPort),
		"--library-port", "-1",
		"--dolgorae-socket", dolgSock,
		"--workspace-root", wsRoot,
	)
	serveCmd.Dir = root
	serveCmd.Env = candEnv
	serveCmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	logFile, err := os.Create(filepath.Join(root, "candidate-serve.log"))
	if err != nil {
		t.Fatal(err)
	}
	serveCmd.Stdout, serveCmd.Stderr = logFile, logFile
	if err := serveCmd.Start(); err != nil {
		_ = logFile.Close()
		t.Fatalf("start packaged Candidate.app serve: %v", err)
	}
	_ = logFile.Close()
	tracker.addKillPGID(serveCmd.Process.Pid)
	serveDone := make(chan error, 1)
	go func() { serveDone <- serveCmd.Wait() }()
	stopServe := sync.OnceFunc(func() {
		_ = syscall.Kill(-serveCmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-serveDone:
		case <-time.After(5 * time.Second):
			_ = syscall.Kill(-serveCmd.Process.Pid, syscall.SIGKILL)
			<-serveDone
		}
	})
	defer stopServe()

	// Wait for verified Attach() against the packaged Candidate.app owner!
	var attached Attachment
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		v, err := Attach(t.Context(), candData)
		if err == nil && v.DesktopCredential != "" && v.Origin != "" {
			attached = v
			break
		}
		select {
		case exitErr := <-serveDone:
			rawLog, _ := os.ReadFile(filepath.Join(root, "candidate-serve.log"))
			t.Fatalf("packaged Candidate.app serve exited early: %v\n%s", exitErr, rawLog)
		default:
		}
		time.Sleep(100 * time.Millisecond)
	}
	if attached.DesktopCredential == "" {
		rawLog, _ := os.ReadFile(filepath.Join(root, "candidate-serve.log"))
		t.Fatalf("packaged Candidate.app did not become attachable within 20s:\n%s", rawLog)
	}

	// Verify desktop_authority (`desktop: true` in proto3 JSON) via real SettingsService/Get
	// authenticated with the packaged Candidate.app's SetupCredential + DesktopCredential!
	desktopAuthorityTrue := verifyE31CandidateDesktopAuthority(t, attached)

	// Sample 2: local_only (running isolated packaged owner, remote disabled).
	codeLocal, docLocal := runDiag()
	if codeLocal != 0 || docLocal["ok"] != true {
		t.Fatalf("expected local_only diagnose exit=0 & ok=true, got code=%d doc=%v", codeLocal, docLocal)
	}
	localDelivery, _ := docLocal["local_delivery"].(map[string]any)
	if localDelivery["status"] != "verified" {
		t.Fatalf("expected local_delivery.status=verified, got %v", docLocal)
	}

	// Sample 3: owner_remote_disabled (explicit --tailnet-host while owner has remote disabled).
	codeMismatch, docMismatch := runDiag("--tailnet-host", fmt.Sprintf("gul.tail123.ts.net:%d", candPort))
	if codeMismatch == 0 || docMismatch["ok"] != false {
		t.Fatalf("expected owner_remote_disabled diagnose exit!=0 & ok=false, got code=%d doc=%v", codeMismatch, docMismatch)
	}
	remVer, _ := docMismatch["remote_verified"].(map[string]any)
	if remVer["reason"] != "owner_remote_disabled" {
		t.Fatalf("expected remote_verified.reason=owner_remote_disabled, got %v", docMismatch)
	}

	stopServe()
	return e31CandidateResult{
		AppPath:              filepath.Base(appPath),
		ExecutableRel:        "Gul Candidate.app/Contents/MacOS/gul",
		ExecutableSHA256:     "sha256:" + exeSHA,
		DesktopAuthorityTrue: desktopAuthorityTrue,
		DiagnoseSamples: map[string]any{
			"not_running":           map[string]any{"exit_code": codeNotRun, "report": docNotRun},
			"local_only":            map[string]any{"exit_code": codeLocal, "report": docLocal},
			"owner_remote_disabled": map[string]any{"exit_code": codeMismatch, "report": docMismatch},
		},
	}
}

func verifyE31CandidateDesktopAuthority(t *testing.T, view Attachment) bool {
	t.Helper()
	// Build TLS client trusting only the attached owner's exact DER certificate.
	cli := newAttachedTLSClient(t, view.CertificateDER)
	// First-run setup via AuthService/Setup using SetupCredential, then Login, then SettingsService/Get with DesktopCredential!
	doPost := func(path string, payload any, hdrs map[string]string, cookies []*http.Cookie) (*http.Response, []byte) {
		raw, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, view.Origin+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connect-Protocol-Version", "1")
		req.Header.Set("Origin", view.Origin)
		req.Header.Set("X-Gul-Request", "1")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Sec-Fetch-Mode", "cors")
		req.Header.Set("Sec-Fetch-Dest", "empty")
		for k, v := range hdrs {
			req.Header.Set(k, v)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		resp, err := cli.Do(req)
		if err != nil {
			t.Fatalf("Candidate.app POST %s: %v", path, err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		return resp, body
	}

	setupResp, setupBody := doPost(rpc.AuthServiceFirstRunSetupProcedure, &pb.FirstRunSetupRequest{
		Password: []byte(platformPassword),
	}, map[string]string{"X-Gul-Setup": view.SetupCredential}, nil)
	if setupResp.StatusCode != http.StatusOK {
		t.Fatalf("Candidate.app FirstRunSetup HTTP %d: %s", setupResp.StatusCode, setupBody)
	}
	loginResp, loginBody := doPost(rpc.AuthServiceLoginProcedure, &pb.LoginRequest{
		Password: []byte(platformPassword),
	}, nil, nil)
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("Candidate.app Login HTTP %d: %s", loginResp.StatusCode, loginBody)
	}
	var loginDoc struct {
		Session struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"session"`
	}
	if err := json.Unmarshal(loginBody, &loginDoc); err != nil || loginDoc.Session.CSRFToken == "" {
		t.Fatalf("Candidate.app Login decode: %v (%s)", err, loginBody)
	}
	setResp, setBody := doPost(rpc.SettingsServiceGetProcedure, &pb.SettingsServiceGetRequest{}, map[string]string{
		"X-Gul-CSRF":    loginDoc.Session.CSRFToken,
		"X-Gul-Desktop": view.DesktopCredential,
	}, loginResp.Cookies())
	if setResp.StatusCode != http.StatusOK {
		t.Fatalf("Candidate.app SettingsService/Get HTTP %d: %s", setResp.StatusCode, setBody)
	}
	var setDoc map[string]any
	if err := json.Unmarshal(setBody, &setDoc); err != nil {
		t.Fatalf("Candidate.app SettingsService/Get decode: %v (%s)", err, setBody)
	}
	desktopVal, _ := setDoc["desktop"].(bool)
	if !desktopVal {
		t.Fatalf("Candidate.app desktop-authenticated SettingsService/Get expected proto3 JSON desktop=true, got: %s", setBody)
	}
	return true
}

// --- Evidence Bundle Writer (pins.json, scenarios.json, checks.json, redacted-logs.txt, manifest.json) ---

func e31WriteEvidenceBundle(
	t *testing.T,
	evidenceOut string,
	pins e31PacketPins,
	cand e31CandidateResult,
	scenarios map[string]any,
	checks map[string]any,
	browserUA string,
) {
	t.Helper()
	if evidenceOut == "" {
		return
	}
	if err := os.MkdirAll(evidenceOut, 0o755); err != nil {
		t.Errorf("mkdir E31 evidence out: %v", err)
		return
	}
	repoRoot, _ := filepath.Abs(filepath.Join("..", ".."))
	gitHead := "unknown"
	if out, err := exec.Command("/usr/bin/git", "-C", repoRoot, "rev-parse", "HEAD").Output(); err == nil {
		gitHead = strings.TrimSpace(string(out))
	}

	pinsDoc := map[string]any{
		"schema":               "gul.e31-t2-pins/v1",
		"work_unit":            "E31-T2",
		"git_head":             gitHead,
		"gul_candidate_app":    cand.ExecutableRel,
		"gul_candidate_sha256": cand.ExecutableSHA256,
		"browser": map[string]any{
			"channel":    "chrome",
			"headless":   true,
			"user_agent": browserUA,
		},
		"contract_pins": map[string]string{
			"podway_v0220_manifest":    contracts.PodwayV0220Digest,
			"sorage_epic028_openapi":   e31SorageEPIC028OpenAPIDigest,
			"sorage_epic028_manifest":  e31SorageEPIC028ManifestDigest,
			"haeryong_k10_schema":      contracts.HaeryongSchemaPin,
			"haeryong_k10_manifest":    contracts.HaeryongManifestPin,
			"haeryong_k10_sensitivity": contracts.HaeryongSensitivityPin,
		},
		"producer_binaries": []map[string]string{
			{"tool": "dolgorae", "version": "v0.2.0 (commit 2e5235a3, api v2 / context_refs)", "path": "../.producer-packets/" + e30DolgoraeRel, "sha256": "sha256:" + e30DolgoraeSHA},
			{"tool": "podway", "version": "v0.2.20 (commit d3237774, Store gen 18, session.context)", "path": "../.producer-packets/" + e30PodwayRel, "sha256": "sha256:" + e30PodwaySHA},
			{"tool": "gaori", "version": "CTXRF (commit 1f81b5d9, capabilities:[context_refs])", "path": "../.producer-packets/" + e31GaoriRel, "sha256": "sha256:" + e31GaoriSHA},
			{"tool": "sorage", "version": "EPIC-028 (commit e7be1108, Schema 18, context_refs)", "path": "../.producer-packets/" + e31SorageRel, "sha256": "sha256:" + e31SorageSHA},
			{"tool": "sanho", "version": "v0.2.11 (commit d3dca298, non-dev, observation_reads_hardened)", "path": "../.producer-packets/" + e30SanhoRel, "sha256": "sha256:" + e30SanhoSHA},
			{"tool": "mulgae", "version": "EPIC-022 (commit f7032f49)", "path": "../.producer-packets/" + e30MulgaeRel, "sha256": "sha256:" + e30MulgaeSHA},
			{"tool": "haepari", "version": "v0.1.2 (commit ddea3fcc, EPIC-011)", "path": "../.producer-packets/" + e30HaepariRel, "sha256": "sha256:" + e30HaepariSHA},
			{"tool": "haeryong", "version": "Gate K10 (commit 431e5bab, EPIC-018, features.context_refs)", "path": "../.producer-packets/" + e30HaeryongRel, "sha256": "sha256:" + e30HaeryongSHA},
		},
		"phase1_fixtures": []any{},
	}

	writeJSON := func(name string, v any) {
		raw, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			t.Errorf("marshal %s: %v", name, err)
			return
		}
		if err := os.WriteFile(filepath.Join(evidenceOut, name), append(raw, '\n'), 0o644); err != nil {
			t.Errorf("write %s: %v", name, err)
		}
	}
	writeJSON("pins.json", pinsDoc)
	writeJSON("scenarios.json", scenarios)
	writeJSON("checks.json", checks)

	logLines := []string{
		"E31-T2 Assembled 8-Producer INIT-07 Acceptance Redacted Log",
		"git_head=" + gitHead,
		"gul_candidate_sha256=" + cand.ExecutableSHA256,
		"producers=8/8_live (zero Phase 1 fixtures)",
		"headless=true",
		"physical_handset=unverified",
		"remote_mechanism=simulated_tailnet_loopback_serve_fixture",
	}
	if err := os.WriteFile(filepath.Join(evidenceOut, "redacted-logs.txt"), []byte(strings.Join(logLines, "\n")+"\n"), 0o644); err != nil {
		t.Errorf("write redacted-logs.txt: %v", err)
	}

	// Build aquarium.promoted-evidence/v1 manifest over all emitted payloads (including screenshots).
	type payloadEntry struct {
		MediaType string `json:"media_type"`
		Path      string `json:"path"`
		SHA256    string `json:"sha256"`
	}
	var payloads []payloadEntry
	relPrefix := "evidence/aquarium/E31-T2"
	if rel, err := filepath.Rel(repoRoot, evidenceOut); err == nil && !strings.HasPrefix(rel, "..") {
		relPrefix = filepath.ToSlash(rel)
	}
	addPayload := func(relFile, mediaType string) {
		abs := filepath.Join(evidenceOut, relFile)
		if h, err := sha256File(abs); err == nil {
			payloads = append(payloads, payloadEntry{
				MediaType: mediaType,
				Path:      relPrefix + "/" + filepath.ToSlash(relFile),
				SHA256:    "sha256:" + h,
			})
		}
	}
	addPayload("pins.json", "application/json")
	addPayload("checks.json", "application/json")
	addPayload("scenarios.json", "application/json")
	addPayload("redacted-logs.txt", "text/plain")
	if entries, err := os.ReadDir(filepath.Join(evidenceOut, "screenshots")); err == nil {
		var names []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".png") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			addPayload(filepath.Join("screenshots", name), "image/png")
		}
	}
	manifest := map[string]any{
		"schema":  "aquarium.promoted-evidence/v1",
		"purpose": "epic-acceptance",
		"work_unit": map[string]string{
			"id":   "E31-T2",
			"kind": "task",
		},
		"source": map[string]string{
			"tool": "gul-e31-t2-live-acceptance",
		},
		"target": map[string]string{
			"capture_kind":   "gul-candidate-app-and-8-producer-live-acceptance",
			"git_head":       gitHead,
			"content_sha256": cand.ExecutableSHA256,
		},
		"payloads": payloads,
	}
	writeJSON("manifest.json", manifest)
}
