package rerank

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
)

type ledgerReranker struct {
	inner      Reranker
	descriptor modelcall.Descriptor
}

func (l *ledgerReranker) GetModelName() string { return l.inner.GetModelName() }
func (l *ledgerReranker) GetModelID() string   { return l.inner.GetModelID() }
func (l *ledgerReranker) Rerank(ctx context.Context, query string, documents []string) ([]RankResult, error) {
	inputSize := int64(len(query))
	for _, doc := range documents {
		inputSize += int64(len(doc))
	}
	if err := modelcall.Reserve(ctx, l.GetModelID(), inputSize, 0); err != nil {
		return nil, err
	}
	started := time.Now()
	result, err := l.inner.Rerank(ctx, query, documents)
	bytes := len(query)
	for _, document := range documents {
		bytes += len(document)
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
	if recorder := modelcall.DefaultRecorder(); recorder != nil {
		recorder.Record(ctx, modelcall.Event{ProviderRequests: 1, Descriptor: l.descriptor, RunID: scope.RunID, CaseID: scope.CaseID, InputItems: int64(len(documents)), InputBytes: int64(bytes), StartedAt: started, Duration: time.Since(started), Outcome: outcome, ErrorType: errorType, Usage: modelcall.Usage{Source: modelcall.UsageSourceUnknown, ProviderCache: modelcall.CacheStatusUnsupported}})
	}
	return result, err
}
func wrapRerankerLedger(inner Reranker, config *RerankerConfig, err error) (Reranker, error) {
	if err != nil || inner == nil {
		return inner, err
	}
	provider := config.Provider
	if provider == "" {
		provider = string(config.Source)
	}
	return &ledgerReranker{inner: inner, descriptor: modelcall.Descriptor{CallType: modelcall.CallTypeRerank, Provider: provider, ModelID: config.ModelID, ModelName: config.ModelName, ConfigFingerprint: modelcall.ConfigIdentity{Provider: provider, BaseURL: config.BaseURL, Model: config.ModelName}.Fingerprint()}}, nil
}
