package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
)

type ModelCallRecorderConfig struct {
	Capacity      int
	BatchSize     int
	FlushInterval time.Duration
	WriteTimeout  time.Duration
	RetryCount    int
	RetryBackoff  time.Duration
}

func (c ModelCallRecorderConfig) withDefaults() ModelCallRecorderConfig {
	if c.Capacity <= 0 {
		c.Capacity = 8192
	}
	if c.BatchSize <= 0 {
		c.BatchSize = 200
	}
	if c.BatchSize > c.Capacity {
		c.BatchSize = c.Capacity
	}
	if c.FlushInterval <= 0 {
		c.FlushInterval = 250 * time.Millisecond
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = 5 * time.Second
	}
	if c.RetryCount < 0 {
		c.RetryCount = 0
	}
	if c.RetryBackoff <= 0 {
		c.RetryBackoff = 50 * time.Millisecond
	}
	return c
}

type recorderLastError struct {
	message string
	at      time.Time
}

// modelCallRecorder queues ordinary traffic without blocking providers.
// Evaluation traffic persists synchronously and marks missing evidence so the
// evaluation can stop before publishing incomplete results.
type modelCallRecorder struct {
	repo   interfaces.ModelCallRepository
	config ModelCallRecorderConfig
	queue  chan *types.ModelCallLedger
	stopCh chan struct{}
	doneCh chan struct{}

	stateMu   sync.RWMutex
	closed    bool
	closeOnce sync.Once

	accepted             atomic.Uint64
	written              atomic.Uint64
	droppedQueueFull     atomic.Uint64
	droppedDBError       atomic.Uint64
	droppedMissingTenant atomic.Uint64
	droppedInvalid       atomic.Uint64
	droppedClosed        atomic.Uint64
	lastError            atomic.Pointer[recorderLastError]
}

func NewModelCallRecorder(
	repo interfaces.ModelCallRepository, config ModelCallRecorderConfig,
) interfaces.ModelCallRecorder {
	config = config.withDefaults()
	r := &modelCallRecorder{
		repo: repo, config: config,
		queue:  make(chan *types.ModelCallLedger, config.Capacity),
		stopCh: make(chan struct{}), doneCh: make(chan struct{}),
	}
	go r.loop()
	return r
}

func (r *modelCallRecorder) Record(ctx context.Context, event modelcall.Event) {
	if r == nil {
		return
	}
	entry, err := r.buildEntry(ctx, event)
	if err != nil {
		modelcall.RecordEvidenceFailure(ctx, err)
		count := r.droppedInvalid.Add(1)
		r.setLastError(err)
		r.logDrop("invalid_event", count, err)
		return
	}
	if entry == nil {
		modelcall.RecordEvidenceFailure(ctx, fmt.Errorf("model call tenant is missing"))
		count := r.droppedMissingTenant.Add(1)
		r.logDrop("missing_tenant", count, nil)
		return
	}

	if entry.RunID != "" {
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		r.accepted.Add(1)
		if err := r.createBatch(writeCtx, []*types.ModelCallLedger{entry}); err != nil {
			r.droppedDBError.Add(1)
			r.setLastError(err)
			modelcall.RecordEvidenceFailure(ctx, err)
		} else {
			r.written.Add(1)
		}
		return
	}
	r.stateMu.RLock()
	if r.closed {
		r.stateMu.RUnlock()
		r.droppedClosed.Add(1)
		return
	}
	select {
	case r.queue <- entry:
		r.accepted.Add(1)
	default:
		count := r.droppedQueueFull.Add(1)
		r.logDrop("queue_full", count, nil)
	}
	r.stateMu.RUnlock()
}

