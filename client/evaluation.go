// Package client provides the EvalOps API used by the CLI and web clients.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// EvaluationRunStatus is the durable execution status. GateStatus is separate:
// a run may succeed technically while failing its quality gate.
type EvaluationRunStatus string

const (
	EvaluationRunQueued     EvaluationRunStatus = "queued"
	EvaluationRunPreparing  EvaluationRunStatus = "preparing"
	EvaluationRunRunning    EvaluationRunStatus = "running"
	EvaluationRunCancelling EvaluationRunStatus = "cancelling"
	EvaluationRunCancelled  EvaluationRunStatus = "cancelled"
	EvaluationRunSucceeded  EvaluationRunStatus = "succeeded"
	EvaluationRunFailed     EvaluationRunStatus = "failed"
)

func (s EvaluationRunStatus) Terminal() bool {
	return s == EvaluationRunCancelled || s == EvaluationRunSucceeded || s == EvaluationRunFailed
}

type EvaluationGateStatus string

const (
	EvaluationGateNotEvaluated EvaluationGateStatus = "not_evaluated"
	EvaluationGatePass         EvaluationGateStatus = "pass"
	EvaluationGateFail         EvaluationGateStatus = "fail"
	EvaluationGateInconclusive EvaluationGateStatus = "inconclusive"
)

const EvaluationBenchmarkConfigVersion = 1

// EvaluationBenchmarkConfig is the versioned benchmark.yaml contract.
type EvaluationBenchmarkConfig struct {
	QualityProtocol         string                         `json:"quality_protocol,omitempty" yaml:"qualityProtocol,omitempty"`
	AnswerScoringVersion    string                         `json:"answer_scoring_version,omitempty" yaml:"answerScoringVersion,omitempty"`
	CorpusScope             string                         `json:"corpus_scope,omitempty" yaml:"corpusScope,omitempty"`
	EmbeddingCacheNamespace string                         `json:"embedding_cache_namespace,omitempty" yaml:"embeddingCacheNamespace,omitempty"`
	Budget                  *EvaluationBudget              `json:"budget,omitempty" yaml:"budget,omitempty"`
	EmbeddingCacheBypass    bool                           `json:"embedding_cache_bypass,omitempty" yaml:"embeddingCacheBypass,omitempty"`
	Version                 int                            `json:"version" yaml:"version"`
	Name                    string                         `json:"name" yaml:"name"`
	Dataset                 EvaluationDatasetConfig        `json:"dataset" yaml:"dataset"`
	KnowledgeBase           EvaluationKnowledgeBaseConfig  `json:"knowledge_base" yaml:"knowledgeBase"`
	Retrieval               EvaluationRetrievalConfig      `json:"retrieval" yaml:"retrieval"`
	Generation              EvaluationGenerationConfig     `json:"generation" yaml:"generation"`
	Judge                   *EvaluationJudgeConfig         `json:"judge,omitempty" yaml:"judge,omitempty"`
	Metrics                 []string                       `json:"metrics" yaml:"metrics"`
	Thresholds              map[string]EvaluationThreshold `json:"thresholds,omitempty" yaml:"thresholds,omitempty"`
	Compare                 *EvaluationCompareConfig       `json:"compare,omitempty" yaml:"compare,omitempty"`
	Seed                    int64                          `json:"seed,omitempty" yaml:"seed,omitempty"`
}

type EvaluationDatasetConfig struct {
	Path   string `json:"path" yaml:"path"`
	SHA256 string `json:"sha256" yaml:"sha256"`
	Format string `json:"format,omitempty" yaml:"format,omitempty"`
}

type EvaluationKnowledgeBaseConfig struct {
	Fixtures       string                   `json:"fixtures" yaml:"fixtures"`
	FixtureSHA256  string                   `json:"fixture_sha256,omitempty" yaml:"fixtureSha256,omitempty"`
	Chunking       EvaluationChunkingConfig `json:"chunking" yaml:"chunking"`
	EmbeddingRef   string                   `json:"embedding_ref,omitempty" yaml:"embeddingRef,omitempty"`
	VectorStoreRef string                   `json:"vector_store_ref,omitempty" yaml:"vectorStoreRef,omitempty"`
}

type EvaluationChunkingConfig struct {
	Size       int      `json:"size" yaml:"size"`
	Overlap    int      `json:"overlap" yaml:"overlap"`
	Strategy   string   `json:"strategy,omitempty" yaml:"strategy,omitempty"`
	Separators []string `json:"separators,omitempty" yaml:"separators,omitempty"`
}

