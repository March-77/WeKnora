package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// PluginEventQuery is a forward-only polling cursor. Rows are returned in id
// order with id > AfterID. A zero AfterID starts at the oldest retained event;
// Limit is defaulted and capped by the repository.
type PluginEventQuery struct {
	AfterID    uint64
	Limit      int
	InstanceID string
	PluginID   string
	Type       types.PluginEventType
}

// PluginRepository owns the durable KnoraPlug control-plane state.
//
// Catalog revisions and events are immutable: the interface deliberately has
// no update/delete methods for either. All instance reads and mutations take a
// tenant id, making cross-tenant access difficult to express accidentally.
type PluginRepository interface {
	CreateCatalogRevision(ctx context.Context, catalog *types.PluginCatalog) error
	GetCatalogRevision(ctx context.Context, pluginID string, revision uint64) (*types.PluginCatalog, error)
	GetLatestCatalogRevision(ctx context.Context, pluginID string) (*types.PluginCatalog, error)
	// ListLatestCatalogs returns exactly one (highest revision) row per
	// plugin_id, ordered by plugin_id for deterministic startup recovery.
	ListLatestCatalogs(ctx context.Context) ([]*types.PluginCatalog, error)
	ListCatalogRevisions(ctx context.Context, pluginID string) ([]*types.PluginCatalog, error)

	CreateInstance(ctx context.Context, instance *types.PluginInstance) error
	GetInstance(ctx context.Context, tenantID uint64, id string) (*types.PluginInstance, error)
	GetInstanceByPluginID(ctx context.Context, tenantID uint64, pluginID string) (*types.PluginInstance, error)
	GetInstanceByName(ctx context.Context, tenantID uint64, name string) (*types.PluginInstance, error)
	ListInstances(ctx context.Context, tenantID uint64) ([]*types.PluginInstance, error)
	// UpdateInstanceConfig persists validated, non-secret settings. Credentials
	// are injected by the runtime and must never be passed in config.
	UpdateInstanceConfig(ctx context.Context, tenantID uint64, id string, config types.JSON) (bool, error)
	// CompareAndSwapInstanceState changes state only if the current state still
	// equals expected. A stale state or a tenant/id miss returns the repository
	// conflict sentinel.
	CompareAndSwapInstanceState(
		ctx context.Context,
		tenantID uint64,
		id string,
		expected, next types.PluginInstanceState,
		statusMessage string,
	) error
	// UpdateInstanceRuntime records a complete runtime observation only while
	// the durable state still equals expectedState. Implementations explicitly
	// write zero and nil observation values so stale runtime ownership and
	// timestamps can be cleared during stop/replacement.
	UpdateInstanceRuntime(
		ctx context.Context,
		tenantID uint64,
		id string,
		expectedState types.PluginInstanceState,
		observation types.PluginRuntimeObservation,
	) error
	// SwitchInstanceRevision atomically moves the active catalog revision and
	// digest after the runtime has health-checked the candidate. The prior pair
	// is retained on the instance, and the same method can switch back for a
	// rollback. expectedRevision provides the cut-over CAS.
	SwitchInstanceRevision(
		ctx context.Context,
		tenantID uint64,
		id string,
		expectedRevision, nextRevision uint64,
	) error

	AppendEvent(ctx context.Context, event *types.PluginEvent) error
	// ListEvents returns events plus the next polling cursor. When no row is
	// returned, nextCursor equals the caller's AfterID.
	ListEvents(
		ctx context.Context,
		tenantID uint64,
		query *PluginEventQuery,
	) (events []*types.PluginEvent, nextCursor uint64, err error)
}
