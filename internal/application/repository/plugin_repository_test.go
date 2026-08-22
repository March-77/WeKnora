package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newPluginRepositoryTestDB(t *testing.T) (*gorm.DB, interfaces.PluginRepository) {
	t.Helper()
	dsn := "file:" + uuid.NewString() + "?mode=memory&cache=shared&_foreign_keys=on"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.PluginCatalog{},
		&types.PluginInstance{},
		&types.PluginEvent{},
	))
	return db, NewPluginRepository(db)
}

func pluginCatalog(pluginID string, revision uint64, digest string) *types.PluginCatalog {
	return &types.PluginCatalog{
		PluginID:       pluginID,
		Revision:       revision,
		APIVersion:     "weknora.io/plugin/v1alpha1",
		Kind:           "DatasourcePlugin",
		ConnectorType:  "github",
		Name:           pluginID,
		Version:        "0.1.0",
		Image:          "registry.example/" + pluginID + "@" + digest,
		ImageDigest:    digest,
		ManifestDigest: "sha256:manifest-" + pluginID,
		ConfigSchema:   types.JSON(`{"type":"object"}`),
		CreatedBy:      "user-catalog-author",
	}
}

func pluginInstance(tenantID uint64, pluginID, name string, revision uint64) *types.PluginInstance {
	return &types.PluginInstance{
		TenantID:        tenantID,
		PluginID:        pluginID,
		Name:            name,
		CatalogRevision: revision,
	}
}

func TestPluginCatalogRevisionIsUniqueAndHistoryIsRetained(t *testing.T) {
	_, repo := newPluginRepositoryTestDB(t)
	ctx := context.Background()

	require.NoError(t, repo.CreateCatalogRevision(ctx, pluginCatalog("io.weknora.github", 1, "sha256:one")))
	require.Error(t, repo.CreateCatalogRevision(ctx, pluginCatalog("io.weknora.github", 1, "sha256:duplicate")))
	require.NoError(t, repo.CreateCatalogRevision(ctx, pluginCatalog("io.weknora.github", 2, "sha256:two")))
	// Revision numbers are scoped by plugin id, not globally.
	require.NoError(t, repo.CreateCatalogRevision(ctx, pluginCatalog("io.weknora.parser", 1, "sha256:parser")))

	revisions, err := repo.ListCatalogRevisions(ctx, "io.weknora.github")
	require.NoError(t, err)
	require.Len(t, revisions, 2)
	require.Equal(t, uint64(2), revisions[0].Revision)
	require.Equal(t, uint64(1), revisions[1].Revision)
	require.Equal(t, "sha256:one", revisions[1].ImageDigest)
	require.Equal(t, "github", revisions[1].ConnectorType)
	require.Equal(t, "sha256:manifest-io.weknora.github", revisions[1].ManifestDigest)
	require.JSONEq(t, `{"type":"object"}`, string(revisions[1].ConfigSchema))
	require.Equal(t, "user-catalog-author", revisions[1].CreatedBy)

	latest, err := repo.GetLatestCatalogRevision(ctx, "io.weknora.github")
	require.NoError(t, err)
	require.Equal(t, uint64(2), latest.Revision)
	latestCatalogs, err := repo.ListLatestCatalogs(ctx)
	require.NoError(t, err)
	require.Len(t, latestCatalogs, 2)
	require.Equal(t, "io.weknora.github", latestCatalogs[0].PluginID)
	require.Equal(t, uint64(2), latestCatalogs[0].Revision)
	require.Equal(t, "io.weknora.parser", latestCatalogs[1].PluginID)
	require.Equal(t, uint64(1), latestCatalogs[1].Revision)

	missing, err := repo.GetCatalogRevision(ctx, "missing", 1)
	require.NoError(t, err)
	require.Nil(t, missing)
}

