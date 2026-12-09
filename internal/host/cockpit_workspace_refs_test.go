package host

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/workspace"
)

const workspaceRefsPath = "/gul.v2.Cockpit/ListWorkspaceRefs"

// TestCockpitWorkspaceRefsHost exercises the route through the host, the
// Workspace service and real Git repositories on every product ingress. The
// store admits one account, so subject isolation (A14) is covered by
// TestWorkspaceRefIndex/SubjectIsolation.
func TestCockpitWorkspaceRefsHost(t *testing.T) {
	f := newPlatform(t)
	workspaceRoot := filepath.Join(f.root, "Workspace")
	// The fixture's Workspace root is itself a repository; a non-Git root
	// must not sit inside one.
	if err := os.RemoveAll(filepath.Join(workspaceRoot, ".git")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Alpha", "Beta", "Plain", "Moving"} {
		platformMkdir(t, filepath.Join(workspaceRoot, name))
	}
	for _, name := range []string{"Alpha", "Beta"} {
		repo := filepath.Join(workspaceRoot, name)
		platformFixtureGit(t, repo, f.root, "init", "-q")
		platformFixtureGit(t, repo, f.root, "commit", "-q", "--allow-empty", "-m", "fixture")
	}
	platformFixtureGit(t, filepath.Join(workspaceRoot, "Alpha"), f.root, "worktree", "add", "-q", "--detach", filepath.Join(workspaceRoot, "Alpha-linked"))

	ids := map[string]string{}
	for _, name := range []string{"Alpha", "Alpha-linked", "Beta", "Plain", "Moving"} {
		ids[name] = f.register(t, name)
	}
	service := f.host.cockpitTools.workspaces
	if err := os.Rename(filepath.Join(workspaceRoot, "Moving"), filepath.Join(workspaceRoot, "Moved")); err != nil {
		t.Fatal(err)
	}
	// D50: the route needs neither Dolgorae nor a tool registration.
	if err := f.dolgoraeServer.Close(); err != nil {
		t.Fatal(err)
	}

	canonical, err := filepath.EvalSymlinks(workspaceRoot)
	if err != nil {
		t.Fatal(err)
	}
	repoRef := func(name string) anchors.Ref {
		return anchors.Ref(fmt.Sprintf("aq:git:repo:%x", sha256.Sum256([]byte(filepath.Join(canonical, name, ".git")))))
	}
	for _, name := range []string{"Alpha", "Beta"} {
		found, err := service.DiscoverAnchors(t.Context(), f.subject, ids[name])
		if err != nil || found.Repo != repoRef(name) {
			t.Fatalf("%s: DiscoverAnchors %s, want %s: %v", name, found.Repo, repoRef(name), err)
		}
	}
	attachments, err := service.List(t.Context(), f.subject)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, attachment := range attachments {
		names[attachment.ID] = attachment.DisplayName
	}
	want := []router.WorkspaceRef{
		{Workspace: ids["Alpha"], DisplayName: names[ids["Alpha"]], RepoRef: repoRef("Alpha")},
		{Workspace: ids["Alpha-linked"], DisplayName: names[ids["Alpha-linked"]], RepoRef: repoRef("Alpha")},
		{Workspace: ids["Beta"], DisplayName: names[ids["Beta"]], RepoRef: repoRef("Beta")},
	}
	for name, browser := range map[string]platformBrowser{"local": f.local, "desktop": f.desktop, "remote": f.remote} {
		body := browser.request(t, workspaceRefsPath, struct{}{}, http.StatusOK, nil)
		if strings.Contains(string(body), f.root) || strings.Contains(string(body), canonical) {
			t.Fatalf("%s: response carries a path: %s", name, body)
		}
		var shape map[string]json.RawMessage
		var rows []map[string]json.RawMessage
		if err := json.Unmarshal(body, &shape); err != nil || len(shape) != 3 || shape["observed_at"] == nil {
			t.Fatalf("%s: response keys: %s", name, body)
		}
		if err := json.Unmarshal(shape["workspaces"], &rows); err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if len(row) != 3 || row["workspace"] == nil || row["display_name"] == nil || row["repo_ref"] == nil {
				t.Fatalf("%s: row keys: %s", name, body)
			}
		}
		var got router.WorkspaceRefs
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(got.Workspaces, func(a, b router.WorkspaceRef) int { return strings.Compare(a.Workspace, b.Workspace) })
		sorted := slices.Clone(want)
		slices.SortFunc(sorted, func(a, b router.WorkspaceRef) int { return strings.Compare(a.Workspace, b.Workspace) })
		// Plain is omitted and not counted; Moving is omitted and counted.
		if !slices.Equal(got.Workspaces, sorted) || got.UnresolvedCount != 1 {
			t.Fatalf("%s: %+v, want %+v and one unresolved", name, got, sorted)
		}
	}
}

