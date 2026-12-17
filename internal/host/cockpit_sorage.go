package host

import (
	"context"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

const SorageChangesDataKey = fanin.SorageChangesDataKey

func sorageService(reg domain.ToolRegistration) (CockpitService, error) {
	pinned, err := serviceclient.SorageRegistration(reg)
	if err != nil {
		return CockpitService{}, err
	}
	return CockpitService{
		PrincipalService: PrincipalService{Registration: pinned},
		Policies:         router.SoragePolicies(),
		Events:           SorageEvents(),
	}, nil
}

// SorageEvents binds the visibility-gated runtime.changes poll source to Cockpit
// Watch with empty query parameters. Diagnostics and artifact content are never
// polled (R3-11).
func SorageEvents() map[contracts.EventSource]CockpitEvent {
	return map[contracts.EventSource]CockpitEvent{
		contracts.SorageChangesPollEvent: {
			DataKey: SorageChangesDataKey,
			Remote:  true,
			Inputs: func(context.Context, clirunner.Target) ([]serviceclient.Request, error) {
				return []serviceclient.Request{{}}, nil
			},
		},
	}
}
