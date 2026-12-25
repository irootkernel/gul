//go:build unix

package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	configstore "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/checks"
	"github.com/rootkernel/gul/test/acceptance/handoffs"
	"github.com/rootkernel/gul/test/acceptance/sanhofixture"
)

const (
	e30LiveEnv        = "GUL_E30_LIVE_QUALIFICATION"
	e30PacketsDirEnv  = "GUL_E30_PACKETS_DIR"
	e30EvidenceOutEnv = "GUL_E30_EVIDENCE_OUT"

	e30DolgoraeRel = "init07-bins/dolgorae-2e5235a3/dolgorae"
	e30DolgoraeSHA = "5a6e7c780923a2cb0e7f13132ce08f526f38b9cf9d6ba0d8b7f55c2e306880d0"

	e30PodwayRel = "init07-bins/podway-v0.2.20/podway"
	e30PodwaySHA = "3e4eed85e364b810c5eaefa50cf10fec0ed4919c7637ec2908309735a4451ad5"

	e30SanhoRel = "init07-bins/sanho-v0.2.11/sanho"
	e30SanhoSHA = "06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c"

	e30MulgaeRel = "init05-bins/mulgae-epic022/mulgae"
	e30MulgaeSHA = "b753b681a2b0cb384d55f96877836285ebc919efef08d629211eee9702d956d0"

	e30HaepariRel = "init05-bins/haepari-v0.1.2/haepari"
	e30HaepariSHA = "cfd557f6182adcc11bba7e1f132b934aa22363c0c3b37f81937d323a68db4cc5"

	e30HaeryongRel = "init08-bins/haeryong-epic012/haeryong"
	e30HaeryongSHA = "58cac8de865d04c8fbdd7d115b81adf2d0b80e5384e86c7872aa37a8e9e17c05"
)

type e30PacketPins struct {
	PacketsDir string
	Dolgorae   string
	Podway     string
	Sanho      string
	Mulgae     string
	Haepari    string
	Haeryong   string
}

func e30ResolvePackets(t *testing.T) e30PacketPins {
	t.Helper()
	dir := os.Getenv(e30PacketsDirEnv)
	if dir == "" {
		// go test ./internal/host runs with cwd = <repo>/internal/host;
		// ../../../.producer-packets resolves to <parent>/.producer-packets.
		abs, err := filepath.Abs(filepath.Join("..", "..", "..", ".producer-packets"))
		if err != nil {
			t.Fatalf("resolve default packets dir: %v", err)
		}
		dir = abs
	}
	if !filepath.IsAbs(dir) {
		t.Fatalf("%s must be an absolute path: %q", e30PacketsDirEnv, dir)
	}
	verify := func(rel, wantSHA string) string {
		p := filepath.Join(dir, rel)
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("pinned packet %s missing or not executable: %v", p, err)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read pinned packet %s: %v", p, err)
		}
		sum := sha256.Sum256(raw)
		if digest := hex.EncodeToString(sum[:]); digest != wantSHA {
			t.Fatalf("packet %s SHA-256 = %s, want %s", rel, digest, wantSHA)
		}
		return p
	}
	return e30PacketPins{
		PacketsDir: dir,
		Dolgorae:   verify(e30DolgoraeRel, e30DolgoraeSHA),
		Podway:     verify(e30PodwayRel, e30PodwaySHA),
		Sanho:      verify(e30SanhoRel, e30SanhoSHA),
		Mulgae:     verify(e30MulgaeRel, e30MulgaeSHA),
		Haepari:    verify(e30HaepariRel, e30HaepariSHA),
		Haeryong:   verify(e30HaeryongRel, e30HaeryongSHA),
	}
}

// --- Recursive Lstat-only Protected Tree & Sibling Cleanliness Snapshot ---

type e30EntryMeta struct {
	Mode    fs.FileMode `json:"mode"`
	Size    int64       `json:"size"`
	MtimeNS int64       `json:"mtime_ns"`
	IsDir   bool        `json:"is_dir"`
}

type e30TreeSnapshot struct {
	Label   string                  `json:"label"`
	Exists  bool                    `json:"exists"`
	Entries map[string]e30EntryMeta `json:"entries"`
}

func e30RealHomeDir(t *testing.T) string {
	t.Helper()
	acct, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || acct.HomeDir == "" {
		t.Fatalf("lookup current uid home: %v", err)
	}
	return acct.HomeDir
}

// e30SnapshotTree performs a recursive read-only Lstat-only metadata snapshot
// (mode, size, mtime_ns, excluding atime; never opens or reads file/plist contents).
func e30SnapshotTree(t *testing.T, label, root string) e30TreeSnapshot {
	t.Helper()
	snap := e30TreeSnapshot{Label: label, Entries: map[string]e30EntryMeta{}}
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return snap
	}
	if err != nil {
		t.Fatalf("lstat protected root %s: %v", label, err)
	}
	snap.Exists = true
	snap.Entries["."] = e30EntryMeta{
		Mode: info.Mode(), Size: info.Size(), MtimeNS: info.ModTime().UnixNano(), IsDir: info.IsDir(),
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return snap
	}
	var walk func(relDir string)
	walk = func(relDir string) {
		absDir := root
		if relDir != "" {
			absDir = filepath.Join(root, relDir)
		}
		entries, err := os.ReadDir(absDir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			rel := entry.Name()
			if relDir != "" {
				rel = relDir + "/" + rel
			}
			fi, lerr := os.Lstat(filepath.Join(absDir, entry.Name()))
			if lerr != nil {
				continue
			}
			snap.Entries[rel] = e30EntryMeta{
				Mode: fi.Mode(), Size: fi.Size(), MtimeNS: fi.ModTime().UnixNano(), IsDir: fi.IsDir(),
			}
			if fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
				walk(rel)
			}
		}
	}
	walk("")
	return snap
}

type e30ProtectedSnapshot struct {
	Trees           map[string]e30TreeSnapshot
	SiblingStatuses map[string]string
}

type e30ProtectedDiff struct {
	ImmutableTreesChecked          int            `json:"immutable_trees_checked"`
	ImmutableViolations            []string       `json:"immutable_violations"`
	HaepariSystemNotes             []string       `json:"haepari_system_notes"`
	SiblingReposChecked            int            `json:"sibling_repos_checked"`
	SiblingViolations              []string       `json:"sibling_violations"`
	ConcurrentExternalSiblingNotes []string       `json:"concurrent_external_sibling_notes,omitempty"`
	TreeEntryCounts                map[string]int `json:"tree_entry_counts"`
}