type EvaluationRetrievalConfig struct {
	TopK             int     `json:"top_k" yaml:"topK"`
	VectorThreshold  float64 `json:"vector_threshold,omitempty" yaml:"vectorThreshold,omitempty"`
	Keyword          bool    `json:"keyword" yaml:"keyword"`
	KeywordThreshold float64 `json:"keyword_threshold,omitempty" yaml:"keywordThreshold,omitempty"`
	Rerank           bool    `json:"rerank" yaml:"rerank"`
	RerankModelRef   string  `json:"rerank_model_ref,omitempty" yaml:"rerankModelRef,omitempty"`
	RerankTopK       int     `json:"rerank_top_k,omitempty" yaml:"rerankTopK,omitempty"`
	RerankThreshold  float64 `json:"rerank_threshold,omitempty" yaml:"rerankThreshold,omitempty"`
}

type EvaluationGenerationConfig struct {
	Thinking        *bool   `json:"thinking,omitempty" yaml:"thinking,omitempty"`
	Prompt          string  `json:"prompt,omitempty" yaml:"prompt,omitempty"`
	ContextTemplate string  `json:"context_template,omitempty" yaml:"contextTemplate,omitempty"`
	ModelRef        string  `json:"model_ref" yaml:"modelRef"`
	Temperature     float64 `json:"temperature" yaml:"temperature"`
	Seed            int64   `json:"seed,omitempty" yaml:"seed,omitempty"`
	MaxTokens       int     `json:"max_tokens,omitempty" yaml:"maxTokens,omitempty"`
	PromptVersion   string  `json:"prompt_version,omitempty" yaml:"promptVersion,omitempty"`
}

type EvaluationJudgeConfig struct {
	ModelRef      string  `json:"model_ref" yaml:"modelRef"`
	PromptVersion string  `json:"prompt_version" yaml:"promptVersion"`
	Temperature   float64 `json:"temperature" yaml:"temperature"`
	Seed          int64   `json:"seed,omitempty" yaml:"seed,omitempty"`
	Repeats       int     `json:"repeats,omitempty" yaml:"repeats,omitempty"`
}

type EvaluationThreshold struct {
	Min           *float64 `json:"min,omitempty" yaml:"min,omitempty"`
	Max           *float64 `json:"max,omitempty" yaml:"max,omitempty"`
	MaxRegression *float64 `json:"max_regression,omitempty" yaml:"maxRegression,omitempty"`
	Comparator    string   `json:"comparator,omitempty" yaml:"comparator,omitempty"`
}

type EvaluationCompareConfig struct {
	BaselineRunID      string  `json:"baseline_run_id,omitempty" yaml:"baselineRunId,omitempty"`
	BootstrapSamples   int     `json:"bootstrap_samples,omitempty" yaml:"bootstrapSamples,omitempty"`
	ConfidenceLevel    float64 `json:"confidence_level,omitempty" yaml:"confidenceLevel,omitempty"`
	MinPairedCases     int     `json:"min_paired_cases,omitempty" yaml:"minPairedCases,omitempty"`
	FailOnInconclusive bool    `json:"fail_on_inconclusive,omitempty" yaml:"failOnInconclusive,omitempty"`
}

// EvaluationInputCase is one portable JSONL benchmark row. CaseKey is a stable
// caller-provided key, not a database identifier.
type EvaluationInputCase struct {
	CaseKey            string         `json:"case_key" yaml:"caseKey"`
	Question           string         `json:"question" yaml:"question"`
	ExpectedAnswer     string         `json:"expected_answer,omitempty" yaml:"expectedAnswer,omitempty"`
	RelevantPassageIDs []string       `json:"relevant_passage_ids,omitempty" yaml:"relevantPassageIds,omitempty"`
	Metadata           map[string]any `json:"metadata,omitempty" yaml:"metadata,omitempty"`
}

type EvaluationFixture struct {
	ID       string         `json:"id" yaml:"id"`
	Content  string         `json:"content" yaml:"content"`
	Metadata map[string]any `json:"metadata,omitempty" yaml:"metadata,omitempty"`
}

