package chat

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
)

type ledgerChat struct {
	inner      Chat
	descriptor modelcall.Descriptor
}

func (l *ledgerChat) GetModelName() string { return l.inner.GetModelName() }
func (l *ledgerChat) GetModelID() string   { return l.inner.GetModelID() }

func wrapChatLedger(inner Chat, config *ChatConfig, err error) (Chat, error) {
	if err != nil || inner == nil || modelcall.DefaultRecorder() == nil {
		return inner, err
	}
	provider := config.Provider
	if provider == "" {
		provider = string(config.Source)
	}
	return &ledgerChat{inner: inner, descriptor: modelcall.Descriptor{CallType: modelcall.CallTypeChat, Provider: provider, ModelID: config.ModelID, ModelName: config.ModelName, ConfigFingerprint: modelcall.ConfigIdentity{Provider: provider, BaseURL: config.BaseURL, Model: config.ModelName}.Fingerprint()}}, nil
}

func (l *ledgerChat) Chat(ctx context.Context, messages []Message, opts *ChatOptions) (*types.ChatResponse, error) {
	started := time.Now()
	ctx, cache := modelcall.WithCacheObservation(ctx)
	response, err := l.inner.Chat(ctx, messages, opts)
	event := l.event(ctx, messages, started, err)
	applyChatUsage(&event, responseUsage(response))
	applyCache(&event, cache)
	recordChatEvent(ctx, event)
	return response, err
}

func (l *ledgerChat) ChatStream(ctx context.Context, messages []Message, opts *ChatOptions) (<-chan types.StreamResponse, error) {
	started := time.Now()
	observedCtx, cache := modelcall.WithCacheObservation(ctx)
	source, err := l.inner.ChatStream(observedCtx, messages, opts)
	if err != nil || source == nil {
		event := l.event(ctx, messages, started, err)
		applyCache(&event, cache)
		recordChatEvent(ctx, event)
		return source, err
	}
	output := make(chan types.StreamResponse)
	go func() {
		defer close(output)
		var usage *types.TokenUsage
		var first time.Duration
		streamError := false
		for response := range source {
			if first == 0 && response.Content != "" {
				first = time.Since(started)
			}
			if response.Usage != nil {
				usage = response.Usage
			}
			if response.ResponseType == types.ResponseTypeError {
				streamError = true
			}
			output <- response
		}
		var terminal error
		if streamError {
			terminal = errors.New("stream_error")
		}
		event := l.event(ctx, messages, started, terminal)
		if first > 0 {
			event.FirstToken = first
			event.HasFirstToken = true
		}
		applyChatUsage(&event, usage)
		applyCache(&event, cache)
		recordChatEvent(ctx, event)
	}()
	return output, nil
}

func (l *ledgerChat) event(ctx context.Context, messages []Message, started time.Time, err error) modelcall.Event {
	items, bytes, images := int64(len(messages)), int64(0), int64(0)
	for _, message := range messages {
		bytes += int64(len(message.Content))
		images += int64(len(message.Images))
		for _, part := range message.MultiContent {
			bytes += int64(len(part.Text))
			if part.ImageURL != nil {
				images++
			}
		}
	}
	scope := modelcall.EvalScopeFromContext(ctx)
	outcome, errorType := modelcall.OutcomeSuccess, ""
	if err != nil {
		outcome = modelcall.OutcomeError
		errorType = "provider_error"
	}
	if errors.Is(err, context.Canceled) {
		outcome = modelcall.OutcomeCanceled
		errorType = "canceled"
	}
	return modelcall.Event{Descriptor: l.descriptor, RunID: scope.RunID, CaseID: scope.CaseID, InputItems: items, InputBytes: bytes, ImageCount: images, StartedAt: started, Duration: time.Since(started), Outcome: outcome, ErrorType: errorType, Usage: modelcall.Usage{Source: modelcall.UsageSourceUnknown, ProviderCache: modelcall.CacheStatusUnreported}}
}
func responseUsage(response *types.ChatResponse) *types.TokenUsage {
	if response == nil {
		return nil
	}
	return &response.Usage
}
func applyChatUsage(event *modelcall.Event, usage *types.TokenUsage) {
	if usage == nil {
		return
	}
	event.Usage = modelcall.Usage{PromptTokens: int64(usage.PromptTokens), CompletionTokens: int64(usage.CompletionTokens), TotalTokens: int64(usage.TotalTokens), CacheReadTokens: int64(usage.CacheReadTokens), CacheWriteTokens: int64(usage.CacheWriteTokens), CacheMissTokens: int64(usage.CacheMissTokens), Source: modelcall.UsageSourceReported, ProviderCache: modelcall.CacheStatus(usage.CacheStatus)}
}
func applyCache(event *modelcall.Event, cache *modelcall.CacheObservation) {
	event.AppCacheHits = cache.Hits.Load()
	event.AppCacheMisses = cache.Misses.Load()
	event.AppCacheBytesRead = cache.BytesRead.Load()
	event.AppCacheBytesWritten = cache.BytesWritten.Load()
}
func recordChatEvent(ctx context.Context, event modelcall.Event) {
	if recorder := modelcall.DefaultRecorder(); recorder != nil {
		recorder.Record(ctx, event)
	}
}
