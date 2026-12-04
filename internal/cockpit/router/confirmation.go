package router

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

const confirmationTTL = 5 * time.Minute
const maxConfirmations = 256

type confirmation struct {
	expires   time.Time
	client    *serviceclient.Client
	workspace clirunner.Target
	principal string
	origin    string
	ingress   Ingress
	request   Request
	panel     *panelConfirmation
}

func (c invocation) plan(ctx context.Context, identity Identity, input Input) (Result, *Failure) {
	if c.purpose != invoke || input.Stream != nil || input.Confirmed || input.Confirmation != "" || input.Recover {
		return Result{}, invalid()
	}
	op, policy, failure := c.operation(input.Operation)
	if failure != nil {
		return Result{}, failure
	}
	if op.Confirm == nil || policy.BindPlan == nil || op.PrincipalBound || op.Body == "stream" {
		return Result{}, incompatible()
	}
	plan, _, failure := c.operation(op.Confirm.Plan)
	if failure != nil {
		return Result{}, failure
	}
	if plan.Confirm != nil || plan.Class == "admin_config" || plan.Class == "destructive" ||
		plan.PrincipalBound || plan.Body == "stream" || plan.Response == "none" {
		return Result{}, incompatible()
	}
	key := input.Key
	if key == "" && (op.Idempotency == "key-required" || op.Idempotency == "key-replay-only") {
		// Give the browser the key with the plan, before it can commit.
		key = newKey()
	}
	key, failure = keyFor(op, key)
	if failure != nil {
		return Result{}, failure
	}
	result, failure := c.execute(ctx, Input{Request: Request{Operation: plan.ID, Arguments: *input.Plan}}, false)
	if failure != nil {
		return Result{}, failure
	}
	var display map[string]json.RawMessage
	if err := json.Unmarshal(result.Data, &display); err != nil {
		return Result{}, incompatible()
	}
	impact := display[op.Confirm.ImpactField]
	if len(impact) == 0 || string(impact) == "null" {
		return Result{}, incompatible()
	}
	bound, err := policy.BindPlan(result.native, input.Arguments)
	if err != nil {
		return Result{}, incompatible()
	}
	commit := Request{Operation: op.ID, Arguments: bound, Key: key, Confirmed: true}
	fresh, failure := c.access.identity(ctx)
	if failure != nil || fresh.PrincipalRef != identity.PrincipalRef {
		return Result{}, denied()
	}
	if !c.inScope(ctx, policy, bound) {
		return Result{}, denied()
	}
	if _, failure := c.wire(op, policy, Input{Request: commit}, c.trusted(fresh, key)); failure != nil {
		return Result{}, failure
	}
	now := time.Now()
	r := c.router
	r.mu.Lock()
	defer r.mu.Unlock()
	for ref, saved := range r.confirmations {
		if !saved.retained(now) {
			delete(r.confirmations, ref)
		}
	}
	if len(r.confirmations) >= maxConfirmations {
		return Result{}, fail(http.StatusTooManyRequests, "busy", contracts.ActionRetry)
	}
	ref := newKey()
	r.confirmations[ref] = confirmation{expires: now.Add(confirmationTTL), client: c.target.Service,
		workspace: c.target.Workspace, principal: identity.PrincipalRef, origin: c.access.ShellOrigin,
		ingress: c.access.Ingress, request: commit}
	return Result{Impact: impact, Confirmation: ref, Key: key}, nil
}

func (c invocation) commit(ctx context.Context, identity Identity, input Input) (Result, *Failure) {
	if c.purpose != invoke || !input.Confirmed || input.Stream != nil || input.Recover ||
		!input.Arguments.empty() || !keyPattern.MatchString(input.Confirmation) {
		return Result{}, invalid()
	}
	op, _, failure := c.operation(input.Operation)
	if failure != nil {
		return Result{}, failure
	}
	if op.Confirm == nil {
		return Result{}, denied()
	}
	if failure := c.authorize(op, identity, true); failure != nil {
		return Result{}, failure
	}
	r := c.router
	r.mu.Lock()
	saved, ok := r.confirmations[input.Confirmation]
	ok = ok && saved.panel == nil && time.Now().Before(saved.expires) && saved.client == c.target.Service &&
		saved.workspace == c.target.Workspace && saved.principal == identity.PrincipalRef &&
		saved.origin == c.access.ShellOrigin && saved.ingress == c.access.Ingress && saved.request.Operation == input.Operation &&
		(input.Key == "" || input.Key == saved.request.Key)
	if ok {
		delete(r.confirmations, input.Confirmation)
	}
	r.mu.Unlock()
	if !ok {
		return Result{}, denied()
	}
	return c.execute(ctx, Input{Request: saved.request}, true)
}
