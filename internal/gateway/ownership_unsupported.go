//go:build !darwin

package gateway

import "context"

func publishRuntimeImage(string, string) error                    { return ErrIdentity }
func writeOwner(string, int) error                                { return ErrIdentity }
func writeOwnerForDigest(string, int, string) error               { return ErrIdentity }
func settleOrphans(context.Context, string) error                 { return ErrIdentity }
func settleSelectedOrphans(context.Context, string, string) error { return ErrIdentity }