func TestPluginInstancesAreTenantIsolatedAndUniquelyNamed(t *testing.T) {
	_, repo := newPluginRepositoryTestDB(t)
	ctx := context.Background()
	for _, pluginID := range []string{"io.weknora.github", "io.weknora.parser", "io.weknora.search"} {
		require.NoError(t, repo.CreateCatalogRevision(ctx, pluginCatalog(pluginID, 1, "sha256:"+pluginID)))
	}

	tenantOneGitHub := pluginInstance(1, "io.weknora.github", "github", 1)
	tenantTwoGitHub := pluginInstance(2, "io.weknora.github", "github", 1)
	tenantOneParser := pluginInstance(1, "io.weknora.parser", "parser", 1)
	require.NoError(t, repo.CreateInstance(ctx, tenantOneGitHub))
	require.NoError(t, repo.CreateInstance(ctx, tenantTwoGitHub))
	require.NoError(t, repo.CreateInstance(ctx, tenantOneParser))

	// Same plugin id cannot be activated twice in one tenant.
	require.Error(t, repo.CreateInstance(ctx,
		pluginInstance(1, "io.weknora.github", "github-copy", 1)))
	// Nor can two different plugins claim the same tenant-local display name.
	require.Error(t, repo.CreateInstance(ctx,
		pluginInstance(1, "io.weknora.search", "github", 1)))

	got, err := repo.GetInstance(ctx, 1, tenantOneGitHub.ID)
	require.NoError(t, err)
	require.Equal(t, "sha256:io.weknora.github", got.ActiveDigest)
	require.Equal(t, types.PluginInstanceStateInstalled, got.State)
	require.Equal(t, uint64(1), got.Generation)
	require.Zero(t, got.ObservedGeneration)

	foreign, err := repo.GetInstance(ctx, 2, tenantOneGitHub.ID)
	require.NoError(t, err)
	require.Nil(t, foreign)

	byPlugin, err := repo.GetInstanceByPluginID(ctx, 1, "io.weknora.github")
	require.NoError(t, err)
	require.Equal(t, tenantOneGitHub.ID, byPlugin.ID)
	byName, err := repo.GetInstanceByName(ctx, 1, "parser")
	require.NoError(t, err)
	require.Equal(t, tenantOneParser.ID, byName.ID)

	tenantOne, err := repo.ListInstances(ctx, 1)
	require.NoError(t, err)
	require.Len(t, tenantOne, 2)
	tenantTwo, err := repo.ListInstances(ctx, 2)
	require.NoError(t, err)
	require.Len(t, tenantTwo, 1)

	updated, err := repo.UpdateInstanceConfig(ctx, 2, tenantOneGitHub.ID, types.JSON(`{"safe":"setting"}`))
	require.NoError(t, err)
	require.False(t, updated)
	updated, err = repo.UpdateInstanceConfig(ctx, 1, tenantOneGitHub.ID, types.JSON(`{"safe":"setting"}`))
	require.NoError(t, err)
	require.True(t, updated)
	got, err = repo.GetInstance(ctx, 1, tenantOneGitHub.ID)
	require.NoError(t, err)
	require.Equal(t, uint64(2), got.Generation)
}

func TestPluginInstanceCreateRequiresCatalogDigest(t *testing.T) {
	_, repo := newPluginRepositoryTestDB(t)
	ctx := context.Background()

	missing := pluginInstance(1, "io.weknora.missing", "missing", 1)
	require.ErrorIs(t, repo.CreateInstance(ctx, missing), ErrPluginCatalogRevisionNotFound)

	require.NoError(t, repo.CreateCatalogRevision(ctx,
		pluginCatalog("io.weknora.github", 1, "sha256:registered")))
	mismatch := pluginInstance(1, "io.weknora.github", "github", 1)
	mismatch.ActiveDigest = "sha256:unregistered"
	require.ErrorIs(t, repo.CreateInstance(ctx, mismatch), ErrPluginDigestMismatch)
}

func TestPluginInstanceStateCASIsScopedAndRejectsStaleWriters(t *testing.T) {
	_, repo := newPluginRepositoryTestDB(t)
	ctx := context.Background()
	require.NoError(t, repo.CreateCatalogRevision(ctx,
		pluginCatalog("io.weknora.github", 1, "sha256:one")))
	instance := pluginInstance(7, "io.weknora.github", "github", 1)
	require.NoError(t, repo.CreateInstance(ctx, instance))

	require.NoError(t, repo.CompareAndSwapInstanceState(
		ctx, 7, instance.ID,
		types.PluginInstanceStateInstalled,
		types.PluginInstanceStateStarting,
		"starting candidate",
	))
	require.ErrorIs(t, repo.CompareAndSwapInstanceState(
		ctx, 7, instance.ID,
		types.PluginInstanceStateInstalled,
		types.PluginInstanceStateRunning,
		"stale writer",
	), ErrPluginInstanceConflict)
	require.ErrorIs(t, repo.CompareAndSwapInstanceState(
		ctx, 8, instance.ID,
		types.PluginInstanceStateStarting,
		types.PluginInstanceStateRunning,
		"wrong tenant",
	), ErrPluginInstanceConflict)

	got, err := repo.GetInstance(ctx, 7, instance.ID)
	require.NoError(t, err)
	require.Equal(t, types.PluginInstanceStateStarting, got.State)
	require.Equal(t, "starting candidate", got.StatusMessage)
}

