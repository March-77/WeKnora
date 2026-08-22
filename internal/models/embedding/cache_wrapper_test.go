package embedding

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
)

type countingEmbedder struct {
	mu      sync.Mutex
	batches int
	inputs  int
}

func (f *countingEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	return vectorFor(text), nil
}
func (f *countingEmbedder) BatchEmbed(_ context.Context, texts []string) ([][]float32, error) {
	f.mu.Lock()
	f.batches++
	f.inputs += len(texts)
	f.mu.Unlock()
	result := make([][]float32, len(texts))
	for i, text := range texts {
		result[i] = vectorFor(text)
	}
	return result, nil
}
func (f *countingEmbedder) BatchEmbedWithPool(ctx context.Context, _ Embedder, texts []string) ([][]float32, error) {
	return f.BatchEmbed(ctx, texts)
}
func (*countingEmbedder) GetModelName() string { return "fake" }
func (*countingEmbedder) GetModelID() string   { return "fake-id" }
func (*countingEmbedder) GetDimensions() int   { return 2 }
func vectorFor(text string) []float32 {
	return []float32{float32(len(text)), float32(len([]rune(text)))}
}

func resetEmbeddingCacheForTest() {
	defaultEmbeddingCache = &embeddingCacheStore{entries: map[string]embeddingCacheEntry{}, inflight: map[string]*embeddingCachePromise{}, capacity: 100, ttl: time.Hour}
}
func cacheTenantContext(id uint64) context.Context {
	return context.WithValue(context.Background(), types.TenantIDContextKey, id)
}

func TestEmbeddingCachePartialBatchDeduplicatesAndReorders(t *testing.T) {
	resetEmbeddingCacheForTest()
	provider := &countingEmbedder{}
	cached := wrapEmbeddingCache(provider, Config{Provider: "fake", BaseURL: "https://example.invalid", ModelName: "fake", ModelID: "fake-id", Dimensions: 2})
	ctx, observation := modelcall.WithCacheObservation(cacheTenantContext(7))
	first, err := cached.BatchEmbed(ctx, []string{"a", "bb", "a"})
	if err != nil {
		t.Fatal(err)
	}
	if provider.inputs != 2 {
		t.Fatalf("provider inputs=%d want 2", provider.inputs)
	}
	want := [][]float32{vectorFor("a"), vectorFor("bb"), vectorFor("a")}
	if !reflect.DeepEqual(first, want) {
		t.Fatalf("vectors=%v want %v", first, want)
	}
	second, err := cached.BatchEmbed(ctx, []string{"bb", "ccc", "a"})
	if err != nil {
		t.Fatal(err)
	}
	if provider.inputs != 3 {
		t.Fatalf("provider inputs after partial hit=%d want 3", provider.inputs)
	}
	if !reflect.DeepEqual(second, [][]float32{vectorFor("bb"), vectorFor("ccc"), vectorFor("a")}) {
		t.Fatalf("reordered vectors=%v", second)
	}
	if observation.Hits.Load() < 3 || observation.Misses.Load() != 3 {
		t.Fatalf("cache observation hits=%d misses=%d", observation.Hits.Load(), observation.Misses.Load())
	}
}

func TestEmbeddingCacheTenantIsolationAndWarmHitTarget(t *testing.T) {
	resetEmbeddingCacheForTest()
	provider := &countingEmbedder{}
	cached := wrapEmbeddingCache(provider, Config{Provider: "fake", ModelName: "fake", ModelID: "fake-id", Dimensions: 2})
	corpus := []string{"one", "two", "three", "four", "five"}
	if _, err := cached.BatchEmbed(cacheTenantContext(1), corpus); err != nil {
		t.Fatal(err)
	}
	warmCtx, observation := modelcall.WithCacheObservation(cacheTenantContext(1))
	warm, err := cached.BatchEmbed(warmCtx, corpus)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(warm, [][]float32{vectorFor("one"), vectorFor("two"), vectorFor("three"), vectorFor("four"), vectorFor("five")}) {
		t.Fatal("warm vectors changed")
	}
	hitRate := float64(observation.Hits.Load()) / float64(observation.Hits.Load()+observation.Misses.Load())
	if hitRate < 0.80 {
		t.Fatalf("warm hit rate %.2f below acceptance target", hitRate)
	}
	if _, err := cached.BatchEmbed(cacheTenantContext(2), corpus); err != nil {
		t.Fatal(err)
	}
	if provider.inputs != 10 {
		t.Fatalf("cross-tenant cache leaked: provider inputs=%d want 10", provider.inputs)
	}
}

