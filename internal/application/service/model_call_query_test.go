package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestModelCallQuerySummaryKeepsUnknownCacheOutOfDenominator(t *testing.T) {
	now := time.Date(2026, 8, 22, 12, 30, 0, 0, time.UTC)
	repo := &fakeModelCallRepository{summaryRows: []*types.ModelCallLedger{
		{ModelID: "m1", ModelName: "model", Purpose: "wiki", CallType: "chat", Currency: "USD", Outcome: "success", ProviderCacheStatus: "hit", AppCacheHits: 2, EstimatedCostNanos: 7, DurationMS: 10, CreatedAt: now.Add(-20 * time.Minute)},
		{ModelID: "m1", ModelName: "model", Purpose: "wiki", CallType: "chat", Currency: "USD", Outcome: "error", ProviderCacheStatus: "miss", AppCacheMisses: 3, EstimatedCostNanos: 8, DurationMS: 20, CreatedAt: now.Add(-10 * time.Minute)},
		{ModelID: "m1", ModelName: "model", Purpose: "wiki", CallType: "chat", Currency: "USD", Outcome: "success", ProviderCacheStatus: "unreported", EstimatedCostNanos: 9, DurationMS: 30, CreatedAt: now.Add(-time.Minute)},
	}}
	query := NewModelCallQueryService(repo).(*modelCallQueryService)
	query.now = func() time.Time { return now }
	summary, err := query.Summary(context.Background(), 7, types.ModelCallFilter{}, types.ModelCallSummaryHour)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if len(summary) != 1 {
		t.Fatalf("summary=%+v", summary)
	}
	got := summary[0]
	if got.Calls != 3 || got.Errors != 1 || got.ProviderCacheHits != 1 || got.ProviderCacheKnown != 2 {
		t.Fatalf("counts=%+v", got)
	}
	if got.AppCacheHits != 2 || got.AppCacheMisses != 3 || got.EstimatedCostNanos != 24 {
		t.Fatalf("sums=%+v", got)
	}
	if got.DurationP95MS != 30 {
		t.Fatalf("p95=%d, want 30", got.DurationP95MS)
	}
}

func TestModelCallQueryRejectsUnboundedRange(t *testing.T) {
	repo := &fakeModelCallRepository{}
	query := NewModelCallQueryService(repo).(*modelCallQueryService)
	now := time.Now()
	_, err := query.Summary(context.Background(), 1, types.ModelCallFilter{
		From: now.Add(-32 * 24 * time.Hour), To: now,
	}, types.ModelCallSummaryDay)
	if err == nil {
		t.Fatal("expected oversized range error")
	}
}

func TestModelCallSummaryRetainsEmbeddingTokens(t *testing.T) {
	now := time.Now()
	repo := &fakeModelCallRepository{summaryRows: []*types.ModelCallLedger{
		{CallType: "embedding", EmbeddingTokens: 9, CreatedAt: now},
		{CallType: "embedding", EmbeddingTokens: 16, CreatedAt: now},
	}}
	rows, err := NewModelCallQueryService(repo).Summary(context.Background(), 7, types.ModelCallFilter{}, types.ModelCallSummaryNone)
	if err != nil || len(rows) != 1 || rows[0].EmbeddingTokens != 25 || rows[0].TotalTokens != 0 {
		t.Fatalf("embedding usage lost or mixed into chat total: %+v, %v", rows, err)
	}
}