func TestPluginInstanceRuntimeObservationCASIsExplicitAndTenantScoped(t *testing.T) {
	_, repo := newPluginRepositoryTestDB(t)
	ctx := context.Background()
	require.NoError(t, repo.CreateCatalogRevision(ctx,
		pluginCatalog("io.weknora.github", 1, "sha256:one")))
	instance := pluginInstance(17, "io.weknora.github", "github", 1)
	require.NoError(t, repo.CreateInstance(ctx, instance))

	startedAt := time.Date(2026, time.August, 22, 10, 0, 0, 0, time.UTC)
	healthAt := startedAt.Add(time.Minute)
	running := types.PluginRuntimeObservation{
		State:              types.PluginInstanceStateRunning,
		RuntimeRef:         "container://runtime-1",
		NodeID:             "worker-a",
		ObservedGeneration: 1,
		StatusMessage:      "healthy",
		LastHealthAt:       &healthAt,
		StartedAt:          &startedAt,
	}
	require.NoError(t, repo.UpdateInstanceRuntime(
		ctx, 17, instance.ID, types.PluginInstanceStateInstalled, running,
	))

	got, err := repo.GetInstance(ctx, 17, instance.ID)
	require.NoError(t, err)
	require.Equal(t, types.PluginInstanceStateRunning, got.State)
	require.Equal(t, "container://runtime-1", got.RuntimeRef)
	require.Equal(t, "worker-a", got.NodeID)
	require.Equal(t, uint64(1), got.Generation)
	require.Equal(t, uint64(1), got.ObservedGeneration)
	require.Equal(t, "healthy", got.StatusMessage)
	require.Equal(t, healthAt, *got.LastHealthAt)
	require.Equal(t, startedAt, *got.StartedAt)
	require.Nil(t, got.StoppedAt)

	stale := running
	stale.State = types.PluginInstanceStateDegraded
	stale.StatusMessage = "stale writer"
	require.ErrorIs(t, repo.UpdateInstanceRuntime(
		ctx, 17, instance.ID, types.PluginInstanceStateInstalled, stale,
	), ErrPluginInstanceConflict)
	require.ErrorIs(t, repo.UpdateInstanceRuntime(
		ctx, 18, instance.ID, types.PluginInstanceStateRunning, stale,
	), ErrPluginInstanceConflict)

	stoppedAt := healthAt.Add(time.Minute)
	stopped := types.PluginRuntimeObservation{
		State:              types.PluginInstanceStateStopped,
		ObservedGeneration: 1,
		StatusMessage:      "stopped cleanly",
		StoppedAt:          &stoppedAt,
	}
	require.NoError(t, repo.UpdateInstanceRuntime(
		ctx, 17, instance.ID, types.PluginInstanceStateRunning, stopped,
	))
	got, err = repo.GetInstance(ctx, 17, instance.ID)
	require.NoError(t, err)
	require.Equal(t, types.PluginInstanceStateStopped, got.State)
	require.Empty(t, got.RuntimeRef)
	require.Empty(t, got.NodeID)
	require.Nil(t, got.LastHealthAt)
	require.Nil(t, got.StartedAt)
	require.Equal(t, stoppedAt, *got.StoppedAt)
	require.Equal(t, "stopped cleanly", got.StatusMessage)
}

