package types

import "time"

// ModelCallLedger is one immutable, payload-free logical model invocation.
// Provider prompt-cache accounting and application embedding-cache accounting
// are deliberately separate because an embedding batch can partially hit.
type ModelCallLedger struct {
	ProviderRequests   int64   `json:"provider_requests" gorm:"not null;default:0"`
	ID                 string  `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID           uint64  `json:"tenant_id" gorm:"not null;index:idx_model_call_ledgers_tenant_created,priority:1;index:idx_model_call_ledgers_tenant_model_created,priority:1;index:idx_model_call_ledgers_tenant_purpose_created,priority:1"`
	ModelOwnerTenantID *uint64 `json:"model_owner_tenant_id,omitempty"`
	RequestID          string  `json:"request_id,omitempty" gorm:"type:varchar(128);not null;default:''"`
	RunID              string  `json:"run_id,omitempty" gorm:"type:varchar(64);not null;default:''"`
	CaseID             string  `json:"case_id,omitempty" gorm:"type:varchar(64);not null;default:''"`
	SessionID          string  `json:"session_id,omitempty" gorm:"type:varchar(64);not null;default:''"`
	TraceID            string  `json:"trace_id,omitempty" gorm:"type:varchar(64);not null;default:''"`
	Purpose            string  `json:"purpose" gorm:"type:varchar(64);not null;default:'unspecified';index:idx_model_call_ledgers_tenant_purpose_created,priority:2"`
	CallType           string  `json:"call_type" gorm:"type:varchar(16);not null"`
	Provider           string  `json:"provider,omitempty" gorm:"type:varchar(64);not null;default:''"`
	ModelID            string  `json:"model_id,omitempty" gorm:"type:varchar(64);not null;default:'';index:idx_model_call_ledgers_tenant_model_created,priority:2"`
	ModelName          string  `json:"model_name,omitempty" gorm:"type:varchar(255);not null;default:''"`
	ConfigFingerprint  string  `json:"config_fingerprint,omitempty" gorm:"type:char(64);not null;default:''"`
	PrefixFingerprint  string  `json:"prefix_fingerprint,omitempty" gorm:"type:char(64);not null;default:''"`

	InputItems  int64 `json:"input_items" gorm:"not null;default:0"`
	InputBytes  int64 `json:"input_bytes" gorm:"not null;default:0"`
	ImageCount  int64 `json:"image_count" gorm:"not null;default:0"`
	AudioMillis int64 `json:"audio_millis" gorm:"not null;default:0"`

	PromptTokens        int64  `json:"prompt_tokens" gorm:"not null;default:0"`
	CompletionTokens    int64  `json:"completion_tokens" gorm:"not null;default:0"`
	TotalTokens         int64  `json:"total_tokens" gorm:"not null;default:0"`
	CacheReadTokens     int64  `json:"cache_read_tokens" gorm:"not null;default:0"`
	CacheWriteTokens    int64  `json:"cache_write_tokens" gorm:"not null;default:0"`
	CacheMissTokens     int64  `json:"cache_miss_tokens" gorm:"not null;default:0"`
	EmbeddingTokens     int64  `json:"embedding_tokens" gorm:"not null;default:0"`
	UsageSource         string `json:"usage_source" gorm:"type:varchar(16);not null;default:'unknown'"`
	ProviderCacheStatus string `json:"provider_cache_status" gorm:"type:varchar(16);not null;default:'unreported'"`

	AppCacheHits         int64 `json:"app_cache_hits" gorm:"not null;default:0"`
	AppCacheMisses       int64 `json:"app_cache_misses" gorm:"not null;default:0"`
	AppCacheBytesRead    int64 `json:"app_cache_bytes_read" gorm:"not null;default:0"`
	AppCacheBytesWritten int64 `json:"app_cache_bytes_written" gorm:"not null;default:0"`

	DurationMS         int64     `json:"duration_ms" gorm:"not null;default:0"`
	FirstTokenMS       *int64    `json:"first_token_ms,omitempty"`
	Outcome            string    `json:"outcome" gorm:"type:varchar(16);not null"`
	StatusCode         *int      `json:"status_code,omitempty"`
	ErrorType          string    `json:"error_type,omitempty" gorm:"type:varchar(64);not null;default:''"`
	PriceVersion       string    `json:"price_version,omitempty" gorm:"type:varchar(64);not null;default:''"`
	PriceSnapshot      JSON      `json:"price_snapshot,omitempty" gorm:"type:jsonb"`
	EstimatedCostNanos int64     `json:"estimated_cost_nanos" gorm:"not null;default:0"`
	Currency           string    `json:"currency,omitempty" gorm:"type:varchar(8);not null;default:''"`
	CostStatus         string    `json:"cost_status" gorm:"type:varchar(24);not null;default:'unpriced'"`
	CreatedAt          time.Time `json:"created_at" gorm:"not null;index:idx_model_call_ledgers_tenant_created,priority:2,sort:desc;index:idx_model_call_ledgers_tenant_model_created,priority:3,sort:desc;index:idx_model_call_ledgers_tenant_purpose_created,priority:3,sort:desc"`
}

func (ModelCallLedger) TableName() string { return "model_call_ledgers" }

// ModelPriceVersion is append-only. Rates is the JSON representation of a
// modelcall.PriceSnapshot's rates array; credentials never belong here.
type ModelPriceVersion struct {
	ID            string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID      uint64    `json:"tenant_id" gorm:"not null;uniqueIndex:idx_model_price_version_unique,priority:1;index:idx_model_price_versions_effective,priority:1"`
	ModelID       string    `json:"model_id" gorm:"type:varchar(64);not null;uniqueIndex:idx_model_price_version_unique,priority:2;index:idx_model_price_versions_effective,priority:2"`
	Version       string    `json:"version" gorm:"type:varchar(64);not null;uniqueIndex:idx_model_price_version_unique,priority:3"`
	Currency      string    `json:"currency" gorm:"type:varchar(8);not null"`
	Rates         JSON      `json:"rates" gorm:"type:jsonb;not null"`
	EffectiveFrom time.Time `json:"effective_from" gorm:"not null;index:idx_model_price_versions_effective,priority:3,sort:desc"`
	CreatedAt     time.Time `json:"created_at" gorm:"not null"`
}

func (ModelPriceVersion) TableName() string { return "model_price_versions" }

type ModelCallFilter struct {
	From        time.Time
	To          time.Time
	ModelID     string
	Purpose     string
	CallType    string
	Provider    string
	RunID       string
	CaseID      string
	RequestID   string
	Outcome     string
	CacheStatus string
	After       time.Time
	Limit       int
	Offset      int
}

type ModelCallSummaryBucket string

const (
	ModelCallSummaryNone ModelCallSummaryBucket = "none"
	ModelCallSummaryHour ModelCallSummaryBucket = "hour"
	ModelCallSummaryDay  ModelCallSummaryBucket = "day"
)

type ModelCallSummary struct {
	UnpricedCalls      int64     `json:"unpriced_calls"`
	ProviderRequests   int64     `json:"provider_requests"`
	BucketStart        time.Time `json:"bucket_start,omitempty"`
	ModelID            string    `json:"model_id,omitempty"`
	ModelName          string    `json:"model_name,omitempty"`
	Purpose            string    `json:"purpose"`
	CallType           string    `json:"call_type"`
	Currency           string    `json:"currency,omitempty"`
	Calls              int64     `json:"calls"`
	Errors             int64     `json:"errors"`
	ProviderCacheHits  int64     `json:"provider_cache_hits"`
	ProviderCacheKnown int64     `json:"provider_cache_known"`
	AppCacheHits       int64     `json:"app_cache_hits"`
	AppCacheMisses     int64     `json:"app_cache_misses"`
	PromptTokens       int64     `json:"prompt_tokens"`
	CompletionTokens   int64     `json:"completion_tokens"`
	TotalTokens        int64     `json:"total_tokens"`
	EmbeddingTokens    int64     `json:"embedding_tokens"`
	EstimatedCostNanos int64     `json:"estimated_cost_nanos"`
	DurationP95MS      int64     `json:"duration_p95_ms"`
}
