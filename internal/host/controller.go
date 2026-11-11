package host

import (
	"context"

	"github.com/rootkernel/gul/internal/composition"
	"github.com/rootkernel/gul/internal/session"
	"github.com/rootkernel/gul/internal/settings"
)

// The route supplies no selected path. The actual owning host chooses the file
// and its runtime validates the account, fixed private root and public authority.
func controllerAdoption(current func() *composition.Runtime, picker settings.Picker) func(context.Context, string, string) error {
	if picker == nil {
		return nil
	}
	return func(ctx context.Context, subject, id string) error {
		r := current()
		if r == nil {
			return session.ErrCarrierUnavailable
		}
		return r.AdoptControllerFromPicker(ctx, subject, id, picker)
	}
}
