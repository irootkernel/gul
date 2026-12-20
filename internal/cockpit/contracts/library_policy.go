package contracts

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
)

const LibrarySavePrefix = "/_gul/library-save/"

// LibraryPolicy binds a Gul shell origin and socket binding identity to
// Haeryong's UDS-verified loopback content origin under single-gateway I6 v2.
type LibraryPolicy struct {
	Key      string
	Shell    string
	Upstream string
}

type describeOriginBindings struct {
	Local    []string               `json:"local"`
	Upstream []describeOriginTarget `json:"upstream"`
	Remote   []describeOriginTarget `json:"remote"`
}

type describeOriginTarget struct {
	VersionID string `json:"version_id"`
	Origin    string `json:"origin"`
}

// SelectLibraryPolicy verifies Haeryong's advertised loopback content origin
// for single-gateway proxying from the current Gul shell origin.
func SelectLibraryPolicy(desc Describe, shell, binding string, reserved []string) (LibraryPolicy, error) {
	canonicalShell, err := normalizeOrigin(shell)
	if err != nil {
		return LibraryPolicy{}, ErrIncompatible
	}
	if len(desc.ContentOrigins) == 0 {
		return LibraryPolicy{}, ErrIncompatible
	}
	flat := make(map[string]bool, len(desc.ContentOrigins))
	var loopback []string
	for _, raw := range desc.ContentOrigins {
		origin, err := normalizeOrigin(raw)
		if err != nil || flat[origin] {
			return LibraryPolicy{}, ErrIncompatible
		}
		flat[origin] = true
		if DesktopLibraryOrigin(origin) {
			if origin == canonicalShell || slices.Contains(reserved, origin) {
				return LibraryPolicy{}, ErrIncompatible
			}
			loopback = append(loopback, origin)
		}
	}
	if len(desc.OriginBindings) != 0 {
		doc, err := policyDocument(desc.OriginBindings, fields("local upstream remote"), false)
		if err != nil {
			return LibraryPolicy{}, err
		}
		var parsed describeOriginBindings
		if err := decodeDocument(doc, &parsed); err != nil {
			return LibraryPolicy{}, err
		}
		for _, raw := range parsed.Local {
			origin, err := normalizeOrigin(raw)
			if err != nil || !DesktopLibraryOrigin(origin) || !flat[origin] || origin == canonicalShell || slices.Contains(reserved, origin) {
				return LibraryPolicy{}, ErrIncompatible
			}
			if !slices.Contains(loopback, origin) {
				loopback = append(loopback, origin)
			}
		}
		for _, row := range parsed.Upstream {
			origin, err := normalizeOrigin(row.Origin)
			if !LibraryID(row.VersionID) || err != nil || !DesktopLibraryOrigin(origin) || !flat[origin] {
				return LibraryPolicy{}, ErrIncompatible
			}
		}
		for _, row := range parsed.Remote {
			if _, err := normalizeOrigin(row.Origin); !LibraryID(row.VersionID) || err != nil {
				return LibraryPolicy{}, ErrIncompatible
			}
		}
		if len(parsed.Local) > 0 {
			upstream, err := normalizeOrigin(parsed.Local[0])
			if err != nil {
				return LibraryPolicy{}, ErrIncompatible
			}
			return buildLibraryPolicy(desc.InstanceID, canonicalShell, upstream, binding), nil
		}
	}
	if len(loopback) == 0 {
		return LibraryPolicy{}, ErrIncompatible
	}
	return buildLibraryPolicy(desc.InstanceID, canonicalShell, loopback[0], binding), nil
}

func buildLibraryPolicy(instanceID, shell, upstream, binding string) LibraryPolicy {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%s", instanceID, shell, upstream, binding))
	return LibraryPolicy{
		Key:      hex.EncodeToString(sum[:]),
		Shell:    shell,
		Upstream: upstream,
	}
}