// EvaluationRunRequest is the self-contained, path-free payload sent to the
// server. The CLI resolves local files and verifies hashes before constructing
// it, so a server never interprets a client filesystem path.
type EvaluationRunRequest struct {
	Config        EvaluationBenchmarkConfig `json:"config"`
	DatasetCases  []EvaluationInputCase     `json:"dataset_cases"`
	Fixtures      []EvaluationFixture       `json:"fixtures"`
	DatasetHash   string                    `json:"dataset_hash"`
	FixtureHash   string                    `json:"fixture_hash"`
	BaselineRunID string                    `json:"baseline_run_id,omitempty"`
	RequestedBy   string                    `json:"requested_by,omitempty"`
}

// EvaluationRun is the stable SDK representation of one run.
type EvaluationRun struct {
	ID                  string               `json:"id"`
	TenantID            uint64               `json:"tenant_id"`
	Name                string               `json:"name"`
	ConfigVersion       int                  `json:"config_version"`
	Status              EvaluationRunStatus  `json:"status"`
	GateStatus          EvaluationGateStatus `json:"gate_status"`
	DatasetHash         string               `json:"dataset_hash"`
	FixtureHash         string               `json:"fixture_hash"`
	ConfigFingerprint   string               `json:"config_fingerprint"`
	ConfigSnapshot      map[string]any       `json:"config_snapshot"`
	EnvironmentSnapshot map[string]any       `json:"environment_snapshot"`
	ModelSnapshot       map[string]any       `json:"model_snapshot"`
	PriceSnapshot       map[string]any       `json:"price_snapshot"`
	SummarySnapshot     map[string]any       `json:"summary_snapshot"`
	PromptVersion       string               `json:"prompt_version"`
	ParserVersion       string               `json:"parser_version"`
	CodeCommit          string               `json:"code_commit"`
	ImageDigest         string               `json:"image_digest"`
	RandomSeed          int64                `json:"random_seed"`
	BaselineRunID       string               `json:"baseline_run_id,omitempty"`
	TotalCases          int                  `json:"total_cases"`
	CompletedCases      int                  `json:"completed_cases"`
	FailedCases         int                  `json:"failed_cases"`
	SkippedCases        int                  `json:"skipped_cases"`
	ErrorCode           string               `json:"error_code,omitempty"`
	ErrorMessage        string               `json:"error_message,omitempty"`
	QueuedAt            *time.Time           `json:"queued_at,omitempty"`
	StartedAt           *time.Time           `json:"started_at,omitempty"`
	CompletedAt         *time.Time           `json:"completed_at,omitempty"`
	CreatedAt           time.Time            `json:"created_at"`
	UpdatedAt           time.Time            `json:"updated_at"`
}

func (r EvaluationRun) Progress() int {
	if r.TotalCases <= 0 {
		return 0
	}
	done := r.CompletedCases + r.FailedCases + r.SkippedCases
	if done > r.TotalCases {
		done = r.TotalCases
	}
	return done * 100 / r.TotalCases
}

type EvaluationCase struct {
	ID                  string         `json:"id"`
	RunID               string         `json:"run_id"`
	CaseKey             string         `json:"case_key"`
	Ordinal             int            `json:"ordinal"`
	Question            string         `json:"question"`
	ExpectedAnswer      string         `json:"expected_answer"`
	ExpectedPassages    []string       `json:"expected_passages"`
	InputSnapshot       map[string]any `json:"input_snapshot"`
	Status              string         `json:"status"`
	Classification      string         `json:"classification,omitempty"`
	GeneratedAnswer     string         `json:"generated_answer,omitempty"`
	LastSuccessfulStage string         `json:"last_successful_stage,omitempty"`
	Attempt             int            `json:"attempt"`
	ErrorCode           string         `json:"error_code,omitempty"`
	ErrorMessage        string         `json:"error_message,omitempty"`
	StartedAt           *time.Time     `json:"started_at,omitempty"`
	CompletedAt         *time.Time     `json:"completed_at,omitempty"`
}

type EvaluationStage struct {
	ID             string         `json:"id"`
	RunID          string         `json:"run_id"`
	CaseID         string         `json:"case_id"`
	StageName      string         `json:"stage_name"`
	Attempt        int            `json:"attempt"`
	Status         string         `json:"status"`
	InputSummary   map[string]any `json:"input_summary"`
	OutputSnapshot map[string]any `json:"output_snapshot"`
	UsageSnapshot  map[string]any `json:"usage_snapshot"`
	DurationMS     int64          `json:"duration_ms"`
	ErrorCode      string         `json:"error_code,omitempty"`
	ErrorMessage   string         `json:"error_message,omitempty"`
}

