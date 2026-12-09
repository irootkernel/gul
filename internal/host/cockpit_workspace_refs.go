package host

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/workspace"
)

// Workspace ref discovery bounds (architecture §15.2.3). A request reads at
// most 64 attachments and answers within its deadline; discoveries run in
// caller-independent flights, at most four at once across the process.
const (
	workspaceRefsPerRequest = 64
	workspaceRefsSlots      = 4
	workspaceRefsCacheSize  = 256
	workspaceRefsTTL        = time.Minute
	workspaceRefsFlight     = 8 * time.Second
	workspaceRefsRequest    = 10 * time.Second
)

var (
	errRefsTimeout   = errors.New("workspace ref discovery timed out")
	errRefsCongested = errors.New("workspace ref discovery congested")
)

// refKey binds a cached outcome to the attachment identity, so a moved or
// replaced root misses.
type refKey struct {
	subject, id, root, device, inode string
}

type refOutcome struct {
	repo anchors.Ref
	err  error
}

type refEntry struct {
	outcome refOutcome
	stored  time.Time
}

type refFlight struct {
	done    chan struct{}
	outcome refOutcome
}

// workspaceRefIndex serves ListWorkspaceRefs. It is separate from the
// worktree inventory cache, which authorizes worktree-tool targets.
type workspaceRefIndex struct {
	current        func(context.Context) (string, error)
	list           func(context.Context, string) ([]workspace.Attachment, error)
	discover       func(context.Context, string, string) (anchors.Discovery, error)
	flightTimeout  time.Duration
	requestTimeout time.Duration
	now            func() time.Time

	slots chan struct{}
	mu    sync.Mutex
	cache map[refKey]refEntry
	order []refKey
	// flights are running discoveries that callers join. outstanding keeps a
	// key whose discovery call has not returned, even after its flight timed
	// out, so a hung root never holds more than one slot.
	flights     map[refKey]*refFlight
	outstanding map[refKey]bool
}

func newWorkspaceRefIndex(r *cockpitRegistry) *workspaceRefIndex {
	index := &workspaceRefIndex{flightTimeout: workspaceRefsFlight, requestTimeout: workspaceRefsRequest, now: time.Now}
	index.current = func(ctx context.Context) (string, error) {
		if r.principals.sessions == nil {
			return "", clirunner.ErrRemote
		}
		session, err := r.principals.sessions.Current(ctx)
		if err != nil {
			return "", clirunner.ErrRemote
		}
		return session.SubjectID, nil
	}
	index.list = func(ctx context.Context, subject string) ([]workspace.Attachment, error) {
		if r.workspaces == nil {
			return nil, clirunner.ErrRemote
		}
		return r.workspaces.List(ctx, subject)
	}
	index.discover = func(ctx context.Context, subject, id string) (anchors.Discovery, error) {
		return r.workspaces.DiscoverAnchors(ctx, subject, id)
	}
	return index
}

func (x *workspaceRefIndex) init() {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.slots == nil {
		x.slots = make(chan struct{}, workspaceRefsSlots)
		x.cache = make(map[refKey]refEntry)
		x.flights = make(map[refKey]*refFlight)
		x.outstanding = make(map[refKey]bool)
	}
}

// List returns the caller's own Workspaces in list order with their repo
// refs. Workspaces whose ref is unknown for this response are counted.
func (x *workspaceRefIndex) List(parent context.Context) (router.WorkspaceRefs, error) {
	x.init()
	subject, err := x.current(parent)
	if err != nil || subject == "" {
		return router.WorkspaceRefs{}, clirunner.ErrRemote
	}
	ctx, cancel := context.WithTimeout(parent, x.requestTimeout)
	defer cancel()
	attachments, err := x.list(ctx, subject)
	if err != nil {
		return router.WorkspaceRefs{}, err
	}
	result := router.WorkspaceRefs{Workspaces: []router.WorkspaceRef{}}
	if len(attachments) > workspaceRefsPerRequest {
		result.UnresolvedCount = len(attachments) - workspaceRefsPerRequest
		attachments = attachments[:workspaceRefsPerRequest]
	}
	// Start or join every lookup first, then collect in list order.
	type lookup struct {
		attachment workspace.Attachment
		flight     *refFlight
		outcome    refOutcome
	}
	lookups := make([]lookup, len(attachments))
	for i, attachment := range attachments {
		lookups[i].attachment = attachment
		lookups[i].flight, lookups[i].outcome = x.lookup(subject, attachment)
	}
	for _, item := range lookups {
		outcome := item.outcome
		if item.flight != nil {
			outcome = waitFlight(ctx, item.flight)
		}
		switch {
		case outcome.err != nil:
			result.UnresolvedCount++
		case outcome.repo != "":
			result.Workspaces = append(result.Workspaces, router.WorkspaceRef{
				Workspace: item.attachment.ID, DisplayName: item.attachment.DisplayName, RepoRef: outcome.repo})
		}
	}
	return result, nil
}

