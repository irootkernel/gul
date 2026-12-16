package host

import (
	"context"
	"crypto/sha256"
	"net/url"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

const SorageHandoffsDataKey = "sorage.handoffs"

func sorageService(reg domain.ToolRegistration, credPath string, pinInode func(dev, ino uint64, digest [sha256.Size]byte) bool) (CockpitService, error) {
	if reg.ID != domain.ToolSorage || reg.Pin.Kind != domain.PinDigest {
		return CockpitService{}, contracts.ErrIncompatible
	}
	if reg.Pin.Value != contracts.SorageV016ContractPin {
		return CockpitService{}, contracts.ErrIncompatible
	}
	if err := serviceclient.ValidateSorageCredentialPath(reg.Locator.Path, credPath); err != nil {
		return CockpitService{}, err
	}
	daemonPath := serviceclient.SorageDaemonRecordPath(reg.Locator.Path)
	pinned := serviceclient.Registration{
		Tool:     reg,
		Endpoint: serviceclient.Endpoint{Transport: serviceclient.LoopbackCredential},
		APIPin:   contracts.SorageV016APIPin(),
	}
	return CockpitService{
		PrincipalService: PrincipalService{Registration: pinned},
		TargetPath:       daemonPath,
		Connect: func(ctx context.Context, current domain.ToolRegistration, ep serviceclient.Endpoint) (*serviceclient.Client, error) {
			return serviceclient.ConnectSorageV1WithOptions(ctx, current, credPath, ep.Current, serviceclient.SorageV1Options{
				PinInode: pinInode,
			})
		},
		Policies: router.SoragePolicies(),
		Events:   SorageEvents(),
	}, nil
}

// SorageEvents binds the visibility-gated Handoffs list poll source to Cockpit
// Watch. Diagnostics and artifact content are never polled (R3-11).
func SorageEvents() map[contracts.EventSource]CockpitEvent {
	return map[contracts.EventSource]CockpitEvent{
		contracts.SorageHandoffsPollEvent: {
			DataKey: SorageHandoffsDataKey,
			Remote:  true,
			Inputs: func(context.Context, clirunner.Target) ([]serviceclient.Request, error) {
				return []serviceclient.Request{{Query: url.Values{"asUser": {"true"}, "limit": {"50"}}}}, nil
			},
		},
	}
}