type refsSubject struct{}

// refsFake is an injected discovery. A blocked root ignores its context, as a
// hung file system or Git call would.
type refsFake struct {
	mu       sync.Mutex
	calls    map[string]int
	inflight int
	peak     int
	block    map[string]chan struct{}
	entered  chan string
}

func newRefsFake() *refsFake {
	return &refsFake{calls: map[string]int{}, block: map[string]chan struct{}{}, entered: make(chan string, 512)}
}

func refFor(id string) anchors.Ref {
	return anchors.Ref(fmt.Sprintf("aq:git:repo:%x", sha256.Sum256([]byte(id))))
}

func (f *refsFake) discover(_ context.Context, _, id string) (anchors.Discovery, error) {
	f.mu.Lock()
	f.calls[id]++
	f.inflight++
	f.peak = max(f.peak, f.inflight)
	block := f.block[id]
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.inflight--; f.mu.Unlock() }()
	f.entered <- id
	if block != nil {
		<-block
	}
	switch {
	case strings.HasPrefix(id, "plain"):
		return anchors.Discovery{}, nil
	case strings.HasPrefix(id, "moved"):
		return anchors.Discovery{}, workspace.ErrReattachRequired
	}
	return anchors.Discovery{GitRefs: anchors.GitRefs{Repo: refFor(id)}}, nil
}

func (f *refsFake) hold(ids ...string) func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	var chans []chan struct{}
	for _, id := range ids {
		ch := make(chan struct{})
		f.block[id] = ch
		chans = append(chans, ch)
	}
	return sync.OnceFunc(func() {
		f.mu.Lock()
		for _, id := range ids {
			delete(f.block, id)
		}
		f.mu.Unlock()
		for _, ch := range chans {
			close(ch)
		}
	})
}

func (f *refsFake) count(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[id]
}