type EvaluationMetric struct {
	ID            string         `json:"id"`
	RunID         string         `json:"run_id"`
	CaseID        string         `json:"case_id,omitempty"`
	Category      string         `json:"category"`
	MetricName    string         `json:"metric_name"`
	MetricVersion string         `json:"metric_version"`
	Value         *float64       `json:"value,omitempty"`
	Unit          string         `json:"unit,omitempty"`
	SampleCount   int            `json:"sample_count"`
	CILow         *float64       `json:"ci_low,omitempty"`
	CIHigh        *float64       `json:"ci_high,omitempty"`
	Comparator    string         `json:"comparator,omitempty"`
	Metadata      map[string]any `json:"metadata"`
}

type EvaluationGateMetric struct {
	Metric         string               `json:"metric"`
	Status         EvaluationGateStatus `json:"status"`
	Reason         string               `json:"reason"`
	CandidateMean  float64              `json:"candidate_mean"`
	BaselineMean   *float64             `json:"baseline_mean,omitempty"`
	Regression     *float64             `json:"regression,omitempty"`
	RegressionLow  *float64             `json:"regression_ci_low,omitempty"`
	RegressionHigh *float64             `json:"regression_ci_high,omitempty"`
	SampleCount    int                  `json:"sample_count"`
	Confidence     float64              `json:"confidence"`
}

type EvaluationGate struct {
	Pairing       map[string]any         `json:"pairing,omitempty"`
	Status        EvaluationGateStatus   `json:"status"`
	BaselineRunID string                 `json:"baseline_run_id,omitempty"`
	Reason        string                 `json:"reason,omitempty"`
	Reasons       []string               `json:"reasons,omitempty"`
	Rules         []EvaluationGateMetric `json:"rules,omitempty"`
	Metrics       []EvaluationGateMetric `json:"metrics"`
}

type EvaluationRunDetail struct {
	BudgetUsage json.RawMessage    `json:"budget_usage,omitempty"`
	Run         EvaluationRun      `json:"run"`
	Metrics     []EvaluationMetric `json:"metrics"`
	Gate        EvaluationGate     `json:"gate"`
}

// ModelCall contains the safe drill-down fields included in case detail.
type ModelCall struct {
	ID                  string    `json:"id"`
	CallType            string    `json:"call_type"`
	Purpose             string    `json:"purpose"`
	Provider            string    `json:"provider"`
	ModelName           string    `json:"model_name"`
	UsageSource         string    `json:"usage_source"`
	ProviderCacheStatus string    `json:"provider_cache_status"`
	LatencyMS           int64     `json:"duration_ms"`
	FirstTokenMS        *int64    `json:"first_token_ms,omitempty"`
	EstimatedCostNanos  int64     `json:"estimated_cost_nanos"`
	Currency            string    `json:"currency,omitempty"`
	Outcome             string    `json:"outcome"`
	CreatedAt           time.Time `json:"created_at"`
}

type EvaluationCaseDetail struct {
	Case    EvaluationCase     `json:"case"`
	Stages  []EvaluationStage  `json:"stages"`
	Metrics []EvaluationMetric `json:"metrics"`
	Calls   []ModelCall        `json:"calls,omitempty"`
}

type EvaluationRunComparison struct {
	BaselineRunID          string                         `json:"baseline_run_id"`
	CandidateRunID         string                         `json:"candidate_run_id"`
	Gate                   EvaluationGate                 `json:"gate"`
	Metrics                []EvaluationMetricDelta        `json:"metrics"`
	WorstCases             []EvaluationWorstCase          `json:"worst_cases"`
	FingerprintDifferences []EvaluationSnapshotDifference `json:"fingerprint_differences"`
}

type EvaluationMetricDelta struct {
	MetricName     string               `json:"metric_name"`
	MetricVersion  string               `json:"metric_version"`
	Comparator     string               `json:"comparator"`
	BaselineValue  *float64             `json:"baseline_value,omitempty"`
	CandidateValue *float64             `json:"candidate_value,omitempty"`
	Delta          *float64             `json:"delta,omitempty"`
	CILow          *float64             `json:"ci_low,omitempty"`
	CIHigh         *float64             `json:"ci_high,omitempty"`
	PairedCases    int                  `json:"paired_cases"`
	GateStatus     EvaluationGateStatus `json:"gate_status"`
	Reason         string               `json:"reason,omitempty"`
}

