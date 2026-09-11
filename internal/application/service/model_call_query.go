package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

const (
	modelCallSummaryMaxRange = 31 * 24 * time.Hour
	modelCallSummaryMaxRows  = 100_000
)

type modelCallQueryService struct {
	repo interfaces.ModelCallRepository
	now  func() time.Time
}

func (s *modelCallQueryService) CreatePriceVersion(
	ctx context.Context, tenantID uint64, price *types.ModelPriceVersion,
) error {
	if price != nil {
		price.ModelID = strings.TrimSpace(price.ModelID)
		price.Version = strings.TrimSpace(price.Version)
		price.Currency = strings.ToUpper(strings.TrimSpace(price.Currency))
	}
	if tenantID == 0 || price == nil || price.ModelID == "" || price.Version == "" || price.Currency == "" {
		return errors.New("tenant_id, model_id, version and currency are required")
	}
	var rates []modelcall.PriceRate
	if err := json.Unmarshal(price.Rates, &rates); err != nil {
		return fmt.Errorf("decode price rates: %w", err)
	}
	if len(rates) == 0 {
		return errors.New("at least one price rate is required")
	}
	snapshot := modelcall.PriceSnapshot{Version: price.Version, Currency: price.Currency, Rates: rates}
	quantities := make(map[modelcall.Meter]int64, len(rates))
	for _, rate := range rates {
		quantities[rate.Meter] = 1
	}
	if _, _, err := snapshot.Estimate(quantities); err != nil {
		return err
	}
	if price.EffectiveFrom.IsZero() {
		price.EffectiveFrom = s.now().UTC()
	}
	if price.EffectiveFrom.After(s.now()) {
		return errors.New("future effective_from is not supported; publish the version when it becomes effective")
	}
	price.ID = uuid.NewString()
	price.TenantID = tenantID
	price.CreatedAt = s.now().UTC()
	if err := s.repo.CreatePriceVersion(ctx, price); err != nil {
		return err
	}
	if !price.EffectiveFrom.After(s.now()) {
		modelcall.SetPriceSnapshot(tenantID, price.ModelID, snapshot)
	}
	return nil
}

func (s *modelCallQueryService) ListPriceVersions(
	ctx context.Context, tenantID uint64, modelID string,
) ([]*types.ModelPriceVersion, error) {
	if tenantID == 0 || strings.TrimSpace(modelID) == "" {
		return nil, errors.New("tenant id and model_id are required")
	}
	return s.repo.ListPriceVersions(ctx, tenantID, strings.TrimSpace(modelID))
}

func NewModelCallQueryService(repo interfaces.ModelCallRepository) interfaces.ModelCallQueryService {
	return &modelCallQueryService{repo: repo, now: time.Now}
}

func (s *modelCallQueryService) List(
	ctx context.Context, tenantID uint64, filter types.ModelCallFilter,
) ([]*types.ModelCallLedger, error) {
	if tenantID == 0 {
		return nil, errors.New("tenant id is required")
	}
	if s == nil || s.repo == nil {
		return nil, errors.New("model call repository is unavailable")
	}
	return s.repo.List(ctx, tenantID, filter)
}

func (s *modelCallQueryService) Count(
	ctx context.Context, tenantID uint64, filter types.ModelCallFilter,
) (int64, error) {
	if tenantID == 0 {
		return 0, errors.New("tenant id is required")
	}
	if s == nil || s.repo == nil {
		return 0, errors.New("model call repository is unavailable")
	}
	return s.repo.Count(ctx, tenantID, filter)
}