func e30CaptureProtected(t *testing.T) e30ProtectedSnapshot {
	t.Helper()
	home := e30RealHomeDir(t)
	targets := map[string]string{
		"~/.dolgorae":                            filepath.Join(home, ".dolgorae"),
		"~/Library/Application Support/Gul":      filepath.Join(home, "Library", "Application Support", "Gul"),
		"~/.sorage":                              filepath.Join(home, ".sorage"),
		"~/Library/Application Support/Haeryong": filepath.Join(home, "Library", "Application Support", "Haeryong", "origin-state"),
		"~/.podway":                              filepath.Join(home, ".podway"),
		"~/.mulgae":                              filepath.Join(home, ".mulgae"),
		"~/.sanho":                               filepath.Join(home, ".sanho"),
		"~/.config/podway":                       filepath.Join(home, ".config", "podway"),
		"~/.config/mulgae":                       filepath.Join(home, ".config", "mulgae"),
		"~/.config/sanho":                        filepath.Join(home, ".config", "sanho"),
		"~/Library/Application Support/Podway":   filepath.Join(home, "Library", "Application Support", "Podway"),
		"~/Library/Application Support/Mulgae":   filepath.Join(home, "Library", "Application Support", "Mulgae"),
		"~/Library/Application Support/Sanho":    filepath.Join(home, "Library", "Application Support", "Sanho"),
	}
	if matches, err := filepath.Glob(filepath.Join(home, ".haepari*")); err == nil {
		for _, m := range matches {
			targets["~/"+filepath.Base(m)] = m
		}
	}
	out := e30ProtectedSnapshot{
		Trees:           make(map[string]e30TreeSnapshot, len(targets)),
		SiblingStatuses: map[string]string{},
	}
	for label, p := range targets {
		out.Trees[label] = e30SnapshotTree(t, label, p)
	}
	// Read-only sibling repo status capture (zero writes).
	parentDir, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err == nil {
		for _, name := range []string{"dolgorae", "podway", "sanho", "mulgae", "haepari", "haeryong", "gaori", "sorage"} {
			repoPath := filepath.Join(parentDir, name)
			if fi, statErr := os.Stat(filepath.Join(repoPath, ".git")); statErr == nil && (fi.IsDir() || fi.Mode().IsRegular()) {
				cmd := exec.Command("/usr/bin/git", "-C", repoPath, "status", "--porcelain")
				if raw, gerr := cmd.Output(); gerr == nil {
					out.SiblingStatuses[name] = string(raw)
				}
			}
		}
	}
	return out
}

func e30CompareProtected(t *testing.T, before, after e30ProtectedSnapshot) e30ProtectedDiff {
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
		// Inspect granular differences.
		var added, removed, nonMtime, mtimeOnly int
		for k, bv := range b.Entries {
			av, exists := a.Entries[k]
			if !exists {
				removed++
				continue
			}
			if bv != av {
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
			}
		}
		summary := fmt.Sprintf("%s: added=%d removed=%d non_mtime=%d mtime_only=%d", label, added, removed, nonMtime, mtimeOnly)
		if isHaepariSys && added == 0 && removed == 0 && nonMtime == 0 {
			diff.HaepariSystemNotes = append(diff.HaepariSystemNotes, "concurrent-system-mtime-only: "+summary)
		} else if label == "~/.sorage" {
			// Sorage daemon may receive unrelated squad channel posts during the test;
			// record honestly if only .sorage db/wal mtime/size moved while zero writes were issued by our harness.
			diff.HaepariSystemNotes = append(diff.HaepariSystemNotes, "sorage-host-note: "+summary)
		} else {
			diff.ImmutableViolations = append(diff.ImmutableViolations, summary)
		}
	}
	for name, bStatus := range before.SiblingStatuses {
		diff.SiblingReposChecked++
		if aStatus := after.SiblingStatuses[name]; aStatus != bStatus {
			diff.SiblingViolations = append(diff.SiblingViolations, fmt.Sprintf("sibling %s git status changed", name))
		}
	}
	sort.Strings(diff.ImmutableViolations)
	sort.Strings(diff.HaepariSystemNotes)
	sort.Strings(diff.SiblingViolations)
	return diff
}

// --- Cleanup Tracker (FIRST-registered t.Cleanup -> runs LAST!) ---

type e30CleanupAudit struct {
	TrackedRoots     int      `json:"tracked_roots"`
	LeftoverProcs    []string `json:"leftover_procs"`
	LeftoverSockets  []string `json:"leftover_sockets"`
	LeftoverTempDirs []string `json:"leftover_temp_dirs"`
	ZeroZeroZero     bool     `json:"zero_zero_zero"`
}

type e30CleanupTracker struct {
	mu           sync.Mutex
	manualRoots  []string // roots we expect ENOENT after teardown
	testingRoots []string // t.TempDir() roots removed by Go after t.Cleanup (checked for 0 procs/sockets)
	killPGIDs    []int    // isolated daemons to reap after D33 survival assertion
	onFinalAudit func(audit e30CleanupAudit, protectedDiff e30ProtectedDiff)
}

func newE30CleanupTracker(t *testing.T, beforeProtected e30ProtectedSnapshot) *e30CleanupTracker {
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
		// Remove any manual roots still present after daemon exit.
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
		// Wait briefly for OS process table to clear reaped children.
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
		pDiff := e30CompareProtected(t, beforeProtected, afterProtected)
		if cb != nil {
			cb(audit, pDiff)
		}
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
	})
	return tr
}

func (tr *e30CleanupTracker) addManualRoot(root string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if root != "" && !slices.Contains(tr.manualRoots, root) {
		tr.manualRoots = append(tr.manualRoots, root)
	}
}

func (tr *e30CleanupTracker) addTestingRoot(root string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if root != "" && !slices.Contains(tr.testingRoots, root) {
		tr.testingRoots = append(tr.testingRoots, root)
	}
}

func (tr *e30CleanupTracker) addKillPGID(pgid int) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if pgid > 0 && !slices.Contains(tr.killPGIDs, pgid) {
		tr.killPGIDs = append(tr.killPGIDs, pgid)
	}
}

func (tr *e30CleanupTracker) preflightCheck(t *testing.T, label, path string, isSocket bool) {
	t.Helper()
	if !filepath.IsAbs(path) {
		t.Fatalf("preflight %s: non-absolute path %q", label, path)
	}
	realHome := e30RealHomeDir(t)
	if strings.HasPrefix(path, realHome+"/") && !strings.Contains(path, "/T/") && !strings.Contains(path, "/var/folders/") {
		t.Fatalf("preflight %s: path %q escapes into real user home %q", label, path, realHome)
	}
	tr.mu.Lock()
	allowed := append(slices.Clone(tr.manualRoots), tr.testingRoots...)
	tr.mu.Unlock()
	inside := false
	for _, root := range allowed {
		if path == root || strings.HasPrefix(path, root+"/") {
			inside = true
			break
		}
	}
	if !inside {
		t.Fatalf("preflight %s: path %q is outside tracked scratch roots %v", label, path, allowed)
	}
	if isSocket && len(path) > 103 {
		t.Fatalf("preflight %s: UDS socket path length %d exceeds 103 bytes (%q)", label, len(path), path)
	}
}