type EvaluationWorstCase struct {
	ID             string  `json:"id"`
	CaseKey        string  `json:"case_key"`
	Question       string  `json:"question"`
	Classification string  `json:"classification"`
	MetricName     string  `json:"metric_name"`
	BaselineValue  float64 `json:"baseline_value"`
	CandidateValue float64 `json:"candidate_value"`
	Regression     float64 `json:"regression"`
}

type EvaluationSnapshotDifference struct {
	Key       string `json:"key"`
	Baseline  any    `json:"baseline,omitempty"`
	Candidate any    `json:"candidate,omitempty"`
}

type EvaluationRunListOptions struct {
	Status string
	Limit  int
	Offset int
}

type EvaluationRunList struct {
	Items []EvaluationRun `json:"items"`
	Total int             `json:"total"`
}

type EvaluationCaseList struct {
	Items []EvaluationCase `json:"items"`
	Total int              `json:"total"`
}

type WikiPromptCacheExperimentCase struct {
	CaseKey              string `json:"case_key"`
	LegacyRenderedPrompt string `json:"legacy_rendered_prompt"`
	PageLocal            string `json:"page_local"`
}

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
	GeneratedAnswer    string `json:"generated_answer"`
	FinishReason       string `json:"finish_reason,omitempty"`
	CaseKey            string `json:"case_key"`
	Variant            string `json:"variant"`
	Repetition         int    `json:"repetition"`
	PrefixFingerprint  string `json:"prefix_fingerprint"`
	DurationMS         int64  `json:"duration_ms"`
	FirstTokenMS       *int64 `json:"first_token_ms,omitempty"`
	PromptTokens       int    `json:"prompt_tokens"`
	CompletionTokens   int    `json:"completion_tokens"`
	CacheReadTokens    int    `json:"cache_read_tokens"`
	CacheWriteTokens   int    `json:"cache_write_tokens"`
	CacheStatus        string `json:"cache_status"`
	UsageReported      bool   `json:"usage_reported"`
	EstimatedCostNanos *int64 `json:"estimated_cost_nanos,omitempty"`
	CostStatus         string `json:"cost_status"`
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

type apiEnvelope[T any] struct {
	Success bool   `json:"success"`
	Data    T      `json:"data"`
	Message string `json:"message,omitempty"`
}

func (c *Client) CreateEvaluationRun(ctx context.Context, request *EvaluationRunRequest) (*EvaluationRun, error) {
	resp, err := c.doRequest(ctx, http.MethodPost, "/api/v1/evaluation/runs", request, nil)
	if err != nil {
		return nil, err
	}
	var envelope apiEnvelope[EvaluationRun]
	if err := parseResponse(resp, &envelope); err != nil {
		return nil, err
	}
	if !envelope.Success {
		return nil, fmt.Errorf("evaluation run creation was not successful: %s", envelope.Message)
	}
	return &envelope.Data, nil
}

