package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

const (
	EvaluationBenchmarkConfigVersion = 1
	EvaluationMaxChunkSize           = 1 << 20
	EvaluationMaxRetrievalTopK       = 1_000
	EvaluationMaxGenerationTokens    = 32_768
	EvaluationMaxJudgeRepeats        = 10
)

// EvaluationBenchmarkConfig is the versioned, portable benchmark contract used
// by both the API and CLI. Paths are relative to the benchmark file on the
// client; a remote client must upload their content rather than asking the
// server to open the client's filesystem.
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

// EvaluationThreshold supports both absolute floors/ceilings and relative
// regression. Nil distinguishes an omitted rule from an explicit zero.
type EvaluationThreshold struct {
	Min           *float64                   `json:"min,omitempty" yaml:"min,omitempty"`
	Max           *float64                   `json:"max,omitempty" yaml:"max,omitempty"`
	MaxRegression *float64                   `json:"max_regression,omitempty" yaml:"maxRegression,omitempty"`
	Comparator    EvaluationMetricComparator `json:"comparator,omitempty" yaml:"comparator,omitempty"`
}

type EvaluationCompareConfig struct {
	BaselineRunID      string  `json:"baseline_run_id,omitempty" yaml:"baselineRunId,omitempty"`
	BootstrapSamples   int     `json:"bootstrap_samples,omitempty" yaml:"bootstrapSamples,omitempty"`
	ConfidenceLevel    float64 `json:"confidence_level,omitempty" yaml:"confidenceLevel,omitempty"`
	MinPairedCases     int     `json:"min_paired_cases,omitempty" yaml:"minPairedCases,omitempty"`
	FailOnInconclusive bool    `json:"fail_on_inconclusive,omitempty" yaml:"failOnInconclusive,omitempty"`
}

// EvaluationDatasetCase is the normalized JSONL record persisted into an
// EvaluationCase. Relevant passage ids are stable fixture ids, never transient
// chunk UUIDs.
type EvaluationDatasetCase struct {
	CaseKey            string         `json:"case_key" yaml:"caseKey"`
	Question           string         `json:"question" yaml:"question"`
	ExpectedAnswer     string         `json:"expected_answer" yaml:"expectedAnswer"`
	RelevantPassageIDs []string       `json:"relevant_passage_ids" yaml:"relevantPassageIds"`
	Metadata           map[string]any `json:"metadata,omitempty" yaml:"metadata,omitempty"`
}

// EvaluationFixture carries the immutable fixture content to a remote EvalOps
// worker. ID is the stable value referenced by RelevantPassageIDs; Metadata
// may describe source/title/section but must not contain runtime credentials.
type EvaluationFixture struct {
	ID       string         `json:"id" yaml:"id"`
	Content  string         `json:"content" yaml:"content"`
	Metadata map[string]any `json:"metadata,omitempty" yaml:"metadata,omitempty"`
}

// EvaluationCreateRunRequest is the service-level DTO after a benchmark bundle
// has been decoded and content hashes have been verified.
type EvaluationCreateRunRequest struct {
	Config        EvaluationBenchmarkConfig `json:"config"`
	DatasetCases  []EvaluationDatasetCase   `json:"dataset_cases"`
	Fixtures      []EvaluationFixture       `json:"fixtures"`
	DatasetHash   string                    `json:"dataset_hash"`
	FixtureHash   string                    `json:"fixture_hash"`
	BaselineRunID string                    `json:"baseline_run_id,omitempty"`
	RequestedBy   string                    `json:"requested_by,omitempty"`
}

type EvaluationCompareRequest struct {
	BaselineRunID  string `json:"baseline_run_id"`
	CandidateRunID string `json:"candidate_run_id"`
}

