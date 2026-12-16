package fanin

import (
	"context"
	"errors"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

// Haepari Watch sources (architecture §15.2.3).
const (
	HaepariChangesDataKey   = "haepari.changes"
	HaepariJobEventsDataKey = "haepari.job-events"
)

// stateObservation is a data-free Watch state. The marker deduplicates a
// repeated state against the previous publication of the same kind.
func stateObservation(state contracts.ActionClass, failure *contracts.RemoteError) Observation {
	return Observation{serviceState: string(state), serviceFailure: failure, Marker: "state:" + string(state)}
}

// sanitizedFailure keeps only the classified code and class of a failure. A
// tool-declared code equal to BindingLost becomes the fallback code, so only
// a live-loss frame carries it.
func sanitizedFailure(err error, fallback contracts.ActionClass) *contracts.RemoteError {
	var failure *serviceclient.ToolFailure
	if errors.As(err, &failure) {
		code := failure.Failure.Code
		if code == BindingLost {
			code = string(fallback)
		}
		return &contracts.RemoteError{Code: code, Class: failure.Failure.Class}
	}
	return &contracts.RemoteError{Code: string(fallback), Class: fallback}
}

func classifiedFailure(err error) (contracts.ActionClass, bool) {
	var failure *serviceclient.ToolFailure
	if errors.As(err, &failure) {
		return failure.Failure.Class, true
	}
	return "", false
}

// runInvalidationWait keeps one invalidation wait in place across controller
// faults. An unavailable controller is reported once per outage and retried
// after 1 s, 2 s, then every 5 s, without a tool resync. The first post-fault
// wait uses WaitRecovery (1 s) while keeping waitRetry escalated until a Wait
// succeeds (E26-FB-001 / G-17). The outage ends with one current frame on the
// next successful Wait. An epoch change still resyncs. Any other classified
// failure quarantines the source.
func (b *Broker) runInvalidationWait(ctx context.Context, node *worker) error {
	for {
		err := b.waitCycle(ctx, node)
		if err == nil || ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrResync) || errors.Is(err, contracts.ErrIncompatible) {
			return err
		}
		if class, classified := classifiedFailure(err); classified && class != contracts.ActionUnavailable {
			return errors.Join(contracts.ErrIncompatible, err)
		}
		if !node.waitReported {
			node.waitReported = true
			b.emit(ctx, node, "snapshot", stateObservation(contracts.ActionUnavailable,
				sanitizedFailure(err, contracts.ActionUnavailable)), false)
		}
		delay := max(time.Second, node.waitRetry)
		if delay == time.Second {
			node.waitRetry = 2 * time.Second
		} else {
			node.waitRetry = 5 * time.Second
		}
		if !b.pause(ctx, delay) {
			return ctx.Err()
		}
	}
}

// runResourceStream follows one resource stream. Its snapshot read and its
// stream open share a route, so the stream resumes from the snapshot cursor
// and never replays from the start. Busy and terminal states are cached as
// this source's snapshot; unavailable is published without replacing it.
func (b *Broker) runResourceStream(ctx context.Context, node *worker) error {
	source := node.source
	resume := ""
	backoff := 250 * time.Millisecond
	// fail handles one failure. It returns done when the node stops.
	fail := func(err error) (done bool, result error) {
		class, classified := classifiedFailure(err)
		switch {
		case classified && (class == contracts.ActionTargetMissing || class == contracts.ActionEmpty):
			b.emit(ctx, node, "snapshot", stateObservation(class, sanitizedFailure(err, class)), false)
			return true, nil
		case classified && class == contracts.ActionFixRequest && resume != "" && !node.resumeCleared:
			// A stale cursor: re-snapshot once and resume from the new cursor.
			resume, node.resumeCleared = "", true
			return false, nil
		case classified && class != contracts.ActionUnavailable,
			!classified && errors.Is(err, contracts.ErrIncompatible):
			// A contract failure stays with this resource, classified or not;
			// other streams and the tool's invalidation wait continue.
			b.emit(ctx, node, "snapshot", stateObservation(contracts.ActionIncompatible,
				sanitizedFailure(err, contracts.ActionIncompatible)), false)
			return true, nil
		case !classified && errors.Is(err, ErrResync):
			return true, err
		}
		b.emit(ctx, node, "event", stateObservation(contracts.ActionUnavailable,
			sanitizedFailure(err, contracts.ActionUnavailable)), false)
		if !b.pause(ctx, backoff) {
			return true, ctx.Err()
		}
		backoff = min(2*backoff, 5*time.Second)
		return false, nil
	}
	for b.waitForView(ctx, source) {
		if resume == "" {
			value, err := source.Read(ctx, "")
			if err == nil && value.Resume == "" {
				err = contracts.ErrIncompatible
			}
			if err != nil {
				if done, result := fail(err); done {
					return result
				}
				continue
			}
			resume = value.Resume
			b.emit(ctx, node, "snapshot", value, false)
		}
		next, err := source.Open(ctx, resume, func() error { return nil }, func(value Observation) {
			if value.Replace {
				b.emit(ctx, node, "snapshot", value, false)
				return
			}
			// A delivered page proves the cursor is current again.
			node.resumeCleared = false
			backoff = 250 * time.Millisecond
			b.emit(ctx, node, "event", value, false)
		})
		if ctx.Err() != nil {
			break
		}
		if err == nil {
			return nil // The stream ended.
		}
		resume = next // An empty cursor re-snapshots this source only.
		if done, result := fail(err); done {
			return result
		}
	}
	return ctx.Err()
}
