package domain

import "regexp"

// HaepariID matches the identifier grammar Haepari v0.1.1 accepts for
// resource, Job and lock identities.
var HaepariID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// HaepariCarrierEnvironment lists the Haepari context carriers Gul never
// passes on (GUL-COCKPIT §4.6, Interface Set §9 I7). It is the only list of
// these names.
var HaepariCarrierEnvironment = []string{"HAEPARI_PARENT_CONTEXT", "HAEPARI_LOCK_GRANT"}
