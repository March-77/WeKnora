package interfaces

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
)

var ErrModelCallSummaryTooLarge = errors.New("model call summary exceeds safe row limit")

type ModelCallRepository interface {
	CreateBatch(ctx context.Context, entries []*types.ModelCallLedger) error
	List(ctx context.Context, tenantID uint64, filter types.ModelCallFilter) ([]*types.ModelCallLedger, error)
	Count(ctx context.Context, tenantID uint64, filter types.ModelCallFilter) (int64, error)
	ListForSummary(ctx context.Context, tenantID uint64, filter types.ModelCallFilter, maxRows int) ([]*types.ModelCallLedger, error)
	CreatePriceVersion(ctx context.Context, price *types.ModelPriceVersion) error
	ListPriceVersions(ctx context.Context, tenantID uint64, modelID string) ([]*types.ModelPriceVersion, error)
	ResolvePriceVersion(ctx context.Context, tenantID uint64, modelID string, at time.Time) (*types.ModelPriceVersion, error)
	ListEffectivePriceVersionsForStartup(ctx context.Context, at time.Time) ([]*types.ModelPriceVersion, error)
}

type ModelCallRecorder interface {
	modelcall.Recorder
	Stats() ModelCallRecorderStats
	Close(ctx context.Context) error
}

type ModelCallRecorderStats struct {
	Accepted             uint64    `json:"accepted"`
	Written              uint64    `json:"written"`
	DroppedQueueFull     uint64    `json:"dropped_queue_full"`
	DroppedDBError       uint64    `json:"dropped_db_error"`
	DroppedMissingTenant uint64    `json:"dropped_missing_tenant"`
	DroppedInvalid       uint64    `json:"dropped_invalid"`
	DroppedClosed        uint64    `json:"dropped_closed"`
	QueueDepth           int       `json:"queue_depth"`
	LastError            string    `json:"last_error,omitempty"`
	LastErrorAt          time.Time `json:"last_error_at,omitempty"`
}

type ModelCallQueryService interface {
	List(ctx context.Context, tenantID uint64, filter types.ModelCallFilter) ([]*types.ModelCallLedger, error)
	Count(ctx context.Context, tenantID uint64, filter types.ModelCallFilter) (int64, error)
	Summary(ctx context.Context, tenantID uint64, filter types.ModelCallFilter, bucket types.ModelCallSummaryBucket) ([]types.ModelCallSummary, error)
	CreatePriceVersion(ctx context.Context, tenantID uint64, price *types.ModelPriceVersion) error
	ListPriceVersions(ctx context.Context, tenantID uint64, modelID string) ([]*types.ModelPriceVersion, error)
}