type EvaluationMetricDelta struct {
	MetricName     string                     `json:"metric_name"`
	MetricVersion  string                     `json:"metric_version"`
	Comparator     EvaluationMetricComparator `json:"comparator"`
	BaselineValue  *float64                   `json:"baseline_value,omitempty"`
	CandidateValue *float64                   `json:"candidate_value,omitempty"`
	Delta          *float64                   `json:"delta,omitempty"`
	CILow          *float64                   `json:"ci_low,omitempty"`
	CIHigh         *float64                   `json:"ci_high,omitempty"`
	PairedCases    int                        `json:"paired_cases"`
	GateStatus     EvaluationGateStatus       `json:"gate_status"`
	Reason         string                     `json:"reason,omitempty"`
}

type EvaluationCompareResult struct {
	BaselineRunID          string                         `json:"baseline_run_id"`
	CandidateRunID         string                         `json:"candidate_run_id"`
	GateStatus             EvaluationGateStatus           `json:"gate_status"`
	Status                 EvaluationGateStatus           `json:"status"`
	Gate                   EvaluationGateResult           `json:"gate"`
	Metrics                []EvaluationMetricDelta        `json:"metrics"`
	WorstCases             []EvaluationWorstCase          `json:"worst_cases"`
	FingerprintDifferences []EvaluationSnapshotDifference `json:"fingerprint_differences"`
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

// EvaluationGateRuleResult is the stable API representation of one gate
// decision. It mirrors the infrastructure-independent evalops result without
// coupling API clients to an internal package.
type EvaluationGateRuleResult struct {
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

type EvaluationGateResult struct {
	Pairing       *EvaluationPairingEvidence `json:"pairing,omitempty"`
	Status        EvaluationGateStatus       `json:"status"`
	BaselineRunID string                     `json:"baseline_run_id,omitempty"`
	Reason        string                     `json:"reason,omitempty"`
	Reasons       []string                   `json:"reasons,omitempty"`
	Rules         []EvaluationGateRuleResult `json:"rules"`
	// Metrics is a compatibility alias used by the Go SDK released with the
	// first EvalOps preview. New clients should consume Rules.
	Metrics []EvaluationGateRuleResult `json:"metrics,omitempty"`
}

type EvaluationRunDetail struct {
	BudgetUsage *EvaluationBudgetUsage   `json:"budget_usage,omitempty"`
	Run         *EvaluationRun           `json:"run"`
	Metrics     []*EvaluationMetricValue `json:"metrics"`
	Gate        EvaluationGateResult     `json:"gate"`
	Progress    EvaluationProgress       `json:"progress"`
}

// EvaluationPairingEvidence distinguishes independent questions from expanded scenarios.
type EvaluationPairingEvidence struct {
	Protocol           string                             `json:"protocol"`
	SamplingUnit       string                             `json:"sampling_unit"`
	CandidateOriginals int                                `json:"candidate_originals"`
	BaselineOriginals  int                                `json:"baseline_originals"`
	CandidateExpanded  int                                `json:"candidate_expanded"`
	BaselineExpanded   int                                `json:"baseline_expanded"`
	Metrics            map[string]EvaluationPairingMetric `json:"metrics"`
}

// EvaluationPairingMetric records only complete original-question pairs.
type EvaluationPairingMetric struct {
	PairedOriginals int               `json:"paired_originals"`
	PairedExpanded  int               `json:"paired_expanded"`
	Excluded        map[string]string `json:"excluded,omitempty"`
}

type EvaluationProgress struct {
	Completed int     `json:"completed"`
	Total     int     `json:"total"`
	Percent   float64 `json:"percent"`
}

type EvaluationCaseDetail struct {
	Case    *EvaluationCase          `json:"case"`
	Stages  []*EvaluationStage       `json:"stages"`
	Metrics []*EvaluationMetricValue `json:"metrics"`
	Calls   []*ModelCallLedger       `json:"calls,omitempty"`
}

type EvaluationRunTaskPayload struct {
	TenantID  uint64 `json:"tenant_id"`
	RunID     string `json:"run_id"`
	Initiator string `json:"initiator,omitempty"`
}

func (c *EvaluationBenchmarkConfig) ApplyDefaults() {
	if c == nil {
		return
	}
	if c.Version == 0 {
		c.Version = EvaluationBenchmarkConfigVersion
	}
	if strings.TrimSpace(c.Dataset.Format) == "" {
		c.Dataset.Format = "jsonl"
	}
	if c.Judge != nil && c.Judge.Repeats == 0 {
		c.Judge.Repeats = 1
	}
	if c.Compare != nil {
		if c.Compare.BootstrapSamples == 0 {
			c.Compare.BootstrapSamples = 10_000
		}
		if c.Compare.ConfidenceLevel == 0 {
			c.Compare.ConfidenceLevel = 0.95
		}
		if c.Compare.MinPairedCases == 0 {
			c.Compare.MinPairedCases = 30
		}
	}
}

func (c EvaluationBenchmarkConfig) Validate() error {
	if c.QualityProtocol != "" && c.QualityProtocol != "public-quality-v2" {
		return errors.New("evaluation benchmark: unsupported qualityProtocol")
	}
	if c.QualityProtocol == "public-quality-v2" && (c.AnswerScoringVersion != "v2" || c.Compare == nil) {
		return errors.New("evaluation benchmark: public-quality-v2 requires answerScoringVersion v2 and compare")
	}
	if c.AnswerScoringVersion != "" && c.AnswerScoringVersion != "v1" && c.AnswerScoringVersion != "v2" {
		return errors.New("answerScoringVersion must be v1 or v2")
	}
	if c.CorpusScope != "" && c.CorpusScope != "pooled" && c.CorpusScope != "case" {
		return errors.New("corpusScope must be pooled or case")
	}
	if len(c.EmbeddingCacheNamespace) > 128 {
		return errors.New("embeddingCacheNamespace exceeds 128 bytes")
	}
	if c.Budget != nil {
		if err := c.Budget.Validate(); err != nil {
			return err
		}
	}
	if c.Version != EvaluationBenchmarkConfigVersion {
		return fmt.Errorf("evaluation benchmark: unsupported version %d", c.Version)
	}
	if strings.TrimSpace(c.Name) == "" {
		return errors.New("evaluation benchmark: name is required")
	}
	if strings.TrimSpace(c.Dataset.Path) == "" {
		return errors.New("evaluation benchmark: dataset.path is required")
	}
	if !validEvaluationSHA256(c.Dataset.SHA256) {
		return errors.New("evaluation benchmark: dataset.sha256 must be 64 hexadecimal characters")
	}
	if strings.TrimSpace(c.KnowledgeBase.Fixtures) == "" {
		return errors.New("evaluation benchmark: knowledgeBase.fixtures is required")
	}
	if c.KnowledgeBase.FixtureSHA256 != "" && !validEvaluationSHA256(c.KnowledgeBase.FixtureSHA256) {
		return errors.New("evaluation benchmark: knowledgeBase.fixtureSha256 must be 64 hexadecimal characters")
	}
	if c.KnowledgeBase.Chunking.Size <= 0 {
		return errors.New("evaluation benchmark: chunking.size must be positive")
	}
	if c.KnowledgeBase.Chunking.Size > EvaluationMaxChunkSize {
		return fmt.Errorf("evaluation benchmark: chunking.size must not exceed %d", EvaluationMaxChunkSize)
	}
	if c.KnowledgeBase.Chunking.Overlap < 0 || c.KnowledgeBase.Chunking.Overlap >= c.KnowledgeBase.Chunking.Size {
		return errors.New("evaluation benchmark: chunking.overlap must be non-negative and smaller than size")
	}
	if c.Retrieval.TopK <= 0 || c.Retrieval.TopK > EvaluationMaxRetrievalTopK {
		return fmt.Errorf("evaluation benchmark: retrieval.topK must be in 1..%d", EvaluationMaxRetrievalTopK)
	}
	if c.Retrieval.Rerank && (c.Retrieval.RerankTopK <= 0 || c.Retrieval.RerankTopK > c.Retrieval.TopK) {
		return errors.New("evaluation benchmark: rerankTopK must be positive and no greater than topK when rerank is enabled")
	}
	if strings.TrimSpace(c.Generation.ModelRef) == "" {
		return errors.New("evaluation benchmark: generation.modelRef is required")
	}
	if !validEvaluationTemperature(c.Generation.Temperature) {
		return errors.New("evaluation benchmark: generation.temperature must be finite and in 0..2")
	}
	if c.Generation.MaxTokens < 0 || c.Generation.MaxTokens > EvaluationMaxGenerationTokens {
		return fmt.Errorf("evaluation benchmark: generation.maxTokens must be in 0..%d", EvaluationMaxGenerationTokens)
	}
	if len(c.Metrics) == 0 {
		return errors.New("evaluation benchmark: at least one metric is required")
	}
	seen := make(map[string]struct{}, len(c.Metrics))
	for _, name := range c.Metrics {
		name = strings.TrimSpace(name)
		if name == "" {
			return errors.New("evaluation benchmark: metric names cannot be empty")
		}
		if _, duplicate := seen[name]; duplicate {
			return fmt.Errorf("evaluation benchmark: duplicate metric %q", name)
		}
		seen[name] = struct{}{}
	}
	for name, threshold := range c.Thresholds {
		if _, ok := seen[name]; !ok {
			return fmt.Errorf("evaluation benchmark: threshold references unselected metric %q", name)
		}
		if threshold.Min == nil && threshold.Max == nil && threshold.MaxRegression == nil {
			return fmt.Errorf("evaluation benchmark: threshold %q has no rule", name)
		}
		if threshold.MaxRegression != nil && *threshold.MaxRegression < 0 {
			return fmt.Errorf("evaluation benchmark: threshold %q maxRegression cannot be negative", name)
		}
		for _, value := range []*float64{threshold.Min, threshold.Max, threshold.MaxRegression} {
			if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0)) {
				return fmt.Errorf("evaluation benchmark: threshold %q values must be finite", name)
			}
		}
		if threshold.Comparator != "" && threshold.Comparator != EvaluationMetricHigherIsBetter &&
			threshold.Comparator != EvaluationMetricLowerIsBetter {
			return fmt.Errorf("evaluation benchmark: threshold %q has invalid comparator", name)
		}
	}
	if c.Judge != nil {
		if strings.TrimSpace(c.Judge.ModelRef) == "" || strings.TrimSpace(c.Judge.PromptVersion) == "" {
			return errors.New("evaluation benchmark: judge modelRef and promptVersion are required")
		}
		if !validEvaluationTemperature(c.Judge.Temperature) {
			return errors.New("evaluation benchmark: judge.temperature must be finite and in 0..2")
		}
		if c.Judge.Repeats <= 0 || c.Judge.Repeats > EvaluationMaxJudgeRepeats {
			return fmt.Errorf("evaluation benchmark: judge.repeats must be in 1..%d", EvaluationMaxJudgeRepeats)
		}
	}
	if c.Compare != nil {
		if c.Compare.BootstrapSamples <= 0 || c.Compare.BootstrapSamples > 100_000 {
			return errors.New("evaluation benchmark: compare.bootstrapSamples must be in 1..100000")
		}
		if math.IsNaN(c.Compare.ConfidenceLevel) || math.IsInf(c.Compare.ConfidenceLevel, 0) || c.Compare.ConfidenceLevel <= 0 || c.Compare.ConfidenceLevel >= 1 {
			return errors.New("evaluation benchmark: compare.confidenceLevel must be between 0 and 1")
		}
		if c.Compare.MinPairedCases <= 0 {
			return errors.New("evaluation benchmark: compare.minPairedCases must be positive")
		}
	}
	return nil
}

func validEvaluationTemperature(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 2
}

// CanonicalJSON returns a deterministic JSON representation. encoding/json
// sorts string map keys, so semantically identical configs produce the same
// bytes after typed YAML decoding and ApplyDefaults.
func (c EvaluationBenchmarkConfig) CanonicalJSON() ([]byte, error) {
	return json.Marshal(c)
}

func (c EvaluationBenchmarkConfig) Fingerprint() (string, error) {
	canonical, err := c.CanonicalJSON()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func validEvaluationSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
