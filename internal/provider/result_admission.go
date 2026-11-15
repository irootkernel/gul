package provider

import (
	"context"
	"errors"
)

var ErrResultReadReplaced = errors.New("result read server instance changed")

type resultReadInstanceKey struct{}

// ResultReadContext binds a result read to its admitted server instance.
func ResultReadContext(ctx context.Context, instance string) context.Context {
	return context.WithValue(ctx, resultReadInstanceKey{}, instance)
}

func ResultReadInstance(ctx context.Context) string {
	instance, _ := ctx.Value(resultReadInstanceKey{}).(string)
	return instance
}

func CheckResultReadInstance(ctx context.Context, instance string) error {
	if expected := ResultReadInstance(ctx); expected != "" && expected != instance {
		return ErrResultReadReplaced
	}
	return nil
}
