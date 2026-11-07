package provider

import "context"

// ConfirmedClosure refuses to turn an immediate closed Run into whole-session
// completion until the separate aggregate, Controller, Writer and cards agree.
func (p *V2Adapter) ConfirmedClosure(ctx context.Context, b Bound) (bool, error) {
	v, err := p.OperatorView(ctx, b)
	if err != nil {
		return false, err
	}
	return v.Aggregate.GetCloseOperationId() != "" && (v.Terminal(false) || v.Terminal(true)), nil
}
