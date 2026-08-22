package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type fakeModelCallRepository struct {
	mu          sync.Mutex
	rows        []*types.ModelCallLedger
	writeErr    error
	started     chan struct{}
	release     chan struct{}
	once        sync.Once
	summaryRows []*types.ModelCallLedger
	prices      []*types.ModelPriceVersion
}

func (f *fakeModelCallRepository) CreateBatch(ctx context.Context, entries []*types.ModelCallLedger) error {
	if f.started != nil {
		f.once.Do(func() { close(f.started) })
	}
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if f.writeErr != nil {
		return f.writeErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, entry := range entries {
		copy := *entry
		copy.PriceSnapshot = append(types.JSON(nil), entry.PriceSnapshot...)
		f.rows = append(f.rows, &copy)
	}
	return nil
}

func (f *fakeModelCallRepository) List(context.Context, uint64, types.ModelCallFilter) ([]*types.ModelCallLedger, error) {
	return f.summaryRows, nil
}
func (f *fakeModelCallRepository) Count(context.Context, uint64, types.ModelCallFilter) (int64, error) {
	return int64(len(f.summaryRows)), nil
}
func (f *fakeModelCallRepository) ListForSummary(context.Context, uint64, types.ModelCallFilter, int) ([]*types.ModelCallLedger, error) {
	return f.summaryRows, nil
}

func (f *fakeModelCallRepository) CreatePriceVersion(_ context.Context, price *types.ModelPriceVersion) error {
	f.prices = append(f.prices, price)
	return nil
}
func (f *fakeModelCallRepository) ListPriceVersions(_ context.Context, tenantID uint64, modelID string) ([]*types.ModelPriceVersion, error) {
	var result []*types.ModelPriceVersion
	for _, price := range f.prices {
		if price.TenantID == tenantID && price.ModelID == modelID {
			result = append(result, price)
		}
	}
	return result, nil
}
func (f *fakeModelCallRepository) ResolvePriceVersion(context.Context, uint64, string, time.Time) (*types.ModelPriceVersion, error) {
	return nil, nil
}
func (f *fakeModelCallRepository) ListEffectivePriceVersionsForStartup(context.Context, time.Time) ([]*types.ModelPriceVersion, error) {
	return nil, nil
}

func tenantModelCallContext(tenantID uint64) context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, tenantID)
	ctx = context.WithValue(ctx, types.RequestIDContextKey, "request-1")
	ctx = types.WithSessionID(ctx, "session-1")
	return types.WithLLMCallMetadata(ctx, "retrieval_query", strings64("a"))
}

