package vlm

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"time"
)

type ledgerVLM struct {
	inner      VLM
	descriptor modelcall.Descriptor
}

func (l *ledgerVLM) GetModelName() string { return l.inner.GetModelName() }
func (l *ledgerVLM) GetModelID() string   { return l.inner.GetModelID() }
func (l *ledgerVLM) Predict(ctx context.Context, images [][]byte, prompt string) (string, error) {
	started := time.Now()
	result, err := l.inner.Predict(ctx, images, prompt)
	bytes := len(prompt)
	for _, image := range images {
		bytes += len(image)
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
		recorder.Record(ctx, modelcall.Event{ProviderRequests: 1, Descriptor: l.descriptor, RunID: scope.RunID, CaseID: scope.CaseID, InputItems: 1, InputBytes: int64(bytes), ImageCount: int64(len(images)), StartedAt: started, Duration: time.Since(started), Outcome: outcome, ErrorType: errorType, Usage: modelcall.Usage{Source: modelcall.UsageSourceUnknown, ProviderCache: modelcall.CacheStatusUnsupported}})
	}
	return result, err
}
func wrapVLMLedger(inner VLM, config *Config, err error) (VLM, error) {
	if err != nil || inner == nil || modelcall.DefaultRecorder() == nil {
		return inner, err
	}
	provider := config.Provider
	if provider == "" {
		provider = string(config.Source)
	}
	return &ledgerVLM{inner: inner, descriptor: modelcall.Descriptor{CallType: modelcall.CallTypeVLM, Provider: provider, ModelID: config.ModelID, ModelName: config.ModelName, ConfigFingerprint: modelcall.ConfigIdentity{Provider: provider, BaseURL: config.BaseURL, Model: config.ModelName, InterfaceType: config.InterfaceType}.Fingerprint()}}, nil
}
