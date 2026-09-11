package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

type modelCallRepository struct {
	db *gorm.DB
}

func NewModelCallRepository(db *gorm.DB) interfaces.ModelCallRepository {
	return &modelCallRepository{db: db}
}

func (r *modelCallRepository) CreateBatch(ctx context.Context, entries []*types.ModelCallLedger) error {
	if len(entries) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).CreateInBatches(entries, len(entries)).Error
}

const modelCallListLimitMax = 200

func (r *modelCallRepository) List(
	ctx context.Context, tenantID uint64, filter types.ModelCallFilter,
) ([]*types.ModelCallLedger, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > modelCallListLimitMax {
		limit = modelCallListLimitMax
	}
	var rows []*types.ModelCallLedger
	err := applyModelCallFilter(r.db.WithContext(ctx), tenantID, filter).
		Order("created_at DESC, id DESC").
		Offset(max(0, filter.Offset)).
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

func (r *modelCallRepository) Count(
	ctx context.Context, tenantID uint64, filter types.ModelCallFilter,
) (int64, error) {
	var count int64
	err := applyModelCallFilter(r.db.WithContext(ctx), tenantID, filter).Count(&count).Error
	return count, err
}

func (r *modelCallRepository) ListForSummary(
	ctx context.Context, tenantID uint64, filter types.ModelCallFilter, maxRows int,
) ([]*types.ModelCallLedger, error) {
	if maxRows <= 0 {
		return nil, interfaces.ErrModelCallSummaryTooLarge
	}
	var rows []*types.ModelCallLedger
	err := applyModelCallFilter(r.db.WithContext(ctx), tenantID, filter).
		Select("model_id", "model_name", "purpose", "call_type", "currency", "outcome", "cost_status", "provider_requests",
			"provider_cache_status", "app_cache_hits", "app_cache_misses",
			"prompt_tokens", "completion_tokens", "total_tokens", "embedding_tokens",
			"estimated_cost_nanos", "duration_ms", "created_at").
		Order("created_at ASC, id ASC").
		Limit(maxRows + 1).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) > maxRows {
		return nil, interfaces.ErrModelCallSummaryTooLarge
	}
	return rows, nil
}

func applyModelCallFilter(db *gorm.DB, tenantID uint64, filter types.ModelCallFilter) *gorm.DB {
	db = db.Model(&types.ModelCallLedger{}).Where("tenant_id = ?", tenantID)
	if !filter.From.IsZero() {
		db = db.Where("created_at >= ?", filter.From)
	}
	if !filter.To.IsZero() {
		db = db.Where("created_at < ?", filter.To)
	}
	if !filter.After.IsZero() {
		db = db.Where("created_at < ?", filter.After)
	}
	if filter.ModelID != "" {
		db = db.Where("model_id = ?", filter.ModelID)
	}
	if filter.Purpose != "" {
		db = db.Where("purpose = ?", filter.Purpose)
	}
	if filter.CallType != "" {
		db = db.Where("call_type = ?", filter.CallType)
	}
	if filter.Provider != "" {
		db = db.Where("provider = ?", filter.Provider)
	}
	if filter.RunID != "" {
		db = db.Where("run_id = ?", filter.RunID)
	}
	if filter.CaseID != "" {
		db = db.Where("case_id = ?", filter.CaseID)
	}
	if filter.RequestID != "" {
		db = db.Where("request_id = ?", filter.RequestID)
	}
	if filter.Outcome != "" {
		db = db.Where("outcome = ?", filter.Outcome)
	}
	if filter.CacheStatus != "" {
		db = db.Where("provider_cache_status = ?", filter.CacheStatus)
	}
	return db
}

func (r *modelCallRepository) CreatePriceVersion(ctx context.Context, price *types.ModelPriceVersion) error {
	return r.db.WithContext(ctx).Create(price).Error
}

func (r *modelCallRepository) ListPriceVersions(
	ctx context.Context, tenantID uint64, modelID string,
) ([]*types.ModelPriceVersion, error) {
	var rows []*types.ModelPriceVersion
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND model_id = ?", tenantID, modelID).
		Order("effective_from DESC, created_at DESC").
		Find(&rows).Error
	return rows, err
}

func (r *modelCallRepository) ResolvePriceVersion(
	ctx context.Context, tenantID uint64, modelID string, at time.Time,
) (*types.ModelPriceVersion, error) {
	if at.IsZero() {
		at = time.Now()
	}
	var row types.ModelPriceVersion
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND model_id = ? AND effective_from <= ?", tenantID, modelID, at).
		Order("effective_from DESC, created_at DESC").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *modelCallRepository) ListEffectivePriceVersionsForStartup(
	ctx context.Context, at time.Time,
) ([]*types.ModelPriceVersion, error) {
	if at.IsZero() {
		at = time.Now()
	}
	var versions []*types.ModelPriceVersion
	if err := r.db.WithContext(ctx).
		Where("effective_from <= ?", at).
		Order("tenant_id ASC, model_id ASC, effective_from DESC, created_at DESC").
		Find(&versions).Error; err != nil {
		return nil, err
	}
	latest := make([]*types.ModelPriceVersion, 0, len(versions))
	seen := make(map[string]struct{}, len(versions))
	for _, version := range versions {
		key := fmt.Sprintf("%d\x00%s", version.TenantID, version.ModelID)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		latest = append(latest, version)
	}
	return latest, nil
}
