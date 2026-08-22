package types

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCallerTenantIDFallsBackToRequestTenant(t *testing.T) {
	ctx := context.WithValue(context.Background(), TenantIDContextKey, uint64(7))

	got, ok := CallerTenantIDFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, uint64(7), got)
}

func TestCallerTenantIDSurvivesEffectiveTenantRewrite(t *testing.T) {
	ctx := WithCallerTenantID(context.Background(), 7)
	ctx = context.WithValue(ctx, TenantIDContextKey, uint64(99))

	caller, ok := CallerTenantIDFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, uint64(7), caller)
	effective, ok := TenantIDFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, uint64(99), effective)
}

func TestWithCallerTenantIDIgnoresZero(t *testing.T) {
	ctx := context.WithValue(context.Background(), TenantIDContextKey, uint64(7))
	ctx = WithCallerTenantID(ctx, 0)

	got, ok := CallerTenantIDFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, uint64(7), got)
}

func TestCallerTenantIDSurvivesDetachedContext(t *testing.T) {
	clone, declared := ContextCloneDecision(CallerTenantIDContextKey)
	require.True(t, declared)
	require.True(t, clone, "background learning and memory writes must retain caller ownership")
}
