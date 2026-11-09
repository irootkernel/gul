package storage

import (
	"context"
	"github.com/rootkernel/gul/internal/action"
	"github.com/rootkernel/gul/internal/interrupt"
	"github.com/rootkernel/gul/internal/observation"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/session"
	"github.com/rootkernel/gul/internal/sessionclose"
)

func operatorActionBound(b provider.Bound) action.Bound {
	return action.Bound{Binding: b.Binding, Workspace: b.Workspace, Carrier: b.Carrier}
}
func (r EngineRepository) FindInterrupt(ctx context.Context, b provider.Bound, request string) (interrupt.Attempt, bool, error) {
	return r.store.InterruptAttempts().Find(ctx, operatorActionBound(b), request)
}
func (r EngineRepository) BeginInterrupt(ctx context.Context, b provider.Bound, request, turn string, stamp observation.Stamp) (interrupt.Attempt, bool, error) {
	return r.store.InterruptAttempts().Begin(ctx, operatorActionBound(b), request, turn, stamp)
}
func (r EngineRepository) FinishInterrupt(ctx context.Context, id, outcome string) error {
	return r.store.InterruptAttempts().Finish(ctx, id, outcome)
}
func (r EngineRepository) PendingInterrupts(ctx context.Context, b provider.Bound) ([]interrupt.Attempt, error) {
	return r.store.InterruptAttempts().Pending(ctx, operatorActionBound(b))
}
func (r EngineRepository) FindClose(ctx context.Context, subject, id, request string) (sessionclose.Attempt, bool, error) {
	return r.store.SessionClose().Find(ctx, subject, id, request)
}
func (r EngineRepository) BeginClose(ctx context.Context, b provider.Bound, a sessionclose.Attempt) (sessionclose.Attempt, bool, error) {
	return r.store.SessionClose().Begin(ctx, operatorActionBound(b), a)
}
func (r EngineRepository) LatestClose(ctx context.Context, subject, id string) (sessionclose.Attempt, bool, error) {
	return r.store.SessionClose().Latest(ctx, subject, id)
}
func (r EngineRepository) SaveClose(ctx context.Context, a sessionclose.Attempt) error {
	return r.store.SessionClose().Save(ctx, a)
}
func (r EngineRepository) PendingCloses(ctx context.Context, subject, id string) ([]sessionclose.Attempt, error) {
	return r.store.SessionClose().Pending(ctx, subject, id)
}
func (r EngineRepository) CloseReference(ctx context.Context, b session.Binding, providerID string) (string, error) {
	return r.store.SessionClose().OperationReference(ctx, b, providerID)
}
