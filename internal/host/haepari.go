package host

import (
	"os"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

// ClearHaepariCarriers removes the Haepari parent-context and lock-grant
// carriers from Gul's own environment (§9 I7). Call it before any child
// process starts, so no child can inherit them.
func ClearHaepariCarriers() {
	for _, name := range domain.HaepariCarrierEnvironment {
		_ = os.Unsetenv(name)
	}
}

func haepariService(reg domain.ToolRegistration) (CockpitService, error) {
	pinned, err := serviceclient.HaepariObserverRegistration(reg)
	if err != nil {
		return CockpitService{}, err
	}
	return CockpitService{
		PrincipalService: PrincipalService{Registration: pinned},
		Policies:         router.HaepariObserverPolicies(),
		Events:           HaepariObserverEvents(),
	}, nil
}

// HaepariObserverEvents binds the draft observer events to Cockpit Watch.
// The change wait carries no data; each job stream needs a Watch job.
func HaepariObserverEvents() map[contracts.EventSource]CockpitEvent {
	return map[contracts.EventSource]CockpitEvent{
		contracts.HaepariChangesEvent: {DataKey: fanin.HaepariChangesDataKey, SnapshotOperation: "locks.list",
			Remote: true, invalidationOnly: true},
		contracts.HaepariJobEventsEvent: {DataKey: fanin.HaepariJobEventsDataKey, SnapshotOperation: "events",
			PathReadID: "events", PathPolicy: router.Policy{RemoteClass: "read", ResponseSchemas: []string{"haepari.observer/v1"}},
			ResumeQuery: "after", Remote: true, JobScoped: true},
	}
}
