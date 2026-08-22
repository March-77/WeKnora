package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

var (
	// ErrPluginInstanceConflict covers both stale CAS input and a tenant/id
	// miss. Treating those alike avoids leaking whether another tenant owns an
	// instance id.
	ErrPluginInstanceConflict = errors.New("repository: plugin instance conflict")
	// ErrPluginCatalogRevisionNotFound means the requested immutable catalog
	// revision does not exist for the instance's plugin id.
	ErrPluginCatalogRevisionNotFound = errors.New("repository: plugin catalog revision not found")
	// ErrPluginDigestMismatch rejects instance rows whose caller-supplied
	// digest disagrees with the immutable catalog revision.
	ErrPluginDigestMismatch = errors.New("repository: plugin digest does not match catalog revision")
)

const (
	pluginEventDefaultLimit = 50
	pluginEventMaxLimit     = 200
)

type pluginRepository struct {
	db *gorm.DB
}

func NewPluginRepository(db *gorm.DB) interfaces.PluginRepository {
	return &pluginRepository{db: db}
}

// CreateCatalogRevision only inserts. The (plugin_id, revision) unique index
// rejects replacement, preserving every digest that may be needed by rollback.
func (r *pluginRepository) CreateCatalogRevision(
	ctx context.Context, catalog *types.PluginCatalog,
) error {
	return r.db.WithContext(ctx).Create(catalog).Error
}

func (r *pluginRepository) GetCatalogRevision(
	ctx context.Context, pluginID string, revision uint64,
) (*types.PluginCatalog, error) {
	var catalog types.PluginCatalog
	err := r.db.WithContext(ctx).
		Where("plugin_id = ? AND revision = ?", pluginID, revision).
		First(&catalog).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &catalog, nil
}

func (r *pluginRepository) GetLatestCatalogRevision(
	ctx context.Context, pluginID string,
) (*types.PluginCatalog, error) {
	var catalog types.PluginCatalog
	err := r.db.WithContext(ctx).
		Where("plugin_id = ?", pluginID).
		Order("revision DESC").
		First(&catalog).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &catalog, nil
}

func (r *pluginRepository) ListLatestCatalogs(
	ctx context.Context,
) ([]*types.PluginCatalog, error) {
	var catalogs []*types.PluginCatalog
	err := r.db.WithContext(ctx).
		Table("plugin_catalog AS catalog").
		Select("catalog.*").
		Joins(
			"JOIN (SELECT plugin_id, MAX(revision) AS revision FROM plugin_catalog GROUP BY plugin_id) AS latest " +
				"ON latest.plugin_id = catalog.plugin_id AND latest.revision = catalog.revision",
		).
		Order("catalog.plugin_id ASC").
		Find(&catalogs).Error
	return catalogs, err
}

func (r *pluginRepository) ListCatalogRevisions(
	ctx context.Context, pluginID string,
) ([]*types.PluginCatalog, error) {
	var catalogs []*types.PluginCatalog
	err := r.db.WithContext(ctx).
		Where("plugin_id = ?", pluginID).
		Order("revision DESC").
		Find(&catalogs).Error
	return catalogs, err
}

// CreateInstance validates the active digest against the selected immutable
// catalog row. This prevents a caller from smuggling an unregistered image
// under a valid revision number.
func (r *pluginRepository) CreateInstance(
	ctx context.Context, instance *types.PluginInstance,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var catalog types.PluginCatalog
		err := tx.
			Where("plugin_id = ? AND revision = ?", instance.PluginID, instance.CatalogRevision).
			First(&catalog).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrPluginCatalogRevisionNotFound
		}
		if err != nil {
			return err
		}
		if instance.ActiveDigest != "" && instance.ActiveDigest != catalog.ImageDigest {
			return ErrPluginDigestMismatch
		}
		instance.ActiveDigest = catalog.ImageDigest
		return tx.Create(instance).Error
	})
}

func (r *pluginRepository) GetInstance(
	ctx context.Context, tenantID uint64, id string,
) (*types.PluginInstance, error) {
	return r.getInstance(ctx, tenantID, "id = ?", id)
}

func (r *pluginRepository) GetInstanceByPluginID(
	ctx context.Context, tenantID uint64, pluginID string,
) (*types.PluginInstance, error) {
	return r.getInstance(ctx, tenantID, "plugin_id = ?", pluginID)
}

func (r *pluginRepository) GetInstanceByName(
	ctx context.Context, tenantID uint64, name string,
) (*types.PluginInstance, error) {
	return r.getInstance(ctx, tenantID, "name = ?", name)
}

func (r *pluginRepository) getInstance(
	ctx context.Context, tenantID uint64, predicate string, value any,
) (*types.PluginInstance, error) {
	var instance types.PluginInstance
	err := r.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Where(predicate, value).
		First(&instance).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &instance, nil
}

func (r *pluginRepository) ListInstances(
	ctx context.Context, tenantID uint64,
) ([]*types.PluginInstance, error) {
	var instances []*types.PluginInstance
	err := r.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Order("created_at ASC, id ASC").
		Find(&instances).Error
	return instances, err
}