// waitFlight prefers a finished flight over an expired request, so roots
// that resolved in time still count after the deadline passes.
func waitFlight(ctx context.Context, flight *refFlight) refOutcome {
	select {
	case <-flight.done:
		return flight.outcome
	default:
	}
	select {
	case <-flight.done:
		return flight.outcome
	case <-ctx.Done():
		// The flight continues and fills the cache for a later request.
		return refOutcome{err: ctx.Err()}
	}
}

// lookup returns a cached outcome, or the flight to wait for.
func (x *workspaceRefIndex) lookup(subject string, attachment workspace.Attachment) (*refFlight, refOutcome) {
	key := refKey{subject, attachment.ID, attachment.CanonicalRoot, attachment.FileDevice, attachment.FileInode}
	x.mu.Lock()
	defer x.mu.Unlock()
	if entry, ok := x.cache[key]; ok && x.now().Sub(entry.stored) < workspaceRefsTTL {
		return nil, entry.outcome
	}
	if flight := x.flights[key]; flight != nil {
		return flight, refOutcome{}
	}
	if x.outstanding[key] {
		// The previous discovery of this root is still stuck in a call.
		return nil, refOutcome{err: errRefsTimeout}
	}
	flight := &refFlight{done: make(chan struct{})}
	x.flights[key] = flight
	go x.fly(key, flight)
	return flight, refOutcome{}
}

// fly runs one discovery under its own deadline, independent of callers.
func (x *workspaceRefIndex) fly(key refKey, flight *refFlight) {
	ctx, cancel := context.WithTimeout(context.Background(), x.flightTimeout)
	defer cancel()
	finish := func(outcome refOutcome, cache bool) {
		x.mu.Lock()
		defer x.mu.Unlock()
		flight.outcome = outcome
		delete(x.flights, key)
		if cache {
			x.store(key, outcome)
		}
		close(flight.done)
	}
	select {
	case x.slots <- struct{}{}:
	case <-ctx.Done():
		finish(refOutcome{err: errRefsCongested}, false)
		return
	}
	x.mu.Lock()
	x.outstanding[key] = true
	x.mu.Unlock()
	result := make(chan refOutcome, 1)
	go func() {
		// The slot is held until the call returns, even past the flight
		// deadline: file-system and git work never exceeds the slot count.
		defer func() {
			x.mu.Lock()
			delete(x.outstanding, key)
			x.mu.Unlock()
			<-x.slots
		}()
		found, err := x.discover(ctx, key.subject, key.id)
		result <- classifyRepoRef(found, err)
	}()
	select {
	case outcome := <-result:
		finish(outcome, true)
	case <-ctx.Done():
		// A late result is dropped; the timeout is this flight's outcome.
		finish(refOutcome{err: errRefsTimeout}, true)
	}
}

// classifyRepoRef keeps an aq:git:repo ref. A non-Git root has none and is
// not an error; any failure, including reattachment, is.
func classifyRepoRef(found anchors.Discovery, err error) refOutcome {
	if err != nil {
		return refOutcome{err: err}
	}
	if found.Repo == "" {
		return refOutcome{}
	}
	ref, err := anchors.ParseRef(string(found.Repo))
	if err != nil || !strings.HasPrefix(string(ref), "aq:git:repo:") {
		return refOutcome{err: errors.Join(errors.New("invalid repository ref"), err)}
	}
	return refOutcome{repo: ref}
}

// store keeps at most workspaceRefsCacheSize outcomes, evicting the oldest.
// Caller holds x.mu.
func (x *workspaceRefIndex) store(key refKey, outcome refOutcome) {
	if _, exists := x.cache[key]; exists {
		x.order = slices.DeleteFunc(x.order, func(old refKey) bool { return old == key })
	} else if len(x.cache) >= workspaceRefsCacheSize {
		delete(x.cache, x.order[0])
		x.order = x.order[1:]
	}
	x.order = append(x.order, key)
	x.cache[key] = refEntry{outcome: outcome, stored: x.now()}
}

func (r *cockpitRegistry) listWorkspaceRefs(ctx context.Context) (router.WorkspaceRefs, error) {
	return r.workspaceRefs.List(ctx)
}