func (r *modelCallRecorder) buildEntry(ctx context.Context, event modelcall.Event) (*types.ModelCallLedger, error) {
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return nil, nil
	}
	if !validCallType(event.CallType) {
		return nil, fmt.Errorf("invalid model call type %q", event.CallType)
	}

	purpose, prefix := types.LLMCallMetadataFromContext(ctx)
	if strings.TrimSpace(event.Purpose) != "" {
		purpose = event.Purpose
	}
	if strings.TrimSpace(event.PrefixFingerprint) != "" {
		prefix = event.PrefixFingerprint
	}
	if strings.TrimSpace(purpose) == "" {
		purpose = "unspecified"
	}

	requestID := event.RequestID
	if requestID == "" {
		requestID, _ = types.RequestIDFromContext(ctx)
	}
	sessionID := event.SessionID
	if sessionID == "" {
		sessionID, _ = types.SessionIDFromContext(ctx)
	}
	traceID := event.TraceID
	if traceID == "" && ctx != nil {
		if spanContext := trace.SpanContextFromContext(ctx); spanContext.IsValid() {
			traceID = spanContext.TraceID().String()
		}
	}
	scope := modelcall.EvalScopeFromContext(ctx)
	if event.RunID == "" {
		event.RunID = scope.RunID
	}
	if event.CaseID == "" {
		event.CaseID = scope.CaseID
	}

	usageSource := event.Usage.Source
	if usageSource != modelcall.UsageSourceReported && usageSource != modelcall.UsageSourceEstimated {
		usageSource = modelcall.UsageSourceUnknown
	}
	cacheStatus := event.Usage.ProviderCache
	if cacheStatus != modelcall.CacheStatusUnsupported && cacheStatus != modelcall.CacheStatusMiss && cacheStatus != modelcall.CacheStatusHit {
		cacheStatus = modelcall.CacheStatusUnreported
	}
	outcome := event.Outcome
	if outcome != modelcall.OutcomeError && outcome != modelcall.OutcomeCanceled {
		outcome = modelcall.OutcomeSuccess
	}

	startedAt := event.StartedAt
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	durationMS := maxInt64(0, event.Duration.Milliseconds())
	var firstTokenMS *int64
	if event.HasFirstToken {
		value := maxInt64(0, event.FirstToken.Milliseconds())
		firstTokenMS = &value
	}
	var statusCode *int
	if event.HasStatusCode {
		value := event.StatusCode
		statusCode = &value
	}
	var ownerTenantID *uint64
	if event.ModelOwnerTenantID != 0 {
		value := event.ModelOwnerTenantID
		ownerTenantID = &value
	}

	price := event.Price.Clone()
	if price.Version == "" && price.Currency == "" && len(price.Rates) == 0 {
		if configured, found := modelcall.PriceSnapshotForContext(ctx, event.ModelID); found {
			price = configured
		}
	}
	priceJSON := types.JSON(nil)
	costStatus := "unpriced"
	estimatedCost := int64(0)
	if price.Version != "" || price.Currency != "" || len(price.Rates) > 0 {
		encoded, err := json.Marshal(price)
		if err != nil {
			return nil, fmt.Errorf("marshal model price snapshot: %w", err)
		}
		priceJSON = types.JSON(encoded)
		cost, coverage, estimateErr := price.Estimate(event.Quantities())
		if estimateErr == nil {
			estimatedCost = cost
			switch coverage {
			case modelcall.PriceCoverageComplete:
				switch usageSource {
				case modelcall.UsageSourceReported:
					costStatus = "priced_reported"
				case modelcall.UsageSourceEstimated:
					costStatus = "priced_estimated"
				default:
					costStatus = "partial"
				}
			case modelcall.PriceCoveragePartial:
				costStatus = "partial"
			}
		} else {
			r.setLastError(estimateErr)
		}
	}

	return &types.ModelCallLedger{ProviderRequests: event.ProviderRequests,
		ID: uuid.NewString(), TenantID: tenantID, ModelOwnerTenantID: ownerTenantID,
		RequestID: boundedUTF8(requestID, 128), RunID: boundedUTF8(event.RunID, 64),
		CaseID:    boundedUTF8(event.CaseID, 64),
		SessionID: boundedUTF8(sessionID, 64), TraceID: boundedASCII(traceID, 64),
		Purpose: boundedLabel(purpose, 64, "unspecified"), CallType: string(event.CallType),
		Provider: boundedUTF8(event.Provider, 64), ModelID: boundedUTF8(event.ModelID, 64),
		ModelName:         boundedUTF8(event.ModelName, 255),
		ConfigFingerprint: boundedDigest(event.ConfigFingerprint), PrefixFingerprint: boundedDigest(prefix),
		InputItems: nonnegative(event.InputItems), InputBytes: nonnegative(event.InputBytes),
		ImageCount: nonnegative(event.ImageCount), AudioMillis: nonnegative(event.AudioMillis),
		PromptTokens:     nonnegative(event.Usage.PromptTokens),
		CompletionTokens: nonnegative(event.Usage.CompletionTokens),
		TotalTokens:      nonnegative(event.Usage.TotalTokens),
		CacheReadTokens:  nonnegative(event.Usage.CacheReadTokens),
		CacheWriteTokens: nonnegative(event.Usage.CacheWriteTokens),
		CacheMissTokens:  nonnegative(event.Usage.CacheMissTokens),
		EmbeddingTokens:  nonnegative(event.Usage.EmbeddingTokens),
		UsageSource:      string(usageSource), ProviderCacheStatus: string(cacheStatus),
		AppCacheHits: nonnegative(event.AppCacheHits), AppCacheMisses: nonnegative(event.AppCacheMisses),
		AppCacheBytesRead:    nonnegative(event.AppCacheBytesRead),
		AppCacheBytesWritten: nonnegative(event.AppCacheBytesWritten),
		DurationMS:           durationMS, FirstTokenMS: firstTokenMS, Outcome: string(outcome),
		StatusCode: statusCode, ErrorType: boundedLabel(event.ErrorType, 64, ""),
		PriceVersion: boundedUTF8(price.Version, 64), PriceSnapshot: priceJSON,
		EstimatedCostNanos: estimatedCost, Currency: boundedASCII(strings.ToUpper(price.Currency), 8),
		CostStatus: costStatus, CreatedAt: startedAt,
	}, nil
}