func TestPluginInstanceRevisionSwitchAndRollbackAreAtomic(t *testing.T) {
	_, repo := newPluginRepositoryTestDB(t)
	ctx := context.Background()
	for revision, digest := range map[uint64]string{
		1: "sha256:one",
		2: "sha256:two",
	} {
		require.NoError(t, repo.CreateCatalogRevision(ctx,
			pluginCatalog("io.weknora.github", revision, digest)))
	}
	instance := pluginInstance(11, "io.weknora.github", "github", 1)
	require.NoError(t, repo.CreateInstance(ctx, instance))

	require.NoError(t, repo.SwitchInstanceRevision(ctx, 11, instance.ID, 1, 2))
	got, err := repo.GetInstance(ctx, 11, instance.ID)
	require.NoError(t, err)
	require.Equal(t, uint64(2), got.CatalogRevision)
	require.Equal(t, "sha256:two", got.ActiveDigest)
	require.Equal(t, uint64(2), got.Generation)
	require.Zero(t, got.ObservedGeneration)
	require.NotNil(t, got.PreviousCatalogRevision)
	require.Equal(t, uint64(1), *got.PreviousCatalogRevision)
	require.Equal(t, "sha256:one", got.PreviousDigest)

	// A stale cut-over cannot overwrite the winner.
	require.ErrorIs(t, repo.SwitchInstanceRevision(ctx, 11, instance.ID, 1, 2), ErrPluginInstanceConflict)
	// The retained revision supports an atomic rollback with the same primitive.
	require.NoError(t, repo.SwitchInstanceRevision(ctx, 11, instance.ID, 2, 1))
	got, err = repo.GetInstance(ctx, 11, instance.ID)
	require.NoError(t, err)
	require.Equal(t, uint64(1), got.CatalogRevision)
	require.Equal(t, "sha256:one", got.ActiveDigest)
	require.Equal(t, uint64(3), got.Generation)
	require.Equal(t, uint64(2), *got.PreviousCatalogRevision)
	require.Equal(t, "sha256:two", got.PreviousDigest)

	require.ErrorIs(t, repo.SwitchInstanceRevision(ctx, 11, instance.ID, 1, 99),
		ErrPluginCatalogRevisionNotFound)
	unchanged, err := repo.GetInstance(ctx, 11, instance.ID)
	require.NoError(t, err)
	require.Equal(t, uint64(1), unchanged.CatalogRevision)
}

func TestPluginEventsUseTenantScopedForwardCursor(t *testing.T) {
	_, repo := newPluginRepositoryTestDB(t)
	ctx := context.Background()

	eventOne := &types.PluginEvent{
		TenantID: 1, InstanceID: "instance-a", PluginID: "io.weknora.github",
		Type: types.PluginEventInstalled,
	}
	foreignEvent := &types.PluginEvent{
		TenantID: 2, InstanceID: "instance-a", PluginID: "io.weknora.github",
		Type: types.PluginEventInstalled,
	}
	eventTwo := &types.PluginEvent{
		TenantID: 1, InstanceID: "instance-a", PluginID: "io.weknora.github",
		Type: types.PluginEventStarted,
	}
	eventThree := &types.PluginEvent{
		TenantID: 1, InstanceID: "instance-b", PluginID: "io.weknora.parser",
		Type: types.PluginEventHealthChanged,
	}
	for _, event := range []*types.PluginEvent{eventOne, foreignEvent, eventTwo, eventThree} {
		require.NoError(t, repo.AppendEvent(ctx, event))
	}

	firstPage, cursor, err := repo.ListEvents(ctx, 1, &interfaces.PluginEventQuery{Limit: 2})
	require.NoError(t, err)
	require.Len(t, firstPage, 2)
	require.Equal(t, eventOne.ID, firstPage[0].ID)
	require.Equal(t, eventTwo.ID, firstPage[1].ID)
	require.Equal(t, eventTwo.ID, cursor)

	secondPage, cursor, err := repo.ListEvents(ctx, 1, &interfaces.PluginEventQuery{
		AfterID: cursor,
		Limit:   2,
	})
	require.NoError(t, err)
	require.Len(t, secondPage, 1)
	require.Equal(t, eventThree.ID, secondPage[0].ID)
	require.Equal(t, eventThree.ID, cursor)

	empty, sameCursor, err := repo.ListEvents(ctx, 1, &interfaces.PluginEventQuery{
		AfterID: cursor,
		Limit:   2,
	})
	require.NoError(t, err)
	require.Empty(t, empty)
	require.Equal(t, cursor, sameCursor)

	filtered, _, err := repo.ListEvents(ctx, 1, &interfaces.PluginEventQuery{
		InstanceID: "instance-a",
		Type:       types.PluginEventStarted,
	})
	require.NoError(t, err)
	require.Len(t, filtered, 1)
	require.Equal(t, eventTwo.ID, filtered[0].ID)

	tenantTwo, _, err := repo.ListEvents(ctx, 2, nil)
	require.NoError(t, err)
	require.Len(t, tenantTwo, 1)
	require.Equal(t, foreignEvent.ID, tenantTwo[0].ID)
}