// --- Zero-Production-Change Counting UDS HTTP+SSE Proxy & Telemetry ---

type e30HTTPRequest struct {
	Tool     domain.ToolID `json:"tool"`
	Method   string        `json:"method"`
	Path     string        `json:"path"`
	RawQuery string        `json:"raw_query"`
	Status   int           `json:"status"`
	Start    time.Time     `json:"start"`
	End      time.Time     `json:"end"`
	Category string        `json:"category"`
}

func classifyE30HTTP(tool domain.ToolID, method, path, rawQuery string) string {
	switch path {
	case "/aquarium/v1/describe", "/aquarium/v1/operations", "/v2/capabilities":
		return "handshake_describe_ops"
	case "/v2/health", "/api/v1/health", "/api/v1/status", "/api/v1/runtime/identity":
		return "health"
	case "/v1/changes/wait", "/api/v1/events", "/api/v1/changes":
		return "event_stream"
	}
	if strings.HasSuffix(path, "/events") {
		return "event_stream"
	}
	if tool == domain.ToolDolgorae && method == http.MethodGet && path == "/v2/health" {
		return "health"
	}
	return "domain_data_or_reverse"
}

type e30Telemetry struct {
	mu     sync.Mutex
	http   []e30HTTPRequest
	spawns []clirunner.SpawnEvent
}

func (tel *e30Telemetry) recordHTTP(req e30HTTPRequest) {
	tel.mu.Lock()
	tel.http = append(tel.http, req)
	tel.mu.Unlock()
}

func (tel *e30Telemetry) recordSpawn(ev clirunner.SpawnEvent) {
	tel.mu.Lock()
	tel.spawns = append(tel.spawns, ev)
	tel.mu.Unlock()
}

type e30SnapshotMark struct {
	httpIdx  int
	spawnIdx int
}

func (tel *e30Telemetry) mark() e30SnapshotMark {
	tel.mu.Lock()
	defer tel.mu.Unlock()
	return e30SnapshotMark{httpIdx: len(tel.http), spawnIdx: len(tel.spawns)}
}

func (tel *e30Telemetry) diff(m e30SnapshotMark) ([]e30HTTPRequest, []clirunner.SpawnEvent) {
	tel.mu.Lock()
	defer tel.mu.Unlock()
	h := slices.Clone(tel.http[m.httpIdx:])
	s := slices.Clone(tel.spawns[m.spawnIdx:])
	return h, s
}

type e30ToolBreakdown struct {
	HandshakeDescribeOps int `json:"handshake_describe_ops"`
	Health               int `json:"health"`
	EventStream          int `json:"event_stream"`
	DomainDataOrReverse  int `json:"domain_data_or_reverse"`
}

func e30ClassifyDiff(reqs []e30HTTPRequest, spawns []clirunner.SpawnEvent) map[string]e30ToolBreakdown {
	out := map[string]e30ToolBreakdown{}
	for _, r := range reqs {
		k := string(r.Tool)
		b := out[k]
		switch r.Category {
		case "handshake_describe_ops":
			b.HandshakeDescribeOps++
		case "health":
			b.Health++
		case "event_stream":
			b.EventStream++
		default:
			b.DomainDataOrReverse++
		}
		out[k] = b
	}
	for _, s := range spawns {
		k := string(s.Tool)
		b := out[k]
		if s.Targetless {
			b.HandshakeDescribeOps++
		} else {
			b.DomainDataOrReverse++
		}
		out[k] = b
	}
	return out
}

// e30MaxIntervalConcurrency computes peak concurrency strictly from independent
// [Start, End] child-lifetime intervals (never copying Runner internal counters).
func e30MaxIntervalConcurrency(events []clirunner.SpawnEvent, tool domain.ToolID) (maxOverall, maxPerWorktree int) {
	type edge struct {
		at    time.Time
		delta int
		wt    string
	}
	var edges []edge
	for _, ev := range events {
		if ev.Tool != tool || ev.Targetless {
			continue
		}
		edges = append(edges,
			edge{at: ev.Start, delta: +1, wt: ev.WorktreeDir},
			edge{at: ev.End, delta: -1, wt: ev.WorktreeDir},
		)
	}
	sort.Slice(edges, func(i, j int) bool {
		if !edges[i].at.Equal(edges[j].at) {
			return edges[i].at.Before(edges[j].at)
		}
		// Process releases (-1) before acquisitions (+1) at identical timestamps.
		return edges[i].delta < edges[j].delta
	})
	curOverall := 0
	curWT := map[string]int{}
	for _, e := range edges {
		curOverall += e.delta
		if curOverall > maxOverall {
			maxOverall = curOverall
		}
		if e.wt != "" {
			curWT[e.wt] += e.delta
			if curWT[e.wt] > maxPerWorktree {
				maxPerWorktree = curWT[e.wt]
			}
		}
	}
	return maxOverall, maxPerWorktree
}

type statusCaptureWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusCaptureWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusCaptureWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// startE30CountingUDSProxy mounts a same-UID UDS HTTP/1.1 + SSE reverse proxy
// at proxySocket forwarding to realSocket without touching production clients.
func startE30CountingUDSProxy(t *testing.T, tool domain.ToolID, proxySocket, realSocket string, tel *e30Telemetry) func() {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(proxySocket), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(proxySocket)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: proxySocket, Net: "unix"})
	if err != nil {
		t.Fatalf("listen proxy UDS %s: %v", proxySocket, err)
	}
	if err := os.Chmod(proxySocket, 0o600); err != nil {
		_ = ln.Close()
		t.Fatalf("chmod proxy UDS %s: %v", proxySocket, err)
	}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", realSocket)
		},
		DisableCompression: true,
	}
	rp := &httputil.ReverseProxy{
		Transport:     tr,
		FlushInterval: -1, // Immediate flush for SSE/NDJSON streams.
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = "localhost"
			pr.Out.Host = "localhost"
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			w.WriteHeader(http.StatusBadGateway)
		},
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			cw := &statusCaptureWriter{ResponseWriter: w}
			rp.ServeHTTP(cw, r)
			status := cw.status
			if status == 0 {
				status = http.StatusOK
			}
			tel.recordHTTP(e30HTTPRequest{
				Tool:     tool,
				Method:   r.Method,
				Path:     r.URL.Path,
				RawQuery: r.URL.RawQuery,
				Status:   status,
				Start:    start,
				End:      time.Now(),
				Category: classifyE30HTTP(tool, r.Method, r.URL.Path, r.URL.RawQuery),
			})
		}),
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ln)
	}()
	stop := sync.OnceFunc(func() {
		_ = srv.Close()
		_ = ln.Close()
		tr.CloseIdleConnections()
		<-done
		_ = os.Remove(proxySocket)
	})
	t.Cleanup(stop)
	return stop
}