func (s *modelCallQueryService) Summary(
	ctx context.Context,
	tenantID uint64,
	filter types.ModelCallFilter,
	bucket types.ModelCallSummaryBucket,
) ([]types.ModelCallSummary, error) {
	if tenantID == 0 {
		return nil, errors.New("tenant id is required")
	}
	if s == nil || s.repo == nil {
		return nil, errors.New("model call repository is unavailable")
	}
	if bucket != types.ModelCallSummaryNone && bucket != types.ModelCallSummaryHour && bucket != types.ModelCallSummaryDay {
		return nil, fmt.Errorf("unsupported model call summary bucket %q", bucket)
	}
	now := s.now().UTC()
	if filter.To.IsZero() {
		filter.To = now
	}
	if filter.From.IsZero() {
		filter.From = filter.To.Add(-24 * time.Hour)
	}
	if !filter.From.Before(filter.To) {
		return nil, errors.New("model call summary from must be before to")
	}
	if filter.To.Sub(filter.From) > modelCallSummaryMaxRange {
		return nil, fmt.Errorf("model call summary range exceeds %s", modelCallSummaryMaxRange)
	}

	rows, err := s.repo.ListForSummary(ctx, tenantID, filter, modelCallSummaryMaxRows)
	if err != nil {
		return nil, err
	}
	type summaryKey struct {
		bucketStart time.Time
		modelID     string
		modelName   string
		purpose     string
		callType    string
		currency    string
	}
	type aggregate struct {
		summary   types.ModelCallSummary
		durations []int64
	}
	aggregates := make(map[summaryKey]*aggregate)
	for _, row := range rows {
		if row == nil {
			continue
		}
		key := summaryKey{
			bucketStart: modelCallBucketStart(row.CreatedAt, bucket),
			modelID:     row.ModelID, modelName: row.ModelName, purpose: row.Purpose,
			callType: row.CallType, currency: row.Currency,
		}
		agg := aggregates[key]
		if agg == nil {
			agg = &aggregate{summary: types.ModelCallSummary{
				BucketStart: key.bucketStart, ModelID: key.modelID, ModelName: key.modelName,
				Purpose: key.purpose, CallType: key.callType, Currency: key.currency,
			}}
			aggregates[key] = agg
		}
		agg.summary.Calls++
		agg.summary.ProviderRequests += row.ProviderRequests
		if row.CostStatus != "priced_reported" && row.CostStatus != "priced_estimated" {
			agg.summary.UnpricedCalls++
		}
		if row.Outcome != "success" {
			agg.summary.Errors++
		}
		switch row.ProviderCacheStatus {
		case "hit":
			agg.summary.ProviderCacheHits++
			agg.summary.ProviderCacheKnown++
		case "miss":
			agg.summary.ProviderCacheKnown++
		}
		agg.summary.AppCacheHits = saturatingAdd(agg.summary.AppCacheHits, row.AppCacheHits)
		agg.summary.AppCacheMisses = saturatingAdd(agg.summary.AppCacheMisses, row.AppCacheMisses)
		agg.summary.PromptTokens = saturatingAdd(agg.summary.PromptTokens, row.PromptTokens)
		agg.summary.CompletionTokens = saturatingAdd(agg.summary.CompletionTokens, row.CompletionTokens)
		agg.summary.TotalTokens = saturatingAdd(agg.summary.TotalTokens, row.TotalTokens)
		agg.summary.EmbeddingTokens = saturatingAdd(agg.summary.EmbeddingTokens, row.EmbeddingTokens)
		agg.summary.EstimatedCostNanos = saturatingAdd(agg.summary.EstimatedCostNanos, row.EstimatedCostNanos)
		agg.durations = append(agg.durations, maxInt64(0, row.DurationMS))
	}

	result := make([]types.ModelCallSummary, 0, len(aggregates))
	for _, agg := range aggregates {
		sort.Slice(agg.durations, func(i, j int) bool { return agg.durations[i] < agg.durations[j] })
		if len(agg.durations) > 0 {
			index := (95*len(agg.durations)+99)/100 - 1
			agg.summary.DurationP95MS = agg.durations[index]
		}
		result = append(result, agg.summary)
	}
	sort.Slice(result, func(i, j int) bool {
		left, right := result[i], result[j]
		if !left.BucketStart.Equal(right.BucketStart) {
			return left.BucketStart.Before(right.BucketStart)
		}
		if left.ModelID != right.ModelID {
			return left.ModelID < right.ModelID
		}
		if left.Purpose != right.Purpose {
			return left.Purpose < right.Purpose
		}
		if left.CallType != right.CallType {
			return left.CallType < right.CallType
		}
		return left.Currency < right.Currency
	})
	return result, nil
}

func modelCallBucketStart(value time.Time, bucket types.ModelCallSummaryBucket) time.Time {
	value = value.UTC()
	switch bucket {
	case types.ModelCallSummaryHour:
		return value.Truncate(time.Hour)
	case types.ModelCallSummaryDay:
		return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
	default:
		return time.Time{}
	}
}

func saturatingAdd(left, right int64) int64 {
	if right > 0 && left > math.MaxInt64-right {
		return math.MaxInt64
	}
	if right < 0 && left < math.MinInt64-right {
		return math.MinInt64
	}
	return left + right
}
