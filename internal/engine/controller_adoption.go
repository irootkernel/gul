package engine

import (
	"context"
	"time"

	session "github.com/rootkernel/gul/internal/controller/model"
)

type controllerRefreshRepository interface {
	ControllerRefreshPending(context.Context, string) (bool, error)
}

// WithControllerAdoption drains old workers before replacement. A failed
// replacement refresh stays blocked; a proven pre-CAS refusal resumes the old binding.
func (e *Engine) WithControllerAdoption(ctx context.Context, subject, id string, replace func() error) error {
	unlock := e.lockAttempt("session-submit\x00" + subject + "\x00" + id)
	defer unlock()
	operator := e.lockAttempt("operator\x00" + subject + "\x00" + id)
	defer operator()
	interaction := e.lockAttempt("interaction\x00" + subject + "\x00" + id)
	defer interaction()
	if err := ctx.Err(); err != nil {
		return err
	}
	previous, err := e.Repo.Binding(ctx, subject, id)
	if err != nil {
		return err
	}
	k := key(subject, id)
	e.mu.Lock()
	if e.paused == nil {
		e.paused = map[string]bool{}
	}
	e.paused[k] = true
	a := e.actors[k]
	if a != nil && a.cancel != nil {
		a.cancel()
	}
	delete(e.candidates, k)
	delete(e.desired, k)
	e.mu.Unlock()
	if a != nil && a.cancel != nil {
		select {
		case <-a.stopped:
		case <-ctx.Done():
			// Cancellation must not expose an old worker that has not drained yet.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			select {
			case <-a.stopped:
				e.removeAdoptionActor(k, a)
				e.restoreUnchangedController(cleanup, previous)
			case <-cleanup.Done():
			}
			return ctx.Err()
		}
	}
	e.removeAdoptionActor(k, a)
	e.Hub.Publish(subject, id, "state")
	if err := replace(); err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		e.restoreUnchangedController(cleanup, previous)
		return err
	}
	b, err := e.Repo.Binding(ctx, subject, id)
	if err != nil {
		return err
	}
	e.resumeController(b)
	return nil
}

func (e *Engine) removeAdoptionActor(k string, a *actor) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.actors[k] == a {
		delete(e.actors, k)
	}
}
func (e *Engine) restoreUnchangedController(ctx context.Context, previous session.Binding) {
	current, err := e.Repo.Binding(ctx, previous.SubjectID, previous.ID)
	if err != nil || current.ControllerBindingID != previous.ControllerBindingID {
		return
	}
	repo, ok := e.Repo.(controllerRefreshRepository)
	if !ok {
		return
	}
	pending, err := repo.ControllerRefreshPending(ctx, current.ControllerBindingID)
	if err != nil || pending {
		return
	}
	e.resumeController(current)
}
func (e *Engine) resumeController(b session.Binding) {
	e.mu.Lock()
	delete(e.paused, key(b.SubjectID, b.ID))
	if e.cancel != nil && e.ctx.Err() == nil {
		e.add(b)
	}
	e.mu.Unlock()
	e.originals.clear()
	e.Hub.Publish(b.SubjectID, b.ID, "state")
}
func (e *Engine) controllerRefreshPending(ctx context.Context, subject, id string) (bool, error) {
	if e.controllerPaused(subject, id) {
		return true, nil
	}
	repo, ok := e.Repo.(controllerRefreshRepository)
	if !ok {
		return false, nil
	}
	binding, err := e.Repo.Binding(ctx, subject, id)
	if err != nil {
		return false, err
	}
	return repo.ControllerRefreshPending(ctx, binding.ControllerBindingID)
}
func (e *Engine) controllerPaused(subject, id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.paused[key(subject, id)]
}
func (a *actor) finished() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.remaining--
	if a.remaining == 0 {
		close(a.stopped)
	}
}
