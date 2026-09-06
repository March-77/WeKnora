package modelcall

import (
	"context"
	"errors"
)

// BudgetGuard reserves capacity before an upstream operation. Unlike the
// observability recorder, budget failures must stop the operation.
type BudgetGuard func(context.Context, string, int64, int64) error

type budgetKey struct{}

// WithBudgetGuard carries a fail-closed guard through indexing and generation.
func WithBudgetGuard(ctx context.Context, guard BudgetGuard) context.Context {
	return context.WithValue(ctx, budgetKey{}, guard)
}

// Reserve checks a bound on serialized input bytes and maximum output tokens.
// Ordinary application traffic without an evaluation scope is unchanged.
func Reserve(ctx context.Context, modelID string, inputBytes, outputTokens int64) error {
	if guard, ok := ctx.Value(budgetKey{}).(BudgetGuard); ok {
		err := guard(ctx, modelID, inputBytes, outputTokens)
		if err != nil {
			RecordEvidenceFailure(ctx, err)
		}
		return err
	}
	if EvalScopeFromContext(ctx).RunID != "" {
		return errors.New("evaluation provider call has no budget guard")
	}
	return nil
}

type cacheBypassKey struct{}
type cacheNamespaceKey struct{}

// WithEmbeddingCacheNamespace isolates experimental cold/warm cache state.
func WithEmbeddingCacheNamespace(ctx context.Context, namespace string) context.Context {
	return context.WithValue(ctx, cacheNamespaceKey{}, namespace)
}

func EmbeddingCacheNamespace(ctx context.Context) string {
	value, _ := ctx.Value(cacheNamespaceKey{}).(string)
	return value
}

// WithEmbeddingCacheBypass enables the explicit uncached experimental arm.
func WithEmbeddingCacheBypass(ctx context.Context, bypass bool) context.Context {
	return context.WithValue(ctx, cacheBypassKey{}, bypass)
}

func EmbeddingCacheBypassed(ctx context.Context) bool {
	bypass, _ := ctx.Value(cacheBypassKey{}).(bool)
	return bypass
}
