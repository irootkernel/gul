//go:build !darwin

package gateway

import "context"

func writeOwner(string, int) error                { return ErrIdentity }
func settleOrphans(context.Context, string) error { return ErrIdentity }
