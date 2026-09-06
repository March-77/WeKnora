package embedding

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"time"
	"unicode/utf8"
)

type ledgerEmbedder struct {
	inner      Embedder
	descriptor modelcall.Descriptor
}

func (l *ledgerEmbedder) GetModelName() string { return l.inner.GetModelName() }
func (l *ledgerEmbedder) GetModelID() string   { return l.inner.GetModelID() }
func (l *ledgerEmbedder) GetDimensions() int   { return l.inner.GetDimensions() }
func (l *ledgerEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	vectors, err := l.call(ctx, []string{text}, func(observed context.Context) ([][]float32, error) {
		vector, callErr := l.inner.Embed(observed, text)
		return [][]float32{vector}, callErr
	})
	if len(vectors) == 0 {
		return nil, err
	}
	return vectors[0], err
}
func (l *ledgerEmbedder) BatchEmbed(ctx context.Context, texts []string) ([][]float32, error) {
	return l.call(ctx, texts, func(observed context.Context) ([][]float32, error) { return l.inner.BatchEmbed(observed, texts) })
}
func (l *ledgerEmbedder) BatchEmbedWithPool(ctx context.Context, _ Embedder, texts []string) ([][]float32, error) {
	return l.BatchEmbed(ctx, texts)
}
func (l *ledgerEmbedder) call(ctx context.Context, texts []string, invoke func(context.Context) ([][]float32, error)) ([][]float32, error) {
	started := time.Now()
	observed, cache := modelcall.WithCacheObservation(ctx)
	result, err := invoke(observed)
	bytes, tokens := int64(0), int64(0)
	for _, text := range texts {
		bytes += int64(len(text))
		runes := utf8.RuneCountInString(text)
		if runes > 0 {
			tokens += int64(runes/4 + 1)
		}
	}
	// A tenant-scoped cache reports the exact upstream miss batch. With no
	// cache observation (for example an unscoped diagnostic call), fall back to
	// the complete logical input because it was sent directly to the provider.
	providerTokens := cache.ProviderInputTokens.Load()
	if cache.Hits.Load()+cache.Misses.Load() == 0 {
		providerTokens = tokens
	}
	outcome, errorType := modelcall.OutcomeSuccess, ""
	if err != nil {
		outcome = modelcall.OutcomeError
		errorType = "provider_error"
	}
	if errors.Is(err, context.Canceled) {
		outcome = modelcall.OutcomeCanceled
		errorType = "canceled"
	}
	scope := modelcall.EvalScopeFromContext(ctx)
	event := modelcall.Event{ProviderRequests: cache.ProviderRequests.Load(), Descriptor: l.descriptor, RunID: scope.RunID, CaseID: scope.CaseID, InputItems: int64(len(texts)), InputBytes: bytes, StartedAt: started, Duration: time.Since(started), Outcome: outcome, ErrorType: errorType, Usage: modelcall.Usage{EmbeddingTokens: providerTokens, Source: modelcall.UsageSourceEstimated, ProviderCache: modelcall.CacheStatusUnsupported}, AppCacheHits: cache.Hits.Load(), AppCacheMisses: cache.Misses.Load(), AppCacheBytesRead: cache.BytesRead.Load(), AppCacheBytesWritten: cache.BytesWritten.Load()}
	if cache.EmbeddingResponses.Load() > 0 {
		event.Usage.Source = modelcall.UsageSourceUnknown
		event.Usage.EmbeddingTokens = 0
		if err == nil && cache.EmbeddingReportedResponses.Load() == cache.EmbeddingResponses.Load() {
			event.Usage.Source = modelcall.UsageSourceReported
			event.Usage.EmbeddingTokens = cache.EmbeddingReportedTokens.Load()
		}
	} else if err != nil {
		event.Usage.Source = modelcall.UsageSourceUnknown
		event.Usage.EmbeddingTokens = 0
	}
	if recorder := modelcall.DefaultRecorder(); recorder != nil {
		recorder.Record(ctx, event)
	} else if scope.RunID != "" {
		modelcall.RecordEvidenceFailure(ctx, errors.New("evaluation model call recorder unavailable"))
	}
	return result, err
}
func wrapEmbeddingLedger(inner Embedder, config Config) Embedder {
	if inner == nil {
		return inner
	}
	provider := config.Provider
	if provider == "" {
		provider = string(config.Source)
	}
	return &ledgerEmbedder{inner: inner, descriptor: modelcall.Descriptor{CallType: modelcall.CallTypeEmbedding, Provider: provider, ModelID: config.ModelID, ModelName: config.ModelName, ConfigFingerprint: modelcall.ConfigIdentity{Provider: provider, BaseURL: config.BaseURL, Model: config.ModelName, Dimensions: config.Dimensions, TruncateTokens: config.TruncatePromptTokens}.Fingerprint()}}
}
