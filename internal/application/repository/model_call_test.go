package repository

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupModelCallRepository(t *testing.T) interfaces.ModelCallRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&types.ModelCallLedger{}, &types.ModelPriceVersion{}); err != nil {
		t.Fatalf("auto migrate model calls: %v", err)
	}
	return NewModelCallRepository(db)
}

func TestModelCallRepositoryScopesAndFilters(t *testing.T) {
	repo := setupModelCallRepository(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	rows := []*types.ModelCallLedger{
		{ID: uuid.NewString(), TenantID: 7, ModelID: "m1", Purpose: "retrieval_query", CallType: "embedding", UsageSource: "unknown", ProviderCacheStatus: "unreported", Outcome: "success", CostStatus: "unpriced", CreatedAt: now.Add(-3 * time.Minute)},
		{ID: uuid.NewString(), TenantID: 7, ModelID: "m2", Purpose: "agent_round", CallType: "chat", UsageSource: "reported", ProviderCacheStatus: "hit", Outcome: "success", CostStatus: "priced_reported", CreatedAt: now.Add(-2 * time.Minute)},
		{ID: uuid.NewString(), TenantID: 8, ModelID: "m1", Purpose: "retrieval_query", CallType: "embedding", UsageSource: "unknown", ProviderCacheStatus: "unreported", Outcome: "success", CostStatus: "unpriced", CreatedAt: now.Add(-time.Minute)},
	}
	if err := repo.CreateBatch(ctx, rows); err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}
	got, err := repo.List(ctx, 7, types.ModelCallFilter{CallType: "embedding", From: now.Add(-10 * time.Minute), To: now})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 1 || got[0].TenantID != 7 || got[0].ModelID != "m1" {
		t.Fatalf("unexpected scoped rows: %+v", got)
	}
	_, err = repo.ListForSummary(ctx, 7, types.ModelCallFilter{}, 1)
	if !errors.Is(err, interfaces.ErrModelCallSummaryTooLarge) {
		t.Fatalf("summary limit err=%v", err)
	}
	embedding := &types.ModelCallLedger{ID: uuid.NewString(), TenantID: 99, CallType: "embedding", EmbeddingTokens: 25, CreatedAt: now}
	if err := repo.CreateBatch(ctx, []*types.ModelCallLedger{embedding}); err != nil {
		t.Fatal(err)
	}
	summary, err := repo.ListForSummary(ctx, 99, types.ModelCallFilter{}, 10)
	if err != nil || len(summary) != 1 || summary[0].EmbeddingTokens != 25 {
		t.Fatalf("summary projection lost embedding tokens: %+v, %v", summary, err)
	}
}

func TestModelCallRepositoryResolvesImmutablePriceVersion(t *testing.T) {
	repo := setupModelCallRepository(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	rates, _ := json.Marshal([]map[string]any{{"meter": "request", "unit_nanos": 1, "per_units": 1}})
	for index, effective := range []time.Time{now.Add(-time.Hour), now.Add(time.Hour)} {
		price := &types.ModelPriceVersion{
			ID: uuid.NewString(), TenantID: 9, ModelID: "model-a",
			Version: "v" + string(rune('1'+index)), Currency: "USD",
			Rates: types.JSON(rates), EffectiveFrom: effective, CreatedAt: now,
		}
		if err := repo.CreatePriceVersion(ctx, price); err != nil {
			t.Fatalf("CreatePriceVersion: %v", err)
		}
	}
	resolved, err := repo.ResolvePriceVersion(ctx, 9, "model-a", now)
	if err != nil {
		t.Fatalf("ResolvePriceVersion: %v", err)
	}
	if resolved == nil || resolved.Version != "v1" {
		t.Fatalf("resolved=%+v, want v1", resolved)
	}
	missing, err := repo.ResolvePriceVersion(ctx, 10, "model-a", now)
	if err != nil || missing != nil {
		t.Fatalf("missing=(%+v,%v)", missing, err)
	}
	startup, err := repo.ListEffectivePriceVersionsForStartup(ctx, now)
	if err != nil {
		t.Fatalf("ListEffectivePriceVersionsForStartup: %v", err)
	}
	if len(startup) != 1 || startup[0].Version != "v1" {
		t.Fatalf("startup versions=%+v", startup)
	}
}