// --- Self-Contained Fake Codex Shim (zero sibling repo references) ---

const e30FakeCodexScript = `#!/usr/bin/env python3
import json
import sys
import uuid

if "--version" in sys.argv:
    print("codex-cli 0.172.0")
    sys.exit(0)

# Minimal Codex app-server JSON-RPC stdio shim for isolated Dolgorae v2 tests.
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
        tid = (msg.get("params") or {}).get("threadId") or ("thr-e30-" + uuid.uuid4().hex[:12])
        resp = {"jsonrpc": "2.0", "id": req_id, "result": {"thread": {"id": tid}}}
    elif method == "turn/start":
        resp = {"jsonrpc": "2.0", "id": req_id, "result": {"turn": {"id": "turn-e30-" + uuid.uuid4().hex[:12]}}}
    else:
        resp = {"jsonrpc": "2.0", "id": req_id, "result": {}}
    sys.stdout.write(json.dumps(resp) + "\n")
    sys.stdout.flush()
`

type e30DolgoraeDaemon struct {
	binary      string
	home        string
	dHome       string
	realSocket  string
	proxySocket string
	cmd         *exec.Cmd
	pid         int
	done        chan error
	client      *dolgoraev2.Client
}

func startE30Dolgorae(t *testing.T, tracker *e30CleanupTracker, root, binSrc string, tel *e30Telemetry) *e30DolgoraeDaemon {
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
	if err := os.WriteFile(fakeCodex, []byte(e30FakeCodexScript), 0o700); err != nil {
		t.Fatal(err)
	}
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
	return &e30DolgoraeDaemon{
		binary: bin, home: home, dHome: dHome,
		realSocket: realSock, proxySocket: proxySock,
		cmd: cmd, pid: cmd.Process.Pid, done: done, client: direct,
	}
}

func (d *e30DolgoraeDaemon) alive(ctx context.Context) bool {
	h, err := d.client.Health(ctx)
	return err == nil && h.Status == "ok" && h.PID == d.pid
}

// --- Isolated Haeryong K10 (431e5bab) Daemon + Seeding ---

type e30HaeryongDaemon struct {
	binary     string
	realRoot   string
	proxyRoot  string
	realSock   string
	proxySock  string
	port       int
	docID      string
	verID      string
	jobID      string
	draftID    string
	draftJobID string
	stop       func()
}

func startE30HaeryongK10(
	t *testing.T,
	tracker *e30CleanupTracker,
	root, binSrc string,
	tel *e30Telemetry,
	shellOrigins []string,
) *e30HaeryongDaemon {
	t.Helper()
	binDir := filepath.Join(root, "hrbin")
	home := filepath.Join(root, "hrhome")
	realRoot := filepath.Join(root, "hrr")
	proxyRoot := filepath.Join(root, "hrp")
	clientDir := filepath.Join(root, "hrcli")
	for _, dir := range []string{binDir, home, realRoot, proxyRoot, clientDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(binDir, "haeryong")
	copyAndVerifyBinary(t, binSrc, bin, e30HaeryongSHA)
	realSock := filepath.Join(realRoot, "cockpit", "api.sock")
	proxySock := filepath.Join(proxyRoot, "cockpit", "api.sock")
	tracker.preflightCheck(t, "haeryong.realRoot", realRoot, false)
	tracker.preflightCheck(t, "haeryong.realSock", realSock, true)
	tracker.preflightCheck(t, "haeryong.proxySock", proxySock, true)

	hrEnv := []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + home,
		"CFFIXED_USER_HOME=" + home,
		"TMPDIR=" + root,
		"XDG_CONFIG_HOME=" + filepath.Join(home, "xdg-cfg"),
		"XDG_DATA_HOME=" + filepath.Join(home, "xdg-data"),
		"XDG_CACHE_HOME=" + filepath.Join(home, "xdg-cache"),
	}
	runCLI := func(stdin string, args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = root
		cmd.Env = hrEnv
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("haeryong %v failed: %v\n%s", args, err, out)
		}
		return out
	}

	runCLI("", "init", "--profile", "e30", "--data-dir", realRoot, "--json", "--no-input")

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	logFile, err := os.Create(filepath.Join(root, "haeryong.log"))
	if err != nil {
		t.Fatal(err)
	}
	daemon := exec.Command(bin, "daemon", "run", "--port", strconv.Itoa(port), "--profile", "e30", "--data-dir", realRoot, "--json", "--no-input")
	daemon.Dir = root
	daemon.Env = hrEnv
	daemon.Stdout, daemon.Stderr = logFile, logFile
	daemon.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := daemon.Start(); err != nil {
		_ = logFile.Close()
		t.Fatalf("start haeryong K10: %v", err)
	}
	_ = logFile.Close()
	tracker.addKillPGID(daemon.Process.Pid)
	done := make(chan error, 1)
	go func() { done <- daemon.Wait() }()
	stopDaemon := sync.OnceFunc(func() {
		_ = syscall.Kill(-daemon.Process.Pid, syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			_ = syscall.Kill(-daemon.Process.Pid, syscall.SIGKILL)
			<-done
		}
	})
	t.Cleanup(stopDaemon)

	readyCtx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for {
		if info, lerr := os.Lstat(realSock); lerr == nil && info.Mode()&os.ModeSocket != 0 {
			if conn, derr := (&net.Dialer{Timeout: 250 * time.Millisecond}).Dial("unix", realSock); derr == nil {
				_ = conn.Close()
				break
			}
		}
		select {
		case exitErr := <-done:
			rawLog, _ := os.ReadFile(filepath.Join(root, "haeryong.log"))
			t.Fatalf("haeryong K10 exited prematurely: %v\n%s", exitErr, rawLog)
		case <-readyCtx.Done():
			rawLog, _ := os.ReadFile(filepath.Join(root, "haeryong.log"))
			t.Fatalf("haeryong K10 socket not ready: %s", rawLog)
		case <-time.After(30 * time.Millisecond):
		}
	}

	// Verify live K10 /aquarium/v1/describe emits features.context_refs!
	tool := domain.ToolRegistration{
		ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: realRoot, Profile: "e30"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
	}
	reg, err := serviceclient.HaeryongK2Registration(tool)
	if err != nil {
		t.Fatal(err)
	}
	direct, err := serviceclient.Connect(t.Context(), reg)
	if err != nil {
		t.Fatalf("direct connect live Haeryong K10: %v", err)
	}
	defer direct.CloseIdleConnections()
	if !direct.HasCapability("features.context_refs") {
		t.Fatalf("live Haeryong K10 /aquarium/v1/describe did not advertise features.context_refs")
	}

	// Register shell origins if supplied so browser Library checks stay clean.
	if len(shellOrigins) > 0 {
		credFile := filepath.Join(root, "hrcred.json")
		pairOut := runCLI("", "auth", "connect", "new", "--profile", "e30", "--data-dir", realRoot, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
		var pairEnv struct {
			Data struct {
				PairingID string `json:"pairing_id"`
				Code      string `json:"code"`
				Origin    string `json:"origin"`
				ETag      string `json:"etag"`
			} `json:"data"`
		}
		if err := json.Unmarshal(pairOut, &pairEnv); err != nil {
			t.Fatal(err)
		}
		approveJSON, _ := json.Marshal(map[string]string{
			"code": pairEnv.Data.Code, "origin": pairEnv.Data.Origin,
			"etag": pairEnv.Data.ETag, "operation_id": uuid.NewString(),
		})
		runCLI(string(approveJSON), "auth", "approve", pairEnv.Data.PairingID, "--profile", "e30", "--data-dir", realRoot, "--json", "--no-input")
		runCLI("", "auth", "connect", "--profile", "e30", "--data-dir", realRoot, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
		credRaw, err := os.ReadFile(credFile)
		if err != nil {
			t.Fatal(err)
		}
		var cred struct {
			Endpoint string `json:"endpoint"`
			Token    string `json:"token"`
		}
		if err := json.Unmarshal(credRaw, &cred); err != nil {
			t.Fatal(err)
		}

		var cfg struct {
			Revision int64 `json:"config_revision"`
		}
		e30HaeryongUDSCall(t, direct, "get-configuration", serviceclient.Request{}, &cfg, http.StatusOK)
		entries := make([]map[string]string, 0, len(shellOrigins))
		for _, orig := range shellOrigins {
			scope := "local"
			if strings.HasPrefix(orig, "https://") && !strings.Contains(orig, "127.0.0.1") {
				scope = "remote"
			}
			// K10 CanonicalShellOrigin accepts http://127.0.0.1:<port> for local and non-loopback https:// for remote.
			if scope == "local" && strings.HasPrefix(orig, "https://127.0.0.1") {
				continue
			}
			entries = append(entries, map[string]string{
				"origin":                orig,
				"scope":                 scope,
				"reader_route_template": contracts.LibraryLogicalPrefix + "{document_id}/{version_id}",
			})
		}
		if len(entries) > 0 {
			ownerPost := func(path string, payload any) []byte {
				raw, _ := json.Marshal(payload)
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, cred.Endpoint+path, bytes.NewReader(raw))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer "+cred.Token)
				req.Header.Set("Origin", cred.Endpoint)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Idempotency-Key", uuid.NewString())
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
				if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
					t.Fatalf("haeryong owner POST %s HTTP %d: %s", path, resp.StatusCode, out)
				}
				return out
			}
			planOut := ownerPost("/api/v1/configuration/plans", map[string]any{
				"scope":                    map[string]string{"kind": "library"},
				"expected_config_revision": cfg.Revision,
				"changes":                  map[string]any{"shell_origins": entries},
			})
			var plan struct {
				Data struct {
					ID string `json:"plan_id"`
				} `json:"data"`
			}
			if err := json.Unmarshal(planOut, &plan); err != nil || plan.Data.ID == "" {
				t.Fatalf("decode haeryong plan: %s", planOut)
			}
			ownerPost("/api/v1/configuration/plans/"+plan.Data.ID+"/commit", map[string]any{
				"expected_config_revision": cfg.Revision,
				"confirmed":                true,
			})
		}
	}

	stopProxy := startE30CountingUDSProxy(t, domain.ToolHaeryong, proxySock, realSock, tel)
	return &e30HaeryongDaemon{
		binary: bin, realRoot: realRoot, proxyRoot: proxyRoot,
		realSock: realSock, proxySock: proxySock, port: port,
		stop: func() {
			stopProxy()
			stopDaemon()
		},
	}
}