func (c *Client) ListEvaluationRuns(ctx context.Context, options EvaluationRunListOptions) (*EvaluationRunList, error) {
	query := url.Values{}
	if options.Status != "" {
		query.Set("status", options.Status)
	}
	if options.Limit > 0 {
		query.Set("limit", strconv.Itoa(options.Limit))
	}
	if options.Offset > 0 {
		query.Set("offset", strconv.Itoa(options.Offset))
	}
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/v1/evaluation/runs", nil, query)
	if err != nil {
		return nil, err
	}
	var envelope apiEnvelope[EvaluationRunList]
	if err := parseResponse(resp, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) GetEvaluationRun(ctx context.Context, runID string) (*EvaluationRunDetail, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/v1/evaluation/runs/"+url.PathEscape(runID), nil, nil)
	if err != nil {
		return nil, err
	}
	var envelope apiEnvelope[EvaluationRunDetail]
	if err := parseResponse(resp, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) ListEvaluationCases(ctx context.Context, runID string, limit, offset int) (*EvaluationCaseList, error) {
	query := url.Values{}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		query.Set("offset", strconv.Itoa(offset))
	}
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/v1/evaluation/runs/"+url.PathEscape(runID)+"/cases", nil, query)
	if err != nil {
		return nil, err
	}
	var envelope apiEnvelope[EvaluationCaseList]
	if err := parseResponse(resp, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) GetEvaluationCase(ctx context.Context, runID, caseID string) (*EvaluationCaseDetail, error) {
	path := "/api/v1/evaluation/runs/" + url.PathEscape(runID) + "/cases/" + url.PathEscape(caseID)
	resp, err := c.doRequest(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, err
	}
	var envelope apiEnvelope[EvaluationCaseDetail]
	if err := parseResponse(resp, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) CompareEvaluationRuns(ctx context.Context, baselineRunID, candidateRunID string) (*EvaluationRunComparison, error) {
	query := url.Values{}
	query.Set("baseline_run_id", baselineRunID)
	query.Set("candidate_run_id", candidateRunID)
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/v1/evaluation/compare", nil, query)
	if err != nil {
		return nil, err
	}
	var envelope apiEnvelope[EvaluationRunComparison]
	if err := parseResponse(resp, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) RunWikiPromptCacheExperiment(
	ctx context.Context, request *WikiPromptCacheExperimentRequest,
) (*WikiPromptCacheExperimentReport, error) {
	resp, err := c.doRequest(ctx, http.MethodPost, "/api/v1/evaluation/experiments/wiki-prompt-cache", request, nil)
	if err != nil {
		return nil, err
	}
	var envelope apiEnvelope[WikiPromptCacheExperimentReport]
	if err := parseResponse(resp, &envelope); err != nil {
		return nil, err
	}
	if !envelope.Success {
		return nil, fmt.Errorf("wiki prompt-cache experiment was not successful: %s", envelope.Message)
	}
	return &envelope.Data, nil
}

func (c *Client) CancelEvaluationRun(ctx context.Context, runID string) (*EvaluationRun, error) {
	resp, err := c.doRequest(ctx, http.MethodPost, "/api/v1/evaluation/runs/"+url.PathEscape(runID)+"/cancel", struct{}{}, nil)
	if err != nil {
		return nil, err
	}
	var envelope apiEnvelope[EvaluationRun]
	if err := parseResponse(resp, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

// Legacy compatibility types and methods. They now reflect the actual server
// wire format instead of the previous drifted flat response.
type EvaluationRequest struct {
	DatasetID        string `json:"dataset_id"`
	KnowledgeBaseID  string `json:"knowledge_base_id,omitempty"`
	EmbeddingModelID string `json:"embedding_id,omitempty"`
	ChatModelID      string `json:"chat_id,omitempty"`
	RerankModelID    string `json:"rerank_id,omitempty"`
}

type EvaluationTask struct {
	ID        string    `json:"id"`
	TenantID  uint64    `json:"tenant_id"`
	DatasetID string    `json:"dataset_id"`
	StartTime time.Time `json:"start_time"`
	Status    int       `json:"status"`
	ErrorMsg  string    `json:"err_msg,omitempty"`
	Total     int       `json:"total,omitempty"`
	Finished  int       `json:"finished,omitempty"`
}

type EvaluationResult struct {
	Task   *EvaluationTask `json:"task"`
	Params map[string]any  `json:"params,omitempty"`
	Metric map[string]any  `json:"metric,omitempty"`
}

func (c *Client) StartEvaluation(ctx context.Context, request *EvaluationRequest) (*EvaluationTask, error) {
	resp, err := c.doRequest(ctx, http.MethodPost, "/api/v1/evaluation", request, nil)
	if err != nil {
		return nil, err
	}
	var envelope apiEnvelope[EvaluationResult]
	if err := parseResponse(resp, &envelope); err != nil {
		return nil, err
	}
	if envelope.Data.Task == nil {
		return nil, fmt.Errorf("evaluation response did not contain a task")
	}
	return envelope.Data.Task, nil
}

func (c *Client) GetEvaluationResult(ctx context.Context, taskID string) (*EvaluationResult, error) {
	query := url.Values{}
	query.Set("task_id", taskID)
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/v1/evaluation", nil, query)
	if err != nil {
		return nil, err
	}
	var envelope apiEnvelope[EvaluationResult]
	if err := parseResponse(resp, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

// EvaluationBudget is the server-enforced conservative provider reservation policy.
type EvaluationBudget struct {
	AllowPaid        bool   `json:"allow_paid" yaml:"allowPaid"`
	MaxCalls         int64  `json:"max_calls" yaml:"maxCalls"`
	MaxCostNanos     int64  `json:"max_cost_nanos" yaml:"maxCostNanos"`
	PerCallCostNanos int64  `json:"per_call_cost_nanos" yaml:"perCallCostNanos"`
	MaxInputBytes    int64  `json:"max_input_bytes" yaml:"maxInputBytes"`
	MaxOutputTokens  int64  `json:"max_output_tokens" yaml:"maxOutputTokens"`
	Currency         string `json:"currency" yaml:"currency"`
}
