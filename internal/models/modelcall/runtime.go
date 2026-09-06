package modelcall

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tencent/WeKnora/internal/types"
)

type recorderHolder struct{ recorder Recorder }

var defaultRecorder atomic.Pointer[recorderHolder]
var priceCatalog = struct {
	sync.RWMutex
	values map[string]PriceSnapshot
}{values: map[string]PriceSnapshot{}}

// SetDefaultRecorder installs the process-wide fail-open recorder used by
// model factories. Returning the previous recorder makes tests and orderly
// shutdown able to restore state without exposing implementation globals.
func SetDefaultRecorder(recorder Recorder) Recorder {
	previous := DefaultRecorder()
	if recorder == nil {
		defaultRecorder.Store(nil)
	} else {
		defaultRecorder.Store(&recorderHolder{recorder: recorder})
	}
	return previous
}

func DefaultRecorder() Recorder {
	holder := defaultRecorder.Load()
	if holder == nil {
		return nil
	}
	return holder.recorder
}

func SetPriceSnapshot(tenantID uint64, modelID string, snapshot PriceSnapshot) {
	modelID = strings.TrimSpace(modelID)
	if tenantID == 0 || modelID == "" {
		return
	}
	priceCatalog.Lock()
	defer priceCatalog.Unlock()
	priceCatalog.values[priceKey(tenantID, modelID)] = snapshot.Clone()
}

func PriceSnapshotFor(tenantID uint64, modelID string) (PriceSnapshot, bool) {
	modelID = strings.TrimSpace(modelID)
	if tenantID == 0 || modelID == "" {
		return PriceSnapshot{}, false
	}
	priceCatalog.RLock()
	defer priceCatalog.RUnlock()
	snapshot, ok := priceCatalog.values[priceKey(tenantID, modelID)]
	return snapshot.Clone(), ok
}

func PriceSnapshotForContext(ctx context.Context, modelID string) (PriceSnapshot, bool) {
	if prices, ok := ctx.Value(priceScopeKey{}).(map[string]PriceSnapshot); ok {
		value, found := prices[modelID]
		return value.Clone(), found
	}
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok {
		return PriceSnapshot{}, false
	}
	return PriceSnapshotFor(tenantID, modelID)
}

func priceKey(tenantID uint64, modelID string) string {
	return strconv.FormatUint(tenantID, 10) + "\x00" + modelID
}

type evalScopeKey struct{}
type EvalScope struct {
	RunID  string
	CaseID string
}

func WithEvalScope(ctx context.Context, runID, caseID string) context.Context {
	return context.WithValue(ctx, evalScopeKey{}, EvalScope{RunID: runID, CaseID: caseID})
}

func EvalScopeFromContext(ctx context.Context) EvalScope {
	if ctx == nil {
		return EvalScope{}
	}
	scope, _ := ctx.Value(evalScopeKey{}).(EvalScope)
	return scope
}

type cacheObservationKey struct{}
type CacheObservation struct {
	EmbeddingResponses         atomic.Int64
	EmbeddingReportedResponses atomic.Int64
	EmbeddingReportedTokens    atomic.Int64
	ProviderRequests           atomic.Int64
	Hits                       atomic.Int64
	Misses                     atomic.Int64
	BytesRead                  atomic.Int64
	BytesWritten               atomic.Int64
	// Provider* captures only cache misses actually sent upstream. It remains
	// zero for a full hit and lets the outer logical-call ledger price the real
	// provider work instead of every requested text.
	ProviderInputItems  atomic.Int64
	ProviderInputBytes  atomic.Int64
	ProviderInputTokens atomic.Int64
}

// Preserve provider usage across concurrent embedding sub-batches. A partial
// response set must never be presented as complete reported usage.
func ObserveEmbeddingUsage(ctx context.Context, reported bool, tokens int64) {
	if observation, ok := ctx.Value(cacheObservationKey{}).(*CacheObservation); ok {
		observation.EmbeddingResponses.Add(1)
		if reported && tokens >= 0 {
			observation.EmbeddingReportedResponses.Add(1)
			observation.EmbeddingReportedTokens.Add(tokens)
		}
	}
}

func ObserveCacheProvider(ctx context.Context, items, bytes, tokens int64) {
	if ctx == nil {
		return
	}
	observation, _ := ctx.Value(cacheObservationKey{}).(*CacheObservation)
	if observation == nil {
		return
	}
	observation.ProviderInputItems.Add(items)
	observation.ProviderInputBytes.Add(bytes)
	observation.ProviderInputTokens.Add(tokens)
}

func WithCacheObservation(ctx context.Context) (context.Context, *CacheObservation) {
	observation := &CacheObservation{}
	return context.WithValue(ctx, cacheObservationKey{}, observation), observation
}

func ObserveCache(ctx context.Context, hits, misses, bytesRead, bytesWritten int64) {
	if ctx == nil {
		return
	}
	observation, _ := ctx.Value(cacheObservationKey{}).(*CacheObservation)
	if observation == nil {
		return
	}
	observation.Hits.Add(hits)
	observation.Misses.Add(misses)
	observation.BytesRead.Add(bytesRead)
	observation.BytesWritten.Add(bytesWritten)
}

func ObserveProviderRequest(ctx context.Context) {
	if observation, ok := ctx.Value(cacheObservationKey{}).(*CacheObservation); ok {
		observation.ProviderRequests.Add(1)
	}
}

type priceScopeKey struct{}

// WithPriceSnapshots freezes run pricing; an absent model remains unpriced.
func WithPriceSnapshots(ctx context.Context, prices map[string]PriceSnapshot) context.Context {
	copied := map[string]PriceSnapshot{}
	for id, price := range prices {
		copied[id] = price.Clone()
	}
	return context.WithValue(ctx, priceScopeKey{}, copied)
}