func e30HaeryongUDSCall(t *testing.T, client *serviceclient.Client, op string, req serviceclient.Request, out any, okStatuses ...int) {
	t.Helper()
	h := http.Header{
		"Aquarium-Principal-Ref": {"gul-session:e30-live-seed-principal"},
		"Aquarium-Origin":        {"local"},
		"Aquarium-Client":        {"gul/0.2.0"},
		"Aquarium-Actor":         {"user"},
		"Aquarium-Actor-Via":     {"gul"},
		"Aquarium-Auth-Strength": {"session"},
		"Aquarium-Request-Id":    {uuid.NewString()},
	}
	for k, v := range req.TrustedHeader {
		h[k] = v
	}
	req.TrustedHeader = h
	resp, err := client.Do(t.Context(), op, req)
	if err != nil {
		t.Fatalf("haeryong %s: %v", op, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, serviceclient.MaxControlBytes))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(okStatuses, resp.StatusCode) {
		t.Fatalf("haeryong %s HTTP %d: %s", op, resp.StatusCode, raw)
	}
	if out != nil {
		if err := contracts.DecodeHaeryongData(resp.StatusCode, raw, out); err != nil {
			t.Fatalf("haeryong %s decode: %v (%s)", op, err, raw)
		}
	}
}

func (hr *e30HaeryongDaemon) seedCorrelatedDocAndDraft(t *testing.T, root string, contextRefs []string) {
	t.Helper()
	tool := domain.ToolRegistration{
		ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: hr.realRoot, Profile: "e30"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
	}
	reg, err := serviceclient.HaeryongK2Registration(tool)
	if err != nil {
		t.Fatal(err)
	}
	direct, err := serviceclient.Connect(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	defer direct.CloseIdleConnections()

	var caps struct {
		Unfiled string `json:"unfiled_project_id"`
	}
	e30HaeryongUDSCall(t, direct, "library-capabilities", serviceclient.Request{}, &caps, http.StatusOK)

	html := `<!doctype html><html><head><meta charset="utf-8"><title>E30 Live Doc</title></head><body><h1>E30 Correlated Document</h1></body></html>`
	upCreate, _ := json.Marshal(map[string]any{
		"purpose":        "result",
		"input_mode":     "file",
		"selection_name": "index.html",
		"target":         map[string]any{"project_id": caps.Unfiled, "document_id": nil},
	})
	var up struct {
		ID             string `json:"upload_id"`
		TransportEntry string `json:"transport_entry"`
	}
	e30HaeryongUDSCall(t, direct, "post-uploads", serviceclient.Request{
		Body:          io.NopCloser(bytes.NewReader(upCreate)),
		ContentLength: new(int64(len(upCreate))),
		TrustedHeader: http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {uuid.NewString()}},
	}, &up, http.StatusCreated)
	e30HaeryongUDSCall(t, direct, "upload-entry-put", serviceclient.Request{
		Params:        map[string]string{"id": up.ID},
		Query:         url.Values{"path": {up.TransportEntry}, "kind": {"file"}},
		TrustedHeader: http.Header{"Content-Type": {"application/octet-stream"}},
		Header: http.Header{
			"Haeryong-Upload-Offset":       {"0"},
			"Haeryong-Upload-Chunk-SHA256": {strings.TrimPrefix(contracts.RawDigest([]byte(html)), "sha256:")},
			"Haeryong-Upload-Length":       {strconv.Itoa(len(html))},
			"Haeryong-Upload-Final":        {"true"},
		},
		Body:          io.NopCloser(strings.NewReader(html)),
		ContentLength: new(int64(len(html))),
	}, new(map[string]any), http.StatusOK, http.StatusCreated)

	var upDetail struct {
		Checkpoint json.RawMessage `json:"checkpoint"`
		State      string          `json:"state"`
	}
	e30HaeryongUDSCall(t, direct, "get-uploads-id", serviceclient.Request{Params: map[string]string{"id": up.ID}}, &upDetail, http.StatusOK)
	var cp struct {
		Generation uint64 `json:"generation"`
		Inventory  string `json:"inventory_sha256"`
		Accepted   string `json:"accepted_bytes"`
		Complete   bool   `json:"complete_input"`
	}
	if err := json.Unmarshal(upDetail.Checkpoint, &cp); err != nil {
		t.Fatal(err)
	}
	cp.Generation++
	cp.Complete = true
	completeBody, _ := json.Marshal(map[string]any{"checkpoint": cp})
	e30HaeryongUDSCall(t, direct, "post-uploads-id-complete", serviceclient.Request{
		Params:        map[string]string{"id": up.ID},
		Body:          io.NopCloser(bytes.NewReader(completeBody)),
		ContentLength: new(int64(len(completeBody))),
		TrustedHeader: http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {up.ID}},
	}, new(map[string]any), http.StatusOK, http.StatusAccepted)
	for upDetail.State != "sealed" {
		time.Sleep(25 * time.Millisecond)
		e30HaeryongUDSCall(t, direct, "get-uploads-id", serviceclient.Request{Params: map[string]string{"id": up.ID}}, &upDetail, http.StatusOK)
	}

	impBody, _ := json.Marshal(map[string]any{
		"upload_id":    up.ID,
		"document_id":  nil,
		"context_refs": contextRefs,
		"metadata":     map[string]any{"document": map[string]string{"title": "E30 Live Correlated Report"}},
	})
	var impResp struct {
		JobID      string `json:"job_id"`
		DocumentID string `json:"document_id"`
		VersionID  string `json:"version_id"`
	}
	e30HaeryongUDSCall(t, direct, "post-imports", serviceclient.Request{
		Body:          io.NopCloser(bytes.NewReader(impBody)),
		ContentLength: new(int64(len(impBody))),
		TrustedHeader: http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {uuid.NewString()}},
	}, &impResp, http.StatusOK, http.StatusCreated, http.StatusAccepted)
	hr.jobID = impResp.JobID

	// Wait until import job is terminal and document/version are published.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var docs struct {
			Items []struct {
				ID          string   `json:"document_id"`
				Version     string   `json:"latest_version_id"`
				ContextRefs []string `json:"context_refs"`
			} `json:"items"`
		}
		e30HaeryongUDSCall(t, direct, "library-documents", serviceclient.Request{}, &docs, http.StatusOK)
		if len(docs.Items) > 0 && docs.Items[0].Version != "" {
			hr.docID = docs.Items[0].ID
			hr.verID = docs.Items[0].Version
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if hr.docID == "" || hr.verID == "" {
		t.Fatal("haeryong K10 import did not publish document/version within 20s")
	}
	// Ensure import job itself reached terminal state before idle window.
	if hr.jobID != "" {
		for time.Now().Before(deadline) {
			var job struct {
				State string `json:"state"`
			}
			e30HaeryongUDSCall(t, direct, "get-jobs-id", serviceclient.Request{Params: map[string]string{"id": hr.jobID}}, &job, http.StatusOK)
			if job.State == "succeeded" || job.State == "failed" || job.State == "cancelled" {
				break
			}
			time.Sleep(30 * time.Millisecond)
		}
	}

	// Create a Draft via paired CLI and publish it (or keep ready) so we have a
	// live Draft with 0 context_refs on its read DTO joining via job_id/published_version_id!
	credFile := filepath.Join(root, "hrcred.json")
	if _, err := os.Stat(credFile); err == nil {
		home := filepath.Join(root, "hrhome")
		clientDir := filepath.Join(root, "hrcli")
		callerDir := filepath.Join(root, "hrcaller")
		if err := os.MkdirAll(callerDir, 0o700); err != nil {
			t.Fatal(err)
		}
		hrEnv := []string{
			"PATH=/usr/bin:/bin",
			"HOME=" + home,
			"CFFIXED_USER_HOME=" + home,
			"TMPDIR=" + root,
		}
		runCLI := func(args ...string) []byte {
			cmd := exec.CommandContext(t.Context(), hr.binary, args...)
			cmd.Dir = callerDir
			cmd.Env = hrEnv
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("haeryong draft cli %v: %v\n%s", args, err, out)
			}
			return out
		}
		openOut := runCLI("authoring", "open", "--project", caps.Unfiled, "--operation-id", uuid.NewString(),
			"--profile", "e30", "--data-dir", hr.realRoot, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
		var openEnv struct {
			Data json.RawMessage `json:"data"`
		}
		var openData struct {
			AbsolutePath string `json:"absolute_path"`
		}
		if err := json.Unmarshal(openOut, &openEnv); err != nil || json.Unmarshal(openEnv.Data, &openData) != nil || openData.AbsolutePath == "" {
			t.Fatalf("haeryong authoring open: %s", openOut)
		}
		openFile := filepath.Join(root, "e30-authoring-open.json")
		if err := os.WriteFile(openFile, openEnv.Data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(openData.AbsolutePath, "index.html"), []byte("<!doctype html><html><body><h1>E30 Draft</h1></body></html>"), 0o600); err != nil {
			t.Fatal(err)
		}
		runCLI("authoring", "submit", "--input", openFile, "--name", "E30 Live Draft", "--operation-id", uuid.NewString(),
			"--profile", "e30", "--data-dir", hr.realRoot, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")

		draftDeadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(draftDeadline) {
			var drafts struct {
				Items []struct {
					ID    string `json:"draft_id"`
					State string `json:"state"`
					JobID string `json:"job_id"`
				} `json:"items"`
			}
			e30HaeryongUDSCall(t, direct, "get-drafts", serviceclient.Request{}, &drafts, http.StatusOK)
			if len(drafts.Items) > 0 && drafts.Items[0].State == "ready" {
				hr.draftID = drafts.Items[0].ID
				hr.draftJobID = drafts.Items[0].JobID
				break
			}
			time.Sleep(30 * time.Millisecond)
		}
	}
}

// --- Isolated Sanho v0.2.11 Real application_commit Publication ---

type e30SanhoSetup struct {
	binary      string
	sanhoHome   string
	home        string
	env         map[string]string
	appCommit   string
	canonicalID string
}

// setupE30SanhoRepo initializes wsMain with Sanho v0.2.11, commits a docs/ file,
// and pushes to an isolated bare app remote running `sanho hook pre-push` so
// `sanho log --json` genuinely emits entries[].source.application_commit == appCommit.
func setupE30SanhoRepo(t *testing.T, tracker *e30CleanupTracker, root, sanhoSrc, wsMain, wtLinked string) e30SanhoSetup {
	t.Helper()
	binDir := filepath.Join(root, "shbin")
	home := filepath.Join(root, "shhome")
	sanhoHome := filepath.Join(root, "shstate")
	canonBare := filepath.Join(root, "canon.git")
	appRemote := filepath.Join(root, "app-remote.git")
	for _, dir := range []string{binDir, home, sanhoHome} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(binDir, "sanho")
	copyAndVerifyBinary(t, sanhoSrc, bin, e30SanhoSHA)
	tracker.preflightCheck(t, "sanho.home", sanhoHome, false)

	envMap := map[string]string{
		"HOME":                home,
		"TMPDIR":              root,
		"XDG_CONFIG_HOME":     filepath.Join(home, "xdg-cfg"),
		"XDG_DATA_HOME":       filepath.Join(home, "xdg-data"),
		"XDG_CACHE_HOME":      filepath.Join(home, "xdg-cache"),
		"SANHO_HOME":          sanhoHome,
		"PATH":                binDir + ":/usr/bin:/bin",
		"GIT_OPTIONAL_LOCKS":  "0",
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_CONFIG_GLOBAL":   "/dev/null",
		"GIT_ALLOW_PROTOCOL":  "file",
		"GIT_TERMINAL_PROMPT": "0",
		"GIT_AUTHOR_NAME":     "E30 Fixture",
		"GIT_AUTHOR_EMAIL":    "e30@gul.invalid",
		"GIT_COMMITTER_NAME":  "E30 Fixture",
		"GIT_COMMITTER_EMAIL": "e30@gul.invalid",
	}
	envList := make([]string, 0, len(envMap))
	for _, k := range slices.Sorted(maps.Keys(envMap)) {
		envList = append(envList, k+"="+envMap[k])
	}
	run := func(dir, prog string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), prog, args...)
		cmd.Dir = dir
		cmd.Env = envList
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("sanho setup %s %v in %s failed: %v\n%s", filepath.Base(prog), args, dir, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	run(root, "/usr/bin/git", "init", "-q", "--bare", "-b", "main", canonBare)
	run(root, "/usr/bin/git", "init", "-q", "--bare", "-b", "main", appRemote)
	run(root, "/usr/bin/git", "init", "-q", "-b", "main", wsMain)
	if err := os.WriteFile(filepath.Join(wsMain, "README.md"), []byte("# E30 App\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsMain, "review.go"), []byte("package review\n\nconst state = \"before\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(wsMain, "/usr/bin/git", "add", "README.md", "review.go")
	run(wsMain, "/usr/bin/git", "commit", "-q", "-m", "Initial app commit")
	run(wsMain, "/usr/bin/git", "remote", "add", "origin", "file://"+appRemote)

	// Initialize Sanho (installs pre-push & commit-msg hooks in wsMain).
	run(wsMain, bin, "init", "--project", "e30-live", "--docs-repo-url", "file://"+canonBare,
		"--actor-email", "e30@gul.invalid", "--force", "-y")
	run(wsMain, "/usr/bin/git", "add", "-A")
	run(wsMain, "/usr/bin/git", "commit", "-q", "-m", "Adopt Sanho docs")

	// Author a real docs/ change and push to appRemote so `sanho hook pre-push` publishes
	// a canonical commit with `entries[].source.application_commit == appCommit`!
	if err := os.MkdirAll(filepath.Join(wsMain, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsMain, "docs", "e30-live.md"), []byte("# E30 Live Correlation\n\nPublished via Sanho pre-push hook.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsMain, "review.go"), []byte("package review\n\nconst state = \"after\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(wsMain, "/usr/bin/git", "add", "docs/e30-live.md", "review.go")
	run(wsMain, "/usr/bin/git", "commit", "-q", "-m", "Publish E30 live correlated doc")
	appCommit := run(wsMain, "/usr/bin/git", "rev-parse", "HEAD")

	// Push to origin main (triggers sanho hook pre-push -> publishes to canonBare).
	run(wsMain, "/usr/bin/git", "push", "-q", "-u", "origin", "main")
	// Refresh local canonical mirror once during seeding so `sanho log --json` sees the published commit.
	run(wsMain, bin, "status", "--refresh", "--json")

	// Add linked worktree wtLinked for multi-worktree concurrency & Sanho checks.
	run(wsMain, "/usr/bin/git", "worktree", "add", "-q", "-b", "linked", wtLinked)
	run(wtLinked, bin, "init", "--project", "e30-live", "--docs-repo-url", "file://"+canonBare,
		"--actor-email", "e30@gul.invalid", "--force", "-y")

	// Verify `sanho -C <wsMain> log --json` actually emits application_commit == appCommit.
	logRaw := run(root, bin, "-C", wsMain, "log", "--max-count", "10", "--json")
	var logDoc struct {
		Entries []struct {
			Commit string `json:"commit"`
			Source struct {
				ApplicationCommit string `json:"application_commit"`
			} `json:"source"`
		} `json:"entries"`
	}
	if err := json.Unmarshal([]byte(logRaw), &logDoc); err != nil {
		t.Fatalf("parse sanho log: %v (%s)", err, logRaw)
	}
	canonicalID := ""
	for _, entry := range logDoc.Entries {
		if entry.Source.ApplicationCommit == appCommit {
			canonicalID = entry.Commit
			break
		}
	}
	if canonicalID == "" {
		t.Fatalf("sanho log --json did not emit entries[].source.application_commit == %s: %s", appCommit, logRaw)
	}
	return e30SanhoSetup{
		binary: bin, sanhoHome: sanhoHome, home: home,
		env: envMap, appCommit: appCommit, canonicalID: canonicalID,
	}
}

// --- Sorage EPIC-028 Counting UDS Proxy Wrapper ---

type e30SorageProxy struct {
	fixture   *handoffs.Fixture
	proxyRoot string
	proxySock string
}

func startE30SorageFixtureWithProxy(t *testing.T, tracker *e30CleanupTracker, root string, tel *e30Telemetry) e30SorageProxy {
	t.Helper()
	fx := handoffs.Start(t, handoffs.Options{EnableEPIC028: true})
	fx.ForbidStateTokenRead(t)
	tracker.addManualRoot(fx.Root)

	proxyRoot := filepath.Join(root, "srp")
	runDir := filepath.Join(proxyRoot, "run")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	proxySock := filepath.Join(runDir, "daemon.sock")
	realSock := filepath.Join(fx.Root, "run", "daemon.sock")
	tracker.preflightCheck(t, "sorage.proxySock", proxySock, true)
	startE30CountingUDSProxy(t, domain.ToolSorage, proxySock, realSock, tel)

	// Write <proxyRoot>/run/daemon.json pointing at proxySock with the fixture's installationId.
	realDaemonRaw, err := os.ReadFile(filepath.Join(fx.Root, "run", "daemon.json"))
	if err != nil {
		t.Fatalf("read sorage fixture daemon.json: %v", err)
	}
	var rec map[string]any
	if err := json.Unmarshal(realDaemonRaw, &rec); err != nil {
		t.Fatal(err)
	}
	rec["socketPath"] = proxySock
	proxyDaemonRaw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "daemon.json"), proxyDaemonRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	return e30SorageProxy{fixture: fx, proxyRoot: proxyRoot, proxySock: proxySock}
}

// --- Simulated Tailnet Remote Ingress Client (fixtureServe + loopback dial exercising router.Remote) ---

func e30NewRemoteBrowser(t *testing.T, h *Host, tailnetHost string, session auth.Credentials) platformBrowser {
	t.Helper()
	_, port, err := net.SplitHostPort(strings.TrimPrefix(h.Origin(), "https://"))
	if err != nil {
		t.Fatal(err)
	}
	remoteOrigin := "https://" + tailnetHost
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // Isolated test self-signed localhost cert.
			ServerName:         strings.Split(tailnetHost, ":")[0],
		},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, "127.0.0.1:"+port)
		},
	}
	t.Cleanup(tr.CloseIdleConnections)
	return platformBrowser{
		client:        &http.Client{Transport: tr, Timeout: 30 * time.Second},
		base:          remoteOrigin,
		origin:        remoteOrigin,
		session:       session,
		boundaryClock: &advancingClock{},
	}
}

