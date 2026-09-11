package types

import "time"

// WikiPromptCacheExperimentCase is one page in a paired Wiki prompt-cache
// experiment. LegacyRenderedPrompt and PageLocal are supplied already rendered
// so the experiment executes byte-for-byte inputs instead of reimplementing
// historical templates in the API layer.
type WikiPromptCacheExperimentCase struct {
	CaseKey              string `json:"case_key"`
	LegacyRenderedPrompt string `json:"legacy_rendered_prompt"`
	PageLocal            string `json:"page_local"`
}

// WikiPromptCacheExperimentRequest runs the same fixed page set through the
// historical monolithic ordering and the stable-prefix ordering. ModelID is a
// tenant-scoped saved chat model; credentials never appear in this payload.
type WikiPromptCacheExperimentRequest struct {
	ExperimentID  string                          `json:"experiment_id,omitempty"`
	Budget        *EvaluationBudget               `json:"budget,omitempty"`
	ModelID       string                          `json:"model_id"`
	SystemRules   string                          `json:"system_rules"`
	SharedContext string                          `json:"shared_context"`
	Cases         []WikiPromptCacheExperimentCase `json:"cases"`
	Repetitions   int                             `json:"repetitions"`
	Temperature   float64                         `json:"temperature"`
	TopP          float64                         `json:"top_p,omitempty"`
	Seed          int                             `json:"seed"`
	MaxTokens     int                             `json:"max_tokens,omitempty"`
}

type WikiPromptCacheMeasurement struct {
	GeneratedAnswer    string            `json:"generated_answer"`
	FinishReason       string            `json:"finish_reason,omitempty"`
	CaseKey            string            `json:"case_key"`
	Variant            string            `json:"variant"`
	Repetition         int               `json:"repetition"`
	PrefixFingerprint  string            `json:"prefix_fingerprint"`
	DurationMS         int64             `json:"duration_ms"`
	FirstTokenMS       *int64            `json:"first_token_ms,omitempty"`
	PromptTokens       int               `json:"prompt_tokens"`
	CompletionTokens   int               `json:"completion_tokens"`
	CacheReadTokens    int               `json:"cache_read_tokens"`
	CacheWriteTokens   int               `json:"cache_write_tokens"`
	CacheStatus        PromptCacheStatus `json:"cache_status"`
	UsageReported      bool              `json:"usage_reported"`
	EstimatedCostNanos *int64            `json:"estimated_cost_nanos,omitempty"`
	CostStatus         string            `json:"cost_status"`
}

type WikiPromptCacheVariantSummary struct {
	Variant             string   `json:"variant"`
	Runs                int      `json:"runs"`
	UniquePrefixes      int      `json:"unique_prefixes"`
	ProviderCacheKnown  int      `json:"provider_cache_known"`
	ProviderCacheHits   int      `json:"provider_cache_hits"`
	CacheHitRate        *float64 `json:"cache_hit_rate,omitempty"`
	CacheReadTokens     int64    `json:"cache_read_tokens"`
	CacheWriteTokens    int64    `json:"cache_write_tokens"`
	AverageDurationMS   float64  `json:"average_duration_ms"`
	AverageFirstTokenMS *float64 `json:"average_first_token_ms,omitempty"`
	EstimatedCostNanos  int64    `json:"estimated_cost_nanos"`
	PricedMeasurements  int      `json:"priced_measurements"`
}

type WikiPromptCacheExperimentReport struct {
	RunID               string                          `json:"run_id,omitempty"`
	ModelID             string                          `json:"model_id,omitempty"`
	InputFingerprint    string                          `json:"input_fingerprint"`
	PriceVersion        string                          `json:"price_version,omitempty"`
	Currency            string                          `json:"currency,omitempty"`
	Repetitions         int                             `json:"repetitions"`
	CaseCount           int                             `json:"case_count"`
	TotalCalls          int                             `json:"total_calls"`
	StartedAt           time.Time                       `json:"started_at"`
	CompletedAt         time.Time                       `json:"completed_at"`
	Measurements        []WikiPromptCacheMeasurement    `json:"measurements"`
	Variants            []WikiPromptCacheVariantSummary `json:"variants"`
	CacheHitRate        *float64                        `json:"cache_hit_rate,omitempty"`
	CacheHitRateDeltaPP *float64                        `json:"cache_hit_rate_delta_pp,omitempty"`
	Conclusion          string                          `json:"conclusion"`
}
