package main

import "path/filepath"

// packageChannel is stamped by the packager, never selected by saved settings.
var packageChannel = "production"

const candidateDataName = "Gul-candidate"
const candidatePort = 17431

func packageDefaults(home string) (string, int, string) {
	if packageChannel == "candidate" {
		return filepath.Join(home, "Library", "Application Support", candidateDataName), candidatePort,
			filepath.Join(home, "Library", "Logs", candidateDataName)
	}
	return commandDefaults(home, releaseBuild)
}
