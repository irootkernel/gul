package clirunner

import (
	"context"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
)

func (t *Tool) readGaoriList(ctx context.Context, req Request, call invocation, retry bool) readCompletion {
	list := t.read(ctx, call, retry)
	p := req.Params
	if list.err != nil || !list.result.EmptyGaoriList() || p.Cursor != "" || p.RunID != "" || p.ContextRef != "" ||
		p.Scope != "" && p.Scope != "all" || req.Purpose != PurposeUserRequest && req.Purpose != PurposePoll {
		return list
	}
	config, err := t.prepare(Request{
		ReadID: contracts.GaoriConfigCheckID, Target: req.Target, Remote: req.Remote,
		Purpose: purposeGaoriConfig, Authorize: req.Authorize,
	})
	if err != nil {
		return readCompletion{err: err}
	}
	checked := t.read(ctx, config, false)
	failure, _ := checked.result.Failure()
	if checked.err == nil && (checked.result.HasData() || req.Purpose == PurposePoll && failure.Code == "config_invalid") {
		return list
	}
	return checked
}

func (t *Tool) readGaoriExcerpt(ctx context.Context, req Request, excerpt invocation) readCompletion {
	// Each read releases the physical worktree's process slot before the next
	// starts. Both recheck the binding and request authority at admission.
	show, err := t.Read(ctx, Request{
		ReadID: "runs show", Params: ReadParams{RunID: req.Params.RunID, AttemptID: req.Params.AttemptID},
		Target: req.Target, Remote: req.Remote, Purpose: req.Purpose, Authorize: req.Authorize,
	}, Snapshot{})
	if err != nil || !show.Read.HasData() {
		return readCompletion{result: show.Read, err: err}
	}
	digest, err := contracts.SelectGaoriExcerpt(show.Read, req.Params.FindingID)
	if err != nil {
		return readCompletion{err: err}
	}
	completed := readCompletion{fetchedAt: show.Snapshot.FetchedAt}
	if digest != "" {
		completed = t.read(ctx, excerpt, true)
		failure, _ := completed.result.Failure()
		if failure.Code == "excerpt_unverified_legacy" && failure.Class == contracts.ActionTargetIncompatible {
			digest = ""
		} else if completed.err != nil || !completed.result.HasData() {
			return completed
		}
	}
	completed.result, completed.err = contracts.VerifyGaoriExcerpt(
		show.Read, completed.result, req.Params.RunID, req.Params.AttemptID, req.Params.FindingID, digest,
	)
	return completed
}