func TestModelCallRecorderDrainsAndFreezesPrice(t *testing.T) {
	repo := &fakeModelCallRepository{}
	recorder := NewModelCallRecorder(repo, ModelCallRecorderConfig{
		Capacity: 4, BatchSize: 4, FlushInterval: time.Hour,
	}).(*modelCallRecorder)
	price := modelcall.PriceSnapshot{
		Version: "price-v1", Currency: "usd",
		Rates: []modelcall.PriceRate{{Meter: modelcall.MeterRequest, UnitNanos: 17, PerUnits: 1}},
	}
	recorder.Record(tenantModelCallContext(42), modelcall.Event{
		Descriptor: modelcall.Descriptor{
			CallType: modelcall.CallTypeEmbedding, Provider: "openai", ModelID: "emb-1",
			ModelName: "text-embedding", ModelOwnerTenantID: 99,
			ConfigFingerprint: strings64("b"),
		},
		InputItems: 2, Usage: modelcall.Usage{Source: modelcall.UsageSourceReported},
		Outcome: modelcall.OutcomeSuccess, Price: price, StartedAt: time.Now().Add(-time.Second),
	})
	price.Rates[0].UnitNanos = 999_999
	closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := recorder.Close(closeCtx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if len(repo.rows) != 1 {
		t.Fatalf("written rows=%d", len(repo.rows))
	}
	row := repo.rows[0]
	if row.TenantID != 42 || row.ModelOwnerTenantID == nil || *row.ModelOwnerTenantID != 99 {
		t.Fatalf("tenant fields=%+v", row)
	}
	if row.RequestID != "request-1" || row.SessionID != "session-1" || row.Purpose != "retrieval_query" {
		t.Fatalf("correlation fields=%+v", row)
	}
	if row.EstimatedCostNanos != 17 || row.CostStatus != "priced_reported" || row.Currency != "USD" {
		t.Fatalf("cost fields=%+v", row)
	}
	var stored modelcall.PriceSnapshot
	if err := json.Unmarshal(row.PriceSnapshot, &stored); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	if stored.Rates[0].UnitNanos != 17 {
		t.Fatalf("snapshot mutated after enqueue: %+v", stored)
	}
	stats := recorder.Stats()
	if stats.Accepted != 1 || stats.Written != 1 {
		t.Fatalf("stats=%+v", stats)
	}
}

func TestModelCallPriceCatalogIsTenantScopedAndAppliedAtEnqueue(t *testing.T) {
	repo := &fakeModelCallRepository{}
	query := NewModelCallQueryService(repo).(*modelCallQueryService)
	now := time.Date(2026, 8, 22, 12, 0, 0, 0, time.UTC)
	query.now = func() time.Time { return now }
	rates, _ := json.Marshal([]modelcall.PriceRate{{Meter: modelcall.MeterRequest, UnitNanos: 23, PerUnits: 1}})
	price := &types.ModelPriceVersion{ModelID: "catalog-model", Version: "catalog-v1", Currency: "USD", Rates: rates}
	if err := query.CreatePriceVersion(context.Background(), 99001, price); err != nil {
		t.Fatalf("CreatePriceVersion: %v", err)
	}
	if len(repo.prices) != 1 || repo.prices[0].TenantID != 99001 {
		t.Fatalf("persisted prices=%+v", repo.prices)
	}
	if _, found := modelcall.PriceSnapshotFor(99002, "catalog-model"); found {
		t.Fatal("price leaked across tenants")
	}

	recorder := NewModelCallRecorder(repo, ModelCallRecorderConfig{Capacity: 2, BatchSize: 2, FlushInterval: time.Hour}).(*modelCallRecorder)
	recorder.Record(tenantModelCallContext(99001), modelcall.Event{
		Descriptor: modelcall.Descriptor{CallType: modelcall.CallTypeChat, ModelID: "catalog-model"},
		Usage:      modelcall.Usage{Source: modelcall.UsageSourceReported}, Outcome: modelcall.OutcomeSuccess,
	})
	modelcall.SetPriceSnapshot(99001, "catalog-model", modelcall.PriceSnapshot{Version: "catalog-v2", Currency: "USD", Rates: []modelcall.PriceRate{{Meter: modelcall.MeterRequest, UnitNanos: 999, PerUnits: 1}}})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := recorder.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if len(repo.rows) != 1 || repo.rows[0].PriceVersion != "catalog-v1" || repo.rows[0].EstimatedCostNanos != 23 {
		t.Fatalf("ledger did not freeze enqueue-time price: %+v", repo.rows)
	}
}

func TestModelCallRecorderQueueFullIsNonBlocking(t *testing.T) {
	repo := &fakeModelCallRepository{started: make(chan struct{}), release: make(chan struct{})}
	recorder := NewModelCallRecorder(repo, ModelCallRecorderConfig{
		Capacity: 1, BatchSize: 1, FlushInterval: time.Hour, WriteTimeout: time.Second,
	}).(*modelCallRecorder)
	event := modelcall.Event{Descriptor: modelcall.Descriptor{CallType: modelcall.CallTypeChat}, Outcome: modelcall.OutcomeSuccess}
	recorder.Record(tenantModelCallContext(1), event)
	select {
	case <-repo.started:
	case <-time.After(time.Second):
		t.Fatal("writer did not start")
	}
	recorder.Record(tenantModelCallContext(1), event)
	start := time.Now()
	recorder.Record(tenantModelCallContext(1), event)
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Fatalf("full queue blocked Record for %s", elapsed)
	}
	if recorder.Stats().DroppedQueueFull != 1 {
		t.Fatalf("stats=%+v", recorder.Stats())
	}
	close(repo.release)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := recorder.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestModelCallRecorderCountsMissingTenantAndDBFailure(t *testing.T) {
	repo := &fakeModelCallRepository{writeErr: errors.New("database unavailable")}
	recorder := NewModelCallRecorder(repo, ModelCallRecorderConfig{
		Capacity: 2, BatchSize: 1, FlushInterval: time.Hour, RetryCount: 1,
	}).(*modelCallRecorder)
	event := modelcall.Event{Descriptor: modelcall.Descriptor{CallType: modelcall.CallTypeASR}}
	recorder.Record(context.Background(), event)
	recorder.Record(tenantModelCallContext(3), event)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := recorder.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	stats := recorder.Stats()
	if stats.DroppedMissingTenant != 1 || stats.DroppedDBError != 1 || stats.LastError == "" {
		t.Fatalf("stats=%+v", stats)
	}
}

func strings64(value string) string {
	result := ""
	for len(result) < 64 {
		result += value
	}
	return result[:64]
}

var _ interfaces.ModelCallRepository = (*fakeModelCallRepository)(nil)
