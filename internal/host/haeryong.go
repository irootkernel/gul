package host

import (
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

func haeryongService(reg domain.ToolRegistration) (CockpitService, error) {
	pinned, err := serviceclient.HaeryongK2Registration(reg)
	if err != nil {
		return CockpitService{}, err
	}
	return CockpitService{
		PrincipalService: PrincipalService{Registration: pinned, LostOpenLease: serviceclient.LostOpenLease},
		Policies:         router.HaeryongLibraryPolicies(),
		Events:           HaeryongLibraryEvents(),
	}, nil
}

// HaeryongLibraryEvents binds a content-free Library stream to Cockpit Watch.
func HaeryongLibraryEvents() map[contracts.EventSource]CockpitEvent {
	return map[contracts.EventSource]CockpitEvent{
		serviceclient.HaeryongLibraryEvents: {DataKey: "library", SnapshotOperation: "library-capabilities",
			PathPolicy: router.Policy{RemoteClass: "read"}, Remote: true, invalidationOnly: true},
	}
}