func (f *refsFake) wait(t *testing.T, id string) {
	t.Helper()
	for {
		select {
		case got := <-f.entered:
			if got == id {
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("discovery of %s never started", id)
		}
	}
}

type refsHarness struct {
	t     *testing.T
	fake  *refsFake
	index *workspaceRefIndex
	mu    sync.Mutex
	now   time.Time
	lists map[string][]workspace.Attachment
}

func newRefsHarness(t *testing.T, flight, request time.Duration) *refsHarness {
	h := &refsHarness{t: t, fake: newRefsFake(), now: time.Unix(1_800_000_000, 0), lists: map[string][]workspace.Attachment{}}
	h.index = &workspaceRefIndex{
		current: func(ctx context.Context) (string, error) {
			subject, _ := ctx.Value(refsSubject{}).(string)
			if subject == "" {
				return "", errors.New("no session")
			}
			return subject, nil
		},
		list: func(_ context.Context, subject string) ([]workspace.Attachment, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return slices.Clone(h.lists[subject]), nil
		},
		discover:       h.fake.discover,
		flightTimeout:  flight,
		requestTimeout: request,
		now: func() time.Time {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.now
		},
	}
	t.Cleanup(func() {
		// Release every blocked fake and wait for each slot to return.
		h.fake.mu.Lock()
		for id, ch := range h.fake.block {
			close(ch)
			delete(h.fake.block, id)
		}
		h.fake.mu.Unlock()
		h.eventually("slots released", func() bool { return h.slots() == 0 })
	})
	return h
}

func (h *refsHarness) attach(subject string, ids ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lists[subject] = nil
	for _, id := range ids {
		h.lists[subject] = append(h.lists[subject], workspace.Attachment{SubjectID: subject, ID: id, DisplayName: "name-" + id,
			CanonicalRoot: "/fixture/" + id, FileDevice: "1", FileInode: id})
	}
}

func (h *refsHarness) list(ctx context.Context, subject string) router.WorkspaceRefs {
	h.t.Helper()
	got, err := h.index.List(context.WithValue(ctx, refsSubject{}, subject))
	if err != nil {
		h.t.Fatal(err)
	}
	return got
}

func (h *refsHarness) advance(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.now = h.now.Add(d)
}

func (h *refsHarness) slots() int {
	h.index.init()
	return len(h.index.slots)
}

func (h *refsHarness) cached(subject, id string) (refOutcome, bool) {
	h.index.mu.Lock()
	defer h.index.mu.Unlock()
	for key, entry := range h.index.cache {
		if key.subject == subject && key.id == id {
			return entry.outcome, true
		}
	}
	return refOutcome{}, false
}

func (h *refsHarness) eventually(what string, ok func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func refIDs(refs router.WorkspaceRefs) []string {
	var ids []string
	for _, row := range refs.Workspaces {
		ids = append(ids, row.Workspace)
	}
	return ids
}

func TestWorkspaceRefIndex(t *testing.T) {
	t.Run("ClassifiesAndCaps", func(t *testing.T) {
		h := newRefsHarness(t, time.Second, 5*time.Second)
		ids := []string{"plain-1", "moved-1"}
		for i := range 63 {
			ids = append(ids, fmt.Sprintf("repo-%02d", i))
		}
		h.attach("s", ids...)
		got := h.list(t.Context(), "s")
		// 65 attachments: 64 read; the 65th, a non-Git root and a moved root.
		if len(got.Workspaces) != 62 || got.UnresolvedCount != 2 || h.fake.count("repo-62") != 0 {
			t.Fatalf("%d rows, %d unresolved", len(got.Workspaces), got.UnresolvedCount)
		}
		if row := got.Workspaces[0]; row.Workspace != "repo-00" || row.DisplayName != "name-repo-00" || row.RepoRef != refFor("repo-00") {
			t.Fatalf("first row %+v", row)
		}
		if _, err := h.index.List(t.Context()); err == nil {
			t.Fatal("a request without a session was served")
		}
	})

	t.Run("SubjectIsolation", func(t *testing.T) {
		// A14: a request lists only its own subject's Workspaces, and the
		// same Workspace ID under another subject shares no cache entry.
		h := newRefsHarness(t, time.Second, 5*time.Second)
		h.attach("s1", "repo-a", "repo-shared")
		h.attach("s2", "repo-b", "repo-shared")
		if got := refIDs(h.list(t.Context(), "s1")); !slices.Equal(got, []string{"repo-a", "repo-shared"}) {
			t.Fatalf("s1 got %v", got)
		}
		if got := refIDs(h.list(t.Context(), "s2")); !slices.Equal(got, []string{"repo-b", "repo-shared"}) {
			t.Fatalf("s2 got %v", got)
		}
		if n := h.fake.count("repo-shared"); n != 2 {
			t.Fatalf("subjects shared a cache entry: %d discoveries", n)
		}
	})

	t.Run("Cache", func(t *testing.T) {
		h := newRefsHarness(t, time.Second, 5*time.Second)
		h.attach("s", "repo-a")
		h.list(t.Context(), "s")
		h.list(t.Context(), "s")
		if n := h.fake.count("repo-a"); n != 1 {
			t.Fatalf("hit within the TTL ran %d discoveries", n)
		}
		h.mu.Lock()
		h.lists["s"][0].FileInode = "replaced"
		h.mu.Unlock()
		h.list(t.Context(), "s")
		if n := h.fake.count("repo-a"); n != 2 {
			t.Fatalf("inode change: %d discoveries", n)
		}
		h.advance(workspaceRefsTTL)
		h.list(t.Context(), "s")
		if n := h.fake.count("repo-a"); n != 3 {
			t.Fatalf("expired entry: %d discoveries", n)
		}
		// The cache holds at most 256 outcomes and drops the oldest.
		for batch := range 5 {
			var ids []string
			for i := range 64 {
				ids = append(ids, fmt.Sprintf("bulk-%d-%02d", batch, i))
			}
			h.attach("s", ids...)
			h.list(t.Context(), "s")
		}
		h.index.mu.Lock()
		size, order := len(h.index.cache), len(h.index.order)
		h.index.mu.Unlock()
		if size != workspaceRefsCacheSize || order != size {
			t.Fatalf("cache %d entries, order %d", size, order)
		}
		h.attach("s", "bulk-0-00", "bulk-4-63")
		h.list(t.Context(), "s")
		if h.fake.count("bulk-0-00") != 2 || h.fake.count("bulk-4-63") != 1 {
			t.Fatal("eviction did not drop the oldest entry")
		}
	})

	t.Run("ConcurrentCallersShareOneDiscovery", func(t *testing.T) {
		h := newRefsHarness(t, 5*time.Second, 5*time.Second)
		h.attach("s", "repo-a")
		release := h.fake.hold("repo-a")
		results := make(chan router.WorkspaceRefs, 2)
		go func() { results <- h.list(t.Context(), "s") }()
		h.fake.wait(t, "repo-a")
		go func() { results <- h.list(t.Context(), "s") }()
		h.eventually("second caller joined", func() bool {
			h.index.mu.Lock()
			defer h.index.mu.Unlock()
			return len(h.index.flights) == 1
		})
		release()
		for range 2 {
			if got := <-results; len(got.Workspaces) != 1 || got.Workspaces[0].RepoRef != refFor("repo-a") {
				t.Fatalf("shared result %+v", got)
			}
		}
		if n := h.fake.count("repo-a"); n != 1 {
			t.Fatalf("%d discoveries", n)
		}
	})

	t.Run("CancelledLeaderDoesNotPoison", func(t *testing.T) {
		h := newRefsHarness(t, 5*time.Second, 5*time.Second)
		h.attach("s", "repo-a")
		release := h.fake.hold("repo-a")
		ctx, cancel := context.WithCancel(t.Context())
		leader := make(chan router.WorkspaceRefs, 1)
		go func() { leader <- h.list(ctx, "s") }()
		h.fake.wait(t, "repo-a")
		cancel()
		if got := <-leader; len(got.Workspaces) != 0 || got.UnresolvedCount != 1 {
			t.Fatalf("cancelled leader %+v", got)
		}
		// A joiner after the leader left still gets the flight's result.
		joiner := make(chan router.WorkspaceRefs, 1)
		go func() { joiner <- h.list(t.Context(), "s") }()
		release()
		if got := <-joiner; len(got.Workspaces) != 1 || got.Workspaces[0].RepoRef != refFor("repo-a") {
			t.Fatalf("joiner %+v", got)
		}
		if got := h.list(t.Context(), "s"); len(got.Workspaces) != 1 || h.fake.count("repo-a") != 1 {
			t.Fatalf("next request %+v after %d discoveries", got, h.fake.count("repo-a"))
		}
	})

	t.Run("AtMostFourAcrossSubjects", func(t *testing.T) {
		h := newRefsHarness(t, 5*time.Second, 5*time.Second)
		var first, second []string
		for i := range 6 {
			first, second = append(first, fmt.Sprintf("one-%d", i)), append(second, fmt.Sprintf("two-%d", i))
		}
		h.attach("s1", first...)
		h.attach("s2", second...)
		release := h.fake.hold(append(slices.Clone(first), second...)...)
		results := make(chan router.WorkspaceRefs, 2)
		go func() { results <- h.list(t.Context(), "s1") }()
		go func() { results <- h.list(t.Context(), "s2") }()
		h.eventually("four discoveries running", func() bool {
			h.fake.mu.Lock()
			defer h.fake.mu.Unlock()
			return h.fake.inflight == workspaceRefsSlots
		})
		time.Sleep(20 * time.Millisecond)
		release()
		for range 2 {
			if got := <-results; len(got.Workspaces) != 6 || got.UnresolvedCount != 0 {
				t.Fatalf("%+v", got)
			}
		}
		h.fake.mu.Lock()
		peak := h.fake.peak
		h.fake.mu.Unlock()
		if peak != workspaceRefsSlots {
			t.Fatalf("peak %d discoveries in flight", peak)
		}
	})

	t.Run("RequestDeadline", func(t *testing.T) {
		h := newRefsHarness(t, 5*time.Second, 100*time.Millisecond)
		h.attach("s", "repo-a", "repo-b")
		release := h.fake.hold("repo-a")
		start := time.Now()
		got := h.list(t.Context(), "s")
		if elapsed := time.Since(start); elapsed > time.Second || !slices.Equal(refIDs(got), []string{"repo-b"}) || got.UnresolvedCount != 1 {
			t.Fatalf("%+v after %s", got, elapsed)
		}
		if _, ok := h.cached("s", "repo-a"); ok {
			t.Fatal("an unfinished discovery was cached")
		}
		release()
		h.eventually("flight result cached", func() bool { _, ok := h.cached("s", "repo-a"); return ok })
		if got := h.list(t.Context(), "s"); len(got.Workspaces) != 2 || h.fake.count("repo-a") != 1 {
			t.Fatalf("%+v after %d discoveries", got, h.fake.count("repo-a"))
		}
	})

	t.Run("FlightTimeoutHoldsTheSlot", func(t *testing.T) {
		h := newRefsHarness(t, 50*time.Millisecond, 5*time.Second)
		h.attach("s", "repo-a")
		release := h.fake.hold("repo-a")
		if got := h.list(t.Context(), "s"); got.UnresolvedCount != 1 {
			t.Fatalf("%+v", got)
		}
		if outcome, ok := h.cached("s", "repo-a"); !ok || !errors.Is(outcome.err, errRefsTimeout) {
			t.Fatalf("cached %+v %t", outcome, ok)
		}
		if n := h.slots(); n != 1 {
			t.Fatalf("%d slots held by a stuck discovery", n)
		}
		release()
		h.eventually("slot released", func() bool { return h.slots() == 0 })
	})

	t.Run("Congested", func(t *testing.T) {
		h := newRefsHarness(t, 100*time.Millisecond, time.Second)
		h.attach("s", "stuck-1", "stuck-2", "stuck-3", "stuck-4")
		release := h.fake.hold("stuck-1", "stuck-2", "stuck-3", "stuck-4")
		if got := h.list(t.Context(), "s"); got.UnresolvedCount != 4 || h.slots() != 4 {
			t.Fatalf("%+v, %d slots", got, h.slots())
		}
		h.attach("s", "repo-5")
		start := time.Now()
		got := h.list(t.Context(), "s")
		if elapsed := time.Since(start); got.UnresolvedCount != 1 || elapsed > time.Second || h.fake.count("repo-5") != 0 {
			t.Fatalf("%+v after %s", got, elapsed)
		}
		if _, ok := h.cached("s", "repo-5"); ok {
			t.Fatal("a congested root was cached")
		}
		release()
		h.eventually("slots released", func() bool { return h.slots() == 0 })
		if got := h.list(t.Context(), "s"); len(got.Workspaces) != 1 {
			t.Fatalf("after congestion %+v", got)
		}
	})

	t.Run("HungRootHoldsOneSlot", func(t *testing.T) {
		// rv2 R3-N1: a re-request for a key whose discovery is still stuck
		// starts no second discovery and takes no second slot.
		h := newRefsHarness(t, 50*time.Millisecond, 5*time.Second)
		h.attach("s", "repo-a")
		release := h.fake.hold("repo-a")
		h.list(t.Context(), "s")
		h.advance(workspaceRefsTTL + time.Second)
		for range 3 {
			if got := h.list(t.Context(), "s"); got.UnresolvedCount != 1 {
				t.Fatalf("%+v", got)
			}
		}
		if n, slots := h.fake.count("repo-a"), h.slots(); n != 1 || slots != 1 {
			t.Fatalf("%d discoveries, %d slots", n, slots)
		}
		release()
		h.eventually("slot released", func() bool { return h.slots() == 0 })
		// The late result is dropped: the timeout stays the cached outcome
		// until a new request runs a fresh discovery.
		if outcome, ok := h.cached("s", "repo-a"); !ok || !errors.Is(outcome.err, errRefsTimeout) {
			t.Fatalf("late result changed the cache: %+v", outcome)
		}
		if got := h.list(t.Context(), "s"); len(got.Workspaces) != 1 || h.fake.count("repo-a") != 2 {
			t.Fatalf("%+v after %d discoveries", got, h.fake.count("repo-a"))
		}
	})
}
