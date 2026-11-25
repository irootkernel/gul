package main

import (
	"path/filepath"

	"github.com/rootkernel/gul/internal/gateway"
)

// packageChannel is stamped by the packager, never selected by saved settings.
var packageChannel = "production"

const candidateDataName = "Gul-candidate-h3"
const candidatePort = 17431

func packageDefaults(home string) (string, int, string) {
	if packageChannel == "candidate" {
		return filepath.Join(home, "Library", "Application Support", candidateDataName), candidatePort,
			filepath.Join(home, "Library", "Logs", candidateDataName)
	}
	return commandDefaults(home, releaseBuild)
}

func candidateProviderHome(home string) string {
	return filepath.Join(home, ".gul-candidate-h3")
}

func guardDeliveryCommand(home, mode, selection, providerHome, executable, data, defaultData, tailnet string) error {
	if packageChannel != "candidate" {
		return guardCandidateCommand(mode, releaseBuild, selection, providerHome, executable, data, defaultData, tailnet)
	}
	// An unconfigured candidate may open its offline wizard. Starting the selected
	// provider still requires the pinned image and public contract in Gateway.
	isolatedStartupCandidate := selection == gateway.StartupAncestryCandidate || selection == gateway.StartupOwnershipCandidate || selection == gateway.FinalCodex169Candidate || selection == gateway.StartupQuiescenceCandidate || selection == gateway.PreviousH3ReleaseCandidate || selection == gateway.H3ReleaseCandidate
	if (mode != "desktop" && mode != "serve") ||
		(selection != gateway.Codex169Candidate && selection != gateway.StartRecoveryCandidate && !isolatedStartupCandidate) ||
		!filepath.IsAbs(providerHome) || filepath.Clean(providerHome) != providerHome || tailnet != "" ||
		(executable != "" && (!filepath.IsAbs(executable) || filepath.Clean(executable) != executable)) {
		return gateway.ErrIdentity
	}
	if isolatedStartupCandidate {
		preservedRoots := []string{defaultData, filepath.Join(home, ".dolgorae")}
		for _, name := range []string{"Gul-candidate", "Gul-candidate-ownership", "Gul-candidate-approval", "Gul-candidate-approval-retry", "Gul-candidate-final", "Gul-candidate-quiescence"} {
			preservedRoots = append(preservedRoots, filepath.Join(home, "Library", "Application Support", name))
		}
		for _, name := range []string{".gul-candidate", ".gul-candidate-own", ".gul-candidate-ap", ".gul-candidate-ar", ".gul-candidate-f", ".gul-candidate-q"} {
			preservedRoots = append(preservedRoots, filepath.Join(home, name))
		}
		for _, preserved := range preservedRoots {
			if guardDataOutside(data, preserved) != nil || guardDataOutside(providerHome, preserved) != nil {
				return gateway.ErrIdentity
			}
		}
	}
	if guardDataOutside(providerHome, data) != nil || guardDataOutside(data, providerHome) != nil ||
		(providerHome != candidateProviderHome(home) && providerHome != data+"-provider" && gateway.ValidateDevelopmentCandidate(selection, providerHome) != nil) {
		return gateway.ErrIdentity
	}
	return nil
}