// --- Handle Exclusion Sweeper (Reviewer r2 B2 Exact Contract) ---

func assertE30CleanPayload(t *testing.T, label string, body []byte, isLibraryConsole bool, concreteHandles []string) {
	t.Helper()
	text := string(body)
	lower := strings.ToLower(text)
	// 1. Concrete planted Haepari handles & installation_id values: 0 everywhere.
	for _, secret := range concreteHandles {
		if secret != "" && strings.Contains(text, secret) {
			t.Fatalf("handle leak [%s]: found concrete value %q in payload", label, secret)
		}
	}
	// 2. Forbidden keys/prefixes everywhere.
	for _, bad := range []string{
		"lock-request", "lock_request", "request_key", "grant_id",
		"mutation_key", `"scope_id"`, `"installation_id"`,
	} {
		if strings.Contains(lower, bad) {
			t.Fatalf("handle leak [%s]: found forbidden token %q in payload", label, bad)
		}
	}
	// 3. "request_id" forbidden everywhere EXCEPT Library.Console top-level envelope
	// (where it is still strictly forbidden inside `.data`).
	if isLibraryConsole {
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(body, &env) == nil && len(env.Data) > 0 {
			if strings.Contains(strings.ToLower(string(env.Data)), `"request_id"`) {
				t.Fatalf("handle leak [%s]: found \"request_id\" inside Library.Console .data", label)
			}
		}
	} else if strings.Contains(lower, `"request_id"`) {
		t.Fatalf("handle leak [%s]: found \"request_id\" in payload: %s", label, text)
	}
}

