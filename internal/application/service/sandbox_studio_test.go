package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

type studioSessionStub struct {
	session *types.Session
	err     error
}

func (s studioSessionStub) GetOwnedSession(context.Context, string) (*types.Session, error) {
	return s.session, s.err
}

type studioCatalogStub struct {
	tenantID uint64
	rows     []*types.TenantSandboxConfigEntity
}

func (s *studioCatalogStub) List(_ context.Context, tenantID uint64) ([]*types.TenantSandboxConfigEntity, error) {
	s.tenantID = tenantID
	return s.rows, nil
}

func TestSandboxStudioBackendCatalogOnlyExposesEnabledRemoteConfigs(t *testing.T) {
	t.Parallel()
	now := time.Now()
	catalog := &studioCatalogStub{rows: []*types.TenantSandboxConfigEntity{
		{ID: "cube", Name: "B Cube", SandboxType: "cube", Config: &types.TenantSandboxConfig{Studio: &types.SandboxStudioConfig{Enabled: true}}},
		{ID: "e2b", Name: "A E2B", SandboxType: "e2b", Config: &types.TenantSandboxConfig{Studio: &types.SandboxStudioConfig{Enabled: true}}},
		{ID: "disabled", Name: "Disabled", SandboxType: "cube", Config: &types.TenantSandboxConfig{Studio: &types.SandboxStudioConfig{Enabled: false}}},
		{ID: "local", Name: "Local", SandboxType: "local", Config: &types.TenantSandboxConfig{Studio: &types.SandboxStudioConfig{Enabled: true}}},
		{ID: "cordoned", Name: "C Cordoned", SandboxType: "cube", CordonedAt: &now, Config: &types.TenantSandboxConfig{Studio: &types.SandboxStudioConfig{Enabled: true}}},
	}}
	service := NewSandboxStudioService(SandboxStudioServiceDeps{ConfigCatalog: catalog})
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	options, err := service.listStudioBackends(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.tenantID != 42 || len(options) != 3 {
		t.Fatalf("tenant=%d options=%+v", catalog.tenantID, options)
	}
	if options[0].ID != "e2b" || options[1].ID != "cube" || options[2].ID != "cordoned" {
		t.Fatalf("options are not stable/name-sorted: %+v", options)
	}
	if options[2].Available || options[2].Reason == "" {
		t.Fatalf("cordoned option=%+v", options[2])
	}
}

func TestSandboxStudioCapabilitiesRejectsSessionFromAnotherTenant(t *testing.T) {
	t.Parallel()
	service := NewSandboxStudioService(SandboxStudioServiceDeps{
		Sessions: studioSessionStub{session: &types.Session{ID: "foreign", TenantID: 9, UserID: "other"}},
	})
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(8))
	_, err := service.Capabilities(ctx, "foreign", "")
	if !errors.Is(err, ErrSandboxStudioIdentityMissing) {
		t.Fatalf("cross-tenant capabilities error=%v", err)
	}
}