func TestEmbeddingCacheAcceptanceContentAndModelChangesMiss(t *testing.T) {
	resetEmbeddingCacheForTest()
	provider := &countingEmbedder{}
	config := Config{Provider: "fake", ModelName: "model-a", ModelID: "model-a", Dimensions: 2}
	cached := wrapEmbeddingCache(provider, config)
	corpus := []string{"one", "two", "three", "four", "five"}
	if _, err := cached.BatchEmbed(cacheTenantContext(55), corpus); err != nil {
		t.Fatal(err)
	}
	firstPassInputs := provider.inputs
	warmCtx, observation := modelcall.WithCacheObservation(cacheTenantContext(55))
	if _, err := cached.BatchEmbed(warmCtx, corpus); err != nil {
		t.Fatal(err)
	}
	secondPassInputs := provider.inputs - firstPassInputs
	if firstPassInputs != 5 || secondPassInputs != 0 || observation.Hits.Load() != 5 {
		t.Fatalf("cold=%d warm=%d hits=%d", firstPassInputs, secondPassInputs, observation.Hits.Load())
	}
	changed := append([]string(nil), corpus...)
	changed[2] = "three changed"
	if _, err := cached.BatchEmbed(cacheTenantContext(55), changed); err != nil {
		t.Fatal(err)
	}
	if provider.inputs != 6 {
		t.Fatalf("one content change should cause one provider input, got %d", provider.inputs)
	}
	otherModel := wrapEmbeddingCache(provider, Config{Provider: "fake", ModelName: "model-b", ModelID: "model-b", Dimensions: 2})
	if _, err := otherModel.BatchEmbed(cacheTenantContext(55), corpus); err != nil {
		t.Fatal(err)
	}
	if provider.inputs != 11 {
		t.Fatalf("model change should miss every entry, got %d provider inputs", provider.inputs)
	}
}

func TestEmbeddingCacheSingleflight(t *testing.T) {
	resetEmbeddingCacheForTest()
	provider := &countingEmbedder{}
	cached := wrapEmbeddingCache(provider, Config{Provider: "fake", ModelName: "fake", Dimensions: 2})
	ctx := cacheTenantContext(9)
	var wg sync.WaitGroup
	wg.Add(8)
	for range 8 {
		go func() {
			defer wg.Done()
			vectors, err := cached.BatchEmbed(ctx, []string{"shared"})
			if err != nil || len(vectors) != 1 {
				t.Errorf("vectors=%v err=%v", vectors, err)
			}
		}()
	}
	wg.Wait()
	if provider.inputs != 1 {
		t.Fatalf("singleflight provider inputs=%d want 1", provider.inputs)
	}
}

func TestEmbeddingLedgerPricesOnlyProviderMissTokens(t *testing.T) {
	resetEmbeddingCacheForTest()
	provider := &countingEmbedder{}
	config := Config{Provider: "fake", ModelName: "fake", ModelID: "fake-id", Dimensions: 2}
	var mu sync.Mutex
	var events []modelcall.Event
	previous := modelcall.SetDefaultRecorder(modelcall.RecorderFunc(func(_ context.Context, event modelcall.Event) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, event)
	}))
	defer modelcall.SetDefaultRecorder(previous)
	model := wrapEmbeddingLedger(wrapEmbeddingCache(provider, config), config)
	ctx := cacheTenantContext(77)
	if _, err := model.BatchEmbed(ctx, []string{"abcdefgh"}); err != nil {
		t.Fatal(err)
	}
	if _, err := model.BatchEmbed(ctx, []string{"abcdefgh"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 2 {
		t.Fatalf("events=%d want 2", len(events))
	}
	if events[0].Usage.EmbeddingTokens != 3 || events[0].AppCacheMisses != 1 {
		t.Fatalf("cold event=%+v", events[0])
	}
	if events[1].Usage.EmbeddingTokens != 0 || events[1].AppCacheHits != 1 {
		t.Fatalf("warm event=%+v", events[1])
	}
	if quantities := events[1].Quantities(); quantities[modelcall.MeterRequest] != 0 || quantities[modelcall.MeterEmbeddingToken] != 0 {
		t.Fatalf("warm quantities=%v", quantities)
	}
}