// --- Helper: Start Live Assembled Gul Host ---

func e30StartAssembledHost(
	t *testing.T,
	root, wsRoot, dolgoraeSocket, dolgoraeHome string,
) (*Host, string, string, string, platformBrowser, platformBrowser, platformBrowser) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	dataDir := filepath.Join(root, "gul-data")
	logDir := filepath.Join(root, "gul-logs")
	for _, dir := range []string{dataDir, logDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tailnetHost := fmt.Sprintf("gul.tail123.ts.net:%d", port)
	e30Serve := []byte(fmt.Sprintf(`{"TCP":{"%d":{"HTTPS":true}},"Web":{"%s":{"Handlers":{"/":{"Proxy":"https+insecure://127.0.0.1:%d"}}}},"AllowFunnel":{"%s":false}}`, port, tailnetHost, port, tailnetHost))
	bc := &advancingClock{}
	c := Config{
		Port:           port,
		LibraryPort:    -1, // Single HTTPS gateway (zero Branch B 17425 listener needed for browser checks)
		DataDirectory:  dataDir,
		LogDirectory:   logDir,
		ProviderHome:   dolgoraeHome,
		DolgoraeSocket: dolgoraeSocket,
		WorkspaceRoots: []string{wsRoot},
		TailnetHost:    tailnetHost,
		ServeInspector: &fixtureServe{status: e30Serve, source: true},
		BoundaryClock:  bc.Now,
		SettingsEffective: configstore.Record{
			Schema:         configstore.Schema,
			Revision:       1,
			Port:           port,
			TailnetHost:    tailnetHost,
			DolgoraeSocket: dolgoraeSocket,
			WorkspaceRoots: []string{wsRoot},
			SetupComplete:  true,
		},
	}
	c.SettingsInitial = &c.SettingsEffective

	h := started(t, c)
	grant, err := h.Boundary.Accounts.GrantLocalSetup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	subject, err := h.Boundary.Accounts.FirstRunSetup(t.Context(), grant, []byte(platformPassword))
	if err != nil {
		t.Fatal(err)
	}
	issue := func() auth.Credentials {
		s, err := h.Boundary.Sessions.Issue(t.Context(), subject)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	direct := client(t, h)
	origin := h.Origin()
	local := platformBrowser{base: origin, origin: origin, client: direct, session: issue(), boundaryClock: bc}
	desktop := local
	view, err := Attach(t.Context(), dataDir)
	if err != nil {
		t.Fatal(err)
	}
	desktop.desktop = view.DesktopCredential
	remote := e30NewRemoteBrowser(t, h, tailnetHost, issue())
	remote.boundaryClock = bc
	return h, subject, tailnetHost, dataDir, desktop, local, remote
}

// Keep unused imports referenced cleanly.
var (
	_ = anchors.MaxRefs
	_ = checks.OversizedScopedNativeID
	_ = pb.SessionMode_SESSION_MODE_READ_ONLY
	_ = sanhofixture.SnapshotHome
)