func (r *modelCallRecorder) loop() {
	defer close(r.doneCh)
	ticker := time.NewTicker(r.config.FlushInterval)
	defer ticker.Stop()
	batch := make([]*types.ModelCallLedger, 0, r.config.BatchSize)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		current := append([]*types.ModelCallLedger(nil), batch...)
		batch = batch[:0]
		r.flush(current)
	}

	for {
		select {
		case entry := <-r.queue:
			batch = append(batch, entry)
			if len(batch) >= r.config.BatchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-r.stopCh:
			for {
				select {
				case entry := <-r.queue:
					batch = append(batch, entry)
					if len(batch) >= r.config.BatchSize {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}

func (r *modelCallRecorder) flush(entries []*types.ModelCallLedger) {
	var lastErr error
	for attempt := 0; attempt <= r.config.RetryCount; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), r.config.WriteTimeout)
		lastErr = r.createBatch(ctx, entries)
		cancel()
		if lastErr == nil {
			r.written.Add(uint64(len(entries)))
			return
		}
		if attempt < r.config.RetryCount {
			time.Sleep(r.config.RetryBackoff)
		}
	}
	count := r.droppedDBError.Add(uint64(len(entries)))
	r.setLastError(lastErr)
	r.logDrop("db_error", count, lastErr)
}

func (r *modelCallRecorder) createBatch(ctx context.Context, entries []*types.ModelCallLedger) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("model call repository panic: %v", recovered)
		}
	}()
	if r.repo == nil {
		return fmt.Errorf("model call repository is nil")
	}
	return r.repo.CreateBatch(ctx, entries)
}

func (r *modelCallRecorder) Close(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.closeOnce.Do(func() {
		r.stateMu.Lock()
		r.closed = true
		close(r.stopCh)
		r.stateMu.Unlock()
	})
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-r.doneCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *modelCallRecorder) Stats() interfaces.ModelCallRecorderStats {
	if r == nil {
		return interfaces.ModelCallRecorderStats{}
	}
	stats := interfaces.ModelCallRecorderStats{
		Accepted: r.accepted.Load(), Written: r.written.Load(),
		DroppedQueueFull: r.droppedQueueFull.Load(), DroppedDBError: r.droppedDBError.Load(),
		DroppedMissingTenant: r.droppedMissingTenant.Load(), DroppedInvalid: r.droppedInvalid.Load(),
		DroppedClosed: r.droppedClosed.Load(), QueueDepth: len(r.queue),
	}
	if last := r.lastError.Load(); last != nil {
		stats.LastError = last.message
		stats.LastErrorAt = last.at
	}
	return stats
}

func (r *modelCallRecorder) setLastError(err error) {
	if err != nil {
		r.lastError.Store(&recorderLastError{message: err.Error(), at: time.Now()})
	}
}

func (r *modelCallRecorder) logDrop(reason string, count uint64, err error) {
	if count == 0 || count&(count-1) != 0 {
		return
	}
	ctx := context.Background()
	if err != nil {
		logger.Warnf(ctx, "[model-call-recorder] dropped reason=%s count=%d err=%v", reason, count, err)
		return
	}
	logger.Warnf(ctx, "[model-call-recorder] dropped reason=%s count=%d", reason, count)
}

func validCallType(callType modelcall.CallType) bool {
	switch callType {
	case modelcall.CallTypeChat, modelcall.CallTypeEmbedding, modelcall.CallTypeRerank,
		modelcall.CallTypeVLM, modelcall.CallTypeASR:
		return true
	default:
		return false
	}
}

func boundedDigest(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) != 64 {
		return ""
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return ""
		}
	}
	return value
}

func boundedLabel(value string, limit int, fallback string) string {
	value = strings.TrimSpace(value)
	var builder strings.Builder
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '_' || char == '-' || char == '.' {
			builder.WriteRune(char)
		}
		if builder.Len() >= limit {
			break
		}
	}
	if builder.Len() == 0 {
		return fallback
	}
	return builder.String()
}

func boundedASCII(value string, limit int) string {
	var builder strings.Builder
	for _, char := range strings.TrimSpace(value) {
		if char >= 0x20 && char <= 0x7e {
			builder.WriteRune(char)
		}
		if builder.Len() >= limit {
			break
		}
	}
	return builder.String()
}

func boundedUTF8(value string, limit int) string {
	value = strings.ToValidUTF8(strings.TrimSpace(value), "")
	if len(value) <= limit {
		return value
	}
	value = value[:limit]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}

func nonnegative(value int64) int64 { return maxInt64(0, value) }

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
