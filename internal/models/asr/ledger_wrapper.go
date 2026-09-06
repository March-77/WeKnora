package asr

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"time"
)

type ledgerASR struct {
	inner      ASR
	descriptor modelcall.Descriptor
}

func (l *ledgerASR) GetModelName() string { return l.inner.GetModelName() }
func (l *ledgerASR) GetModelID() string   { return l.inner.GetModelID() }
func (l *ledgerASR) Transcribe(ctx context.Context, audio []byte, file string) (*TranscriptionResult, error) {
	started := time.Now()
	result, err := l.inner.Transcribe(ctx, audio, file)
	outcome, errorType := modelcall.OutcomeSuccess, ""
	if err != nil {
		outcome = modelcall.OutcomeError
		errorType = "provider_error"
	}
	if errors.Is(err, context.Canceled) {
		outcome = modelcall.OutcomeCanceled
		errorType = "canceled"
	}
	millis := int64(0)
	source := modelcall.UsageSourceUnknown
	if result != nil && len(result.Segments) > 0 {
		last := result.Segments[len(result.Segments)-1].End
		millis = int64(last * 1000)
		source = modelcall.UsageSourceEstimated
	}
	scope := modelcall.EvalScopeFromContext(ctx)
	if recorder := modelcall.DefaultRecorder(); recorder != nil {
		recorder.Record(ctx, modelcall.Event{ProviderRequests: 1, Descriptor: l.descriptor, RunID: scope.RunID, CaseID: scope.CaseID, InputItems: 1, InputBytes: int64(len(audio)), AudioMillis: millis, StartedAt: started, Duration: time.Since(started), Outcome: outcome, ErrorType: errorType, Usage: modelcall.Usage{Source: source, ProviderCache: modelcall.CacheStatusUnsupported}})
	}
	return result, err
}
func wrapASRLedger(inner ASR, config *Config, err error) (ASR, error) {
	if err != nil || inner == nil || modelcall.DefaultRecorder() == nil {
		return inner, err
	}
	return &ledgerASR{inner: inner, descriptor: modelcall.Descriptor{CallType: modelcall.CallTypeASR, Provider: string(config.Source), ModelID: config.ModelID, ModelName: config.ModelName, ConfigFingerprint: modelcall.ConfigIdentity{Provider: string(config.Source), BaseURL: config.BaseURL, Model: config.ModelName}.Fingerprint()}}, nil
}
