package host

import (
	"context"
	"maps"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
)

func (r *cockpitRegistry) configureHaeryongOwnerPairing(b *settingsconfig.HaeryongOwnerPairing) {
	if b == nil {
		return
	}
	r.services = maps.Clone(r.services)
	if r.services == nil {
		r.services = make(map[domain.ToolID]CockpitService)
	}
	r.services[domain.ToolHaeryong] = CockpitService{
		PrincipalService: PrincipalService{Registration: serviceclient.Registration{
			Endpoint: serviceclient.Endpoint{Transport: serviceclient.LoopbackCredential},
		}},
		ownerPairing: &serviceclient.HaeryongOwnerBinding{
			Profile: b.Profile, Origin: b.Origin, LibraryID: b.LibraryID,
			CredentialFile: b.CredentialFile, TokenFingerprint: b.TokenFingerprint,
		},
		Policies: router.HaeryongLibraryPolicies(),
		Events:   HaeryongLibraryEvents(),
	}
}

func connectHaeryongOwnerPairing(ctx context.Context, binding *serviceclient.HaeryongOwnerBinding, reg domain.ToolRegistration) (*serviceclient.Client, error) {
	if reg.Locator.Profile != binding.Profile || reg.Pin.Value != contracts.RawDigest([]byte(serviceclient.HaeryongOwnerPairingSource)) ||
		len(reg.WorkspaceIDs) != 0 {
		return nil, contracts.ErrIncompatible
	}
	return binding.Connect(ctx, reg)
}

// HaeryongLibraryEvents binds a content-free Library stream to Cockpit Watch.
func HaeryongLibraryEvents() map[contracts.EventSource]CockpitEvent {
	return map[contracts.EventSource]CockpitEvent{
		serviceclient.HaeryongLibraryEvents: {DataKey: "library", SnapshotOperation: "library-capabilities",
			PathPolicy: router.Policy{RemoteClass: "read"}, Remote: true, invalidationOnly: true},
	}
}
