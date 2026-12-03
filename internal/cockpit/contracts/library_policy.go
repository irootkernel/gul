package contracts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/url"
	"slices"
	"strings"
)

const LibrarySavePrefix = "/_gul/library-save/"

const (
	RendererRemoteUnmapped = "renderer_remote_unmapped"
	RendererTailnetFirst   = "renderer_tailnet_first_required"
)

type LibraryPolicy struct {
	Origins   []string
	Block     string
	Key       string
	OtherHost bool
}

// SelectLibraryPolicy checks the whole typed projection before selecting any
// origin. Local and upstream may overlap after a version's first remote Open.
func SelectLibraryPolicy(desc Describe, shell, version, binding string, reserved []string, local bool) (LibraryPolicy, error) {
	var result LibraryPolicy
	shell, err := normalizeOrigin(shell)
	if err != nil {
		return result, ErrIncompatible
	}
	blocked := map[string]bool{shell: true}
	for _, raw := range reserved {
		if raw != "" {
			origin, err := normalizeOrigin(raw)
			if err != nil {
				return result, ErrIncompatible
			}
			blocked[origin] = true
		}
	}
	flat := make(map[string]bool)
	for _, raw := range desc.ContentOrigins {
		origin, err := normalizeOrigin(raw)
		if err != nil || blocked[origin] || flat[origin] {
			return result, ErrIncompatible
		}
		flat[origin] = true
	}
	doc, err := policyDocument(desc.OriginBindings, fields("local upstream remote"), false)
	if err != nil || desc.ContentOrigins == nil || desc.InstanceID == "" || binding == "" {
		return result, ErrIncompatible
	}
	var lists struct {
		Local    []string `json:"local"`
		Upstream []struct {
			Version string `json:"version_id"`
			Origin  string `json:"origin"`
		} `json:"upstream"`
		Remote []struct {
			Version string `json:"version_id"`
			Origin  string `json:"origin"`
		} `json:"remote"`
	}
	if err := decodeDocument(doc, &lists); err != nil || lists.Local == nil || lists.Upstream == nil || lists.Remote == nil {
		return result, ErrIncompatible
	}
	for _, name := range []string{"upstream", "remote"} {
		rows, ok := doc[name].([]any)
		if !ok {
			return result, ErrIncompatible
		}
		for _, item := range rows {
			row, ok := item.(object)
			if !ok || len(row) != 2 || textField(row, "version_id") == "" || textField(row, "origin") == "" {
				return result, ErrIncompatible
			}
		}
	}
	used := map[string]bool{}
	locals := map[string]bool{}
	for _, raw := range lists.Local {
		origin, err := normalizeOrigin(raw)
		if err != nil || !DesktopLibraryOrigin(origin) || !flat[origin] || locals[origin] {
			return result, ErrIncompatible
		}
		used[origin], locals[origin] = true, true
	}
	upstream := map[string]string{}
	reservations := map[string]bool{}
	for _, entry := range lists.Upstream {
		origin, err := normalizeOrigin(entry.Origin)
		if err != nil || !ConsoleUUID(entry.Version) || !DesktopLibraryOrigin(origin) ||
			!flat[origin] || reservations[origin] || upstream[entry.Version] != "" {
			return result, ErrIncompatible
		}
		used[origin], reservations[origin], upstream[entry.Version] = true, true, origin
	}
	remote := map[string]string{}
	for _, entry := range lists.Remote {
		origin, err := normalizeOrigin(entry.Origin)
		if err != nil || !remoteRendererOrigin(origin) || !flat[origin] || used[origin] ||
			upstream[entry.Version] == "" || remote[entry.Version] != "" {
			return result, ErrIncompatible
		}
		used[origin], remote[entry.Version] = true, origin
	}
	if len(remote) != len(upstream) || len(flat) != len(used) {
		return result, ErrIncompatible
	}
	keyParts := []string{shell, version, desc.InstanceID, binding}
	if local {
		keyParts = append(keyParts, "local")
		if remote[version] != "" && !locals[upstream[version]] {
			result.Block = RendererTailnetFirst
		} else {
			for origin := range locals {
				result.Origins = append(result.Origins, origin)
			}
			slices.Sort(result.Origins)
		}
	} else {
		keyParts = append(keyParts, "remote", upstream[version])
		mapped := remote[version]
		if mapped == "" || originHostname(mapped) != originHostname(shell) {
			result.Block = RendererRemoteUnmapped
			result.OtherHost = mapped != ""
		} else {
			result.Origins = []string{mapped}
		}
	}
	key, _ := json.Marshal(append(append(keyParts, result.Block), result.Origins...))
	digest := sha256.Sum256(key)
	result.Key = hex.EncodeToString(digest[:])
	return result, nil
}

func originHostname(origin string) string {
	u, _ := url.Parse(origin)
	return u.Hostname()
}

func remoteRendererOrigin(origin string) bool {
	name := originHostname(origin)
	ip := net.ParseIP(name)
	return strings.HasPrefix(origin, "https://") && name != "localhost" && !strings.HasSuffix(name, ".localhost") &&
		(ip == nil || !ip.IsLoopback() && !ip.IsUnspecified())
}