func (r *pluginRepository) UpdateInstanceConfig(
	ctx context.Context, tenantID uint64, id string, config types.JSON,
) (bool, error) {
	if len(config) == 0 {
		config = types.JSON([]byte("{}"))
	}
	result := r.db.WithContext(ctx).
		Model(&types.PluginInstance{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(map[string]any{
			"config":     config,
			"generation": gorm.Expr("generation + ?", 1),
			"updated_at": time.Now(),
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (r *pluginRepository) CompareAndSwapInstanceState(
	ctx context.Context,
	tenantID uint64,
	id string,
	expected, next types.PluginInstanceState,
	statusMessage string,
) error {
	result := r.db.WithContext(ctx).
		Model(&types.PluginInstance{}).
		Where("tenant_id = ? AND id = ? AND state = ?", tenantID, id, expected).
		Updates(map[string]any{
			"state":          next,
			"status_message": statusMessage,
			"updated_at":     time.Now(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrPluginInstanceConflict
	}
	return nil
}

// UpdateInstanceRuntime persists one complete observation with a tenant/state
// CAS. A map is used instead of struct Updates so empty runtime refs and nil
// timestamps are written deliberately rather than omitted by GORM.
func (r *pluginRepository) UpdateInstanceRuntime(
	ctx context.Context,
	tenantID uint64,
	id string,
	expectedState types.PluginInstanceState,
	observation types.PluginRuntimeObservation,
) error {
	result := r.db.WithContext(ctx).
		Model(&types.PluginInstance{}).
		Where("tenant_id = ? AND id = ? AND state = ?", tenantID, id, expectedState).
		Updates(map[string]any{
			"state":               observation.State,
			"runtime_ref":         observation.RuntimeRef,
			"node_id":             observation.NodeID,
			"observed_generation": observation.ObservedGeneration,
			"status_message":      observation.StatusMessage,
			"last_health_at":      observation.LastHealthAt,
			"started_at":          observation.StartedAt,
			"stopped_at":          observation.StoppedAt,
			"updated_at":          time.Now(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrPluginInstanceConflict
	}
	return nil
}

// SwitchInstanceRevision is the durable traffic cut-over. Candidate startup
// and health checks happen before this call. The conditional update makes two
// concurrent upgrades mutually exclusive, while saving the old pair makes a
// rollback the same atomic operation in the opposite direction.
func (r *pluginRepository) SwitchInstanceRevision(
	ctx context.Context,
	tenantID uint64,
	id string,
	expectedRevision, nextRevision uint64,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var instance types.PluginInstance
		err := tx.
			Where("tenant_id = ? AND id = ? AND catalog_revision = ?", tenantID, id, expectedRevision).
			First(&instance).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrPluginInstanceConflict
		}
		if err != nil {
			return err
		}

		var next types.PluginCatalog
		err = tx.
			Where("plugin_id = ? AND revision = ?", instance.PluginID, nextRevision).
			First(&next).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrPluginCatalogRevisionNotFound
		}
		if err != nil {
			return err
		}

		result := tx.Model(&types.PluginInstance{}).
			Where(
				"tenant_id = ? AND id = ? AND plugin_id = ? AND catalog_revision = ?",
				tenantID, id, instance.PluginID, expectedRevision,
			).
			Updates(map[string]any{
				"previous_catalog_revision": instance.CatalogRevision,
				"previous_digest":           instance.ActiveDigest,
				"catalog_revision":          next.Revision,
				"active_digest":             next.ImageDigest,
				"generation":                gorm.Expr("generation + ?", 1),
				"updated_at":                time.Now(),
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrPluginInstanceConflict
		}
		return nil
	})
}

// AppendEvent is insert-only. PluginRepository intentionally provides no
// update or delete counterpart, preserving the lifecycle audit history.
func (r *pluginRepository) AppendEvent(ctx context.Context, event *types.PluginEvent) error {
	return r.db.WithContext(ctx).Create(event).Error
}

func (r *pluginRepository) ListEvents(
	ctx context.Context,
	tenantID uint64,
	query *interfaces.PluginEventQuery,
) ([]*types.PluginEvent, uint64, error) {
	q := interfaces.PluginEventQuery{}
	if query != nil {
		q = *query
	}
	if q.Limit <= 0 {
		q.Limit = pluginEventDefaultLimit
	}
	if q.Limit > pluginEventMaxLimit {
		q.Limit = pluginEventMaxLimit
	}

	db := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id > ?", tenantID, q.AfterID)
	if q.InstanceID != "" {
		db = db.Where("instance_id = ?", q.InstanceID)
	}
	if q.PluginID != "" {
		db = db.Where("plugin_id = ?", q.PluginID)
	}
	if q.Type != "" {
		db = db.Where("type = ?", q.Type)
	}

	var events []*types.PluginEvent
	if err := db.Order("id ASC").Limit(q.Limit).Find(&events).Error; err != nil {
		return nil, q.AfterID, err
	}
	nextCursor := q.AfterID
	if len(events) > 0 {
		nextCursor = events[len(events)-1].ID
	}
	return events, nextCursor, nil
}
