package memory

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestResolveScopeUsesImmutableCallerTenant(t *testing.T) {
	ctx := types.WithCallerTenantID(context.Background(), 7)
	ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(99))
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "alice"})

	scope, err := ResolveScope(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(7), scope.TenantID)
	require.Equal(t, "web_user:alice", scope.SubjectID)
}

func TestResolveScopeFallsBackForTrustedBackgroundContext(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalIMUser, ID: "bot-user"})

	scope, err := ResolveScope(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(11), scope.TenantID)
	require.Equal(t, "im_user:bot-user", scope.SubjectID)
}
