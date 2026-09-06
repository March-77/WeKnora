package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/yanyiwu/gojieba"
)

// Jieba is a global instance of Chinese text segmentation tool
var Jieba *gojieba.Jieba = newJieba()

func newJieba() *gojieba.Jieba {
	dictDir := os.Getenv("JIEBA_DICT_DIR")
	if dictDir == "" {
		return gojieba.NewJieba()
	}

	return gojieba.NewJieba(
		filepath.Join(dictDir, "jieba.dict.utf8"),
		filepath.Join(dictDir, "hmm_model.utf8"),
		filepath.Join(dictDir, "user.dict.utf8"),
		filepath.Join(dictDir, "idf.utf8"),
		filepath.Join(dictDir, "stop_words.utf8"),
	)
}

// EvaluationStatue represents the status of an evaluation task
type EvaluationStatue int

const (
	EvaluationStatuePending EvaluationStatue = iota // Task is waiting to start
	EvaluationStatueRunning                         // Task is in progress
	EvaluationStatueSuccess                         // Task completed successfully
	EvaluationStatueFailed                          // Task failed
)

// EvaluationRunStatus is the durable execution state of an EvalOps run.  The
// string values are part of the API and database contract; keep them stable.
// Gate decisions deliberately use EvaluationGateStatus instead of overloading
// the execution state.
type EvaluationRunStatus string

const (
	EvaluationRunStatusQueued     EvaluationRunStatus = "queued"
	EvaluationRunStatusPreparing  EvaluationRunStatus = "preparing"
	EvaluationRunStatusRunning    EvaluationRunStatus = "running"
	EvaluationRunStatusCancelling EvaluationRunStatus = "cancelling"
	EvaluationRunStatusCancelled  EvaluationRunStatus = "cancelled"
	EvaluationRunStatusSucceeded  EvaluationRunStatus = "succeeded"
	EvaluationRunStatusFailed     EvaluationRunStatus = "failed"
)

func (s EvaluationRunStatus) Valid() bool {
	switch s {
	case EvaluationRunStatusQueued,
		EvaluationRunStatusPreparing,
		EvaluationRunStatusRunning,
		EvaluationRunStatusCancelling,
		EvaluationRunStatusCancelled,
		EvaluationRunStatusSucceeded,
		EvaluationRunStatusFailed:
		return true
	default:
		return false
	}
}

func (s EvaluationRunStatus) Terminal() bool {
	return s == EvaluationRunStatusCancelled || s == EvaluationRunStatusSucceeded || s == EvaluationRunStatusFailed
}

// EvaluationGateStatus is the independent regression-gate decision.  A run can
// execute successfully while its gate fails or remains inconclusive.
type EvaluationGateStatus string

const (
	EvaluationGateStatusNotEvaluated EvaluationGateStatus = "not_evaluated"
	EvaluationGateStatusPass         EvaluationGateStatus = "pass"
	EvaluationGateStatusFail         EvaluationGateStatus = "fail"
	EvaluationGateStatusInconclusive EvaluationGateStatus = "inconclusive"
)

func (s EvaluationGateStatus) Valid() bool {
	switch s {
	case EvaluationGateStatusNotEvaluated,
		EvaluationGateStatusPass,
		EvaluationGateStatusFail,
		EvaluationGateStatusInconclusive:
		return true
	default:
		return false
	}
}

type EvaluationCaseStatus string

const (
	EvaluationCaseStatusPending   EvaluationCaseStatus = "pending"
	EvaluationCaseStatusRunning   EvaluationCaseStatus = "running"
	EvaluationCaseStatusSucceeded EvaluationCaseStatus = "succeeded"
	EvaluationCaseStatusFailed    EvaluationCaseStatus = "failed"
	EvaluationCaseStatusSkipped   EvaluationCaseStatus = "skipped"
	EvaluationCaseStatusCancelled EvaluationCaseStatus = "cancelled"
)

func (s EvaluationCaseStatus) Valid() bool {
	switch s {
	case EvaluationCaseStatusPending,
		EvaluationCaseStatusRunning,
		EvaluationCaseStatusSucceeded,
		EvaluationCaseStatusFailed,
		EvaluationCaseStatusSkipped,
		EvaluationCaseStatusCancelled:
		return true
	default:
		return false
	}
}

func (s EvaluationCaseStatus) Terminal() bool {
	return s == EvaluationCaseStatusSucceeded || s == EvaluationCaseStatusFailed ||
		s == EvaluationCaseStatusSkipped || s == EvaluationCaseStatusCancelled
}

type EvaluationStageStatus string

const (
	EvaluationStageStatusPending   EvaluationStageStatus = "pending"
	EvaluationStageStatusRunning   EvaluationStageStatus = "running"
	EvaluationStageStatusSucceeded EvaluationStageStatus = "succeeded"
	EvaluationStageStatusFailed    EvaluationStageStatus = "failed"
	EvaluationStageStatusSkipped   EvaluationStageStatus = "skipped"
	EvaluationStageStatusCancelled EvaluationStageStatus = "cancelled"
)

func (s EvaluationStageStatus) Valid() bool {
	switch s {
	case EvaluationStageStatusPending,
		EvaluationStageStatusRunning,
		EvaluationStageStatusSucceeded,
		EvaluationStageStatusFailed,
		EvaluationStageStatusSkipped,
		EvaluationStageStatusCancelled:
		return true
	default:
		return false
	}
}

type EvaluationStageName string

const (
	EvaluationStageRetrieval  EvaluationStageName = "retrieval"
	EvaluationStageRerank     EvaluationStageName = "rerank"
	EvaluationStageGeneration EvaluationStageName = "generation"
	EvaluationStageJudge      EvaluationStageName = "judge"
)

func (s EvaluationStageName) Valid() bool {
	switch s {
	case EvaluationStageRetrieval, EvaluationStageRerank, EvaluationStageGeneration, EvaluationStageJudge:
		return true
	default:
		return false
	}
}

type EvaluationMetricCategory string

const (
	EvaluationMetricCategoryRetrieval EvaluationMetricCategory = "retrieval"
	EvaluationMetricCategoryAnswer    EvaluationMetricCategory = "answer"
	EvaluationMetricCategoryCost      EvaluationMetricCategory = "cost"
	EvaluationMetricCategoryLatency   EvaluationMetricCategory = "latency"
)

func (c EvaluationMetricCategory) Valid() bool {
	switch c {
	case EvaluationMetricCategoryRetrieval, EvaluationMetricCategoryAnswer,
		EvaluationMetricCategoryCost, EvaluationMetricCategoryLatency:
		return true
	default:
		return false
	}
}

type EvaluationMetricComparator string

const (
	EvaluationMetricHigherIsBetter EvaluationMetricComparator = "higher_is_better"
	EvaluationMetricLowerIsBetter  EvaluationMetricComparator = "lower_is_better"
)

func (c EvaluationMetricComparator) Valid() bool {
	return c == EvaluationMetricHigherIsBetter || c == EvaluationMetricLowerIsBetter
}

// EvaluationRun is the immutable input snapshot and mutable lifecycle record
// for one reproducible benchmark execution. Snapshot and fingerprint columns
// are written only by CreateRunWithCases; repository lifecycle methods never
// update them.
type EvaluationRun struct {
	ID       string `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID uint64 `json:"tenant_id" gorm:"not null;index:idx_evaluation_runs_tenant_status_created,priority:1"`
	Name     string `json:"name" gorm:"type:varchar(255);not null;default:''"`

	ConfigVersion     int                  `json:"config_version" gorm:"not null;default:1"`
	Status            EvaluationRunStatus  `json:"status" gorm:"type:varchar(24);not null;default:'queued';index:idx_evaluation_runs_tenant_status_created,priority:2"`
	GateStatus        EvaluationGateStatus `json:"gate_status" gorm:"type:varchar(24);not null;default:'not_evaluated'"`
	DatasetHash       string               `json:"dataset_hash" gorm:"type:varchar(64);not null;default:''"`
	FixtureHash       string               `json:"fixture_hash" gorm:"type:varchar(64);not null;default:''"`
	ConfigFingerprint string               `json:"config_fingerprint" gorm:"type:varchar(64);not null;default:'';index"`

	ConfigSnapshot JSON `json:"config_snapshot" gorm:"type:jsonb;not null;default:'{}'"`
	// InputBundle contains the verified fixture records needed to recover a
	// queued run after restart. It is intentionally excluded from API JSON so
	// source documents are not duplicated into run metadata responses.
	InputBundle         JSON `json:"-" gorm:"type:jsonb;not null;default:'{}'"`
	EnvironmentSnapshot JSON `json:"environment_snapshot" gorm:"type:jsonb;not null;default:'{}'"`
	ModelSnapshot       JSON `json:"model_snapshot" gorm:"type:jsonb;not null;default:'{}'"`
	PriceSnapshot       JSON `json:"price_snapshot" gorm:"type:jsonb;not null;default:'{}'"`
	SummarySnapshot     JSON `json:"summary_snapshot" gorm:"type:jsonb;not null;default:'{}'"`

	PromptVersion string `json:"prompt_version" gorm:"type:varchar(128);not null;default:''"`
	ParserVersion string `json:"parser_version" gorm:"type:varchar(128);not null;default:''"`
	CodeCommit    string `json:"code_commit" gorm:"type:varchar(128);not null;default:''"`
	ImageDigest   string `json:"image_digest" gorm:"type:varchar(255);not null;default:''"`
	RandomSeed    int64  `json:"random_seed" gorm:"not null;default:0"`
	BaselineRunID string `json:"baseline_run_id,omitempty" gorm:"type:varchar(36);not null;default:'';index"`

	TemporaryKnowledgeBaseID        string     `json:"temporary_knowledge_base_id,omitempty" gorm:"type:varchar(36);not null;default:'';index"`
	TemporaryResourceLeaseExpiresAt *time.Time `json:"temporary_resource_lease_expires_at,omitempty" gorm:"index"`
	TemporaryResourceReleasedAt     *time.Time `json:"temporary_resource_released_at,omitempty"`
	LeaseOwner                      string     `json:"lease_owner,omitempty" gorm:"type:varchar(128);not null;default:''"`
	LeaseExpiresAt                  *time.Time `json:"lease_expires_at,omitempty" gorm:"index"`
	HeartbeatAt                     *time.Time `json:"heartbeat_at,omitempty"`
	Attempt                         int        `json:"attempt" gorm:"not null;default:0"`

	TotalCases     int `json:"total_cases" gorm:"not null;default:0"`
	CompletedCases int `json:"completed_cases" gorm:"not null;default:0"`
	FailedCases    int `json:"failed_cases" gorm:"not null;default:0"`
	SkippedCases   int `json:"skipped_cases" gorm:"not null;default:0"`

	ErrorCode    string `json:"error_code,omitempty" gorm:"type:varchar(128);not null;default:''"`
	ErrorMessage string `json:"error_message,omitempty" gorm:"type:text;not null;default:''"`
	RequestedBy  string `json:"requested_by,omitempty" gorm:"type:varchar(128);not null;default:''"`

	QueuedAt          *time.Time `json:"queued_at,omitempty"`
	StartedAt         *time.Time `json:"started_at,omitempty"`
	CompletedAt       *time.Time `json:"completed_at,omitempty"`
	CancelRequestedAt *time.Time `json:"cancel_requested_at,omitempty"`
	CancelledAt       *time.Time `json:"cancelled_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at" gorm:"autoCreateTime;index:idx_evaluation_runs_tenant_status_created,priority:3"`
	UpdatedAt         time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (EvaluationRun) TableName() string { return "evaluation_runs" }

type EvaluationCase struct {
	ID       string `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID uint64 `json:"tenant_id" gorm:"not null;uniqueIndex:uq_evaluation_cases_run_key,priority:1;uniqueIndex:uq_evaluation_cases_run_ordinal,priority:1;index:idx_evaluation_cases_run_status,priority:1"`
	RunID    string `json:"run_id" gorm:"type:varchar(36);not null;uniqueIndex:uq_evaluation_cases_run_key,priority:2;uniqueIndex:uq_evaluation_cases_run_ordinal,priority:2;index:idx_evaluation_cases_run_status,priority:2"`
	CaseKey  string `json:"case_key" gorm:"type:varchar(255);not null;uniqueIndex:uq_evaluation_cases_run_key,priority:3"`
	Ordinal  int    `json:"ordinal" gorm:"not null;uniqueIndex:uq_evaluation_cases_run_ordinal,priority:3"`

	Question         string `json:"question" gorm:"type:text;not null"`
	ExpectedAnswer   string `json:"expected_answer" gorm:"type:text;not null;default:''"`
	ExpectedPassages JSON   `json:"expected_passages" gorm:"type:jsonb;not null;default:'[]'"`
	InputSnapshot    JSON   `json:"input_snapshot" gorm:"type:jsonb;not null;default:'{}'"`

	Status              EvaluationCaseStatus `json:"status" gorm:"type:varchar(24);not null;default:'pending';index:idx_evaluation_cases_run_status,priority:3"`
	Classification      string               `json:"classification,omitempty" gorm:"type:varchar(64);not null;default:''"`
	GeneratedAnswer     string               `json:"generated_answer,omitempty" gorm:"type:text;not null;default:''"`
	LastSuccessfulStage string               `json:"last_successful_stage,omitempty" gorm:"type:varchar(64);not null;default:''"`
	Attempt             int                  `json:"attempt" gorm:"not null;default:0"`
	LeaseOwner          string               `json:"lease_owner,omitempty" gorm:"type:varchar(128);not null;default:''"`
	LeaseExpiresAt      *time.Time           `json:"lease_expires_at,omitempty" gorm:"index"`
	ErrorCode           string               `json:"error_code,omitempty" gorm:"type:varchar(128);not null;default:''"`
	ErrorMessage        string               `json:"error_message,omitempty" gorm:"type:text;not null;default:''"`

	StartedAt   *time.Time `json:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt   time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (EvaluationCase) TableName() string { return "evaluation_cases" }

type EvaluationStage struct {
	ID        string                `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID  uint64                `json:"tenant_id" gorm:"not null;uniqueIndex:uq_evaluation_stages_case_stage_attempt,priority:1;index:idx_evaluation_stages_run_case,priority:1"`
	RunID     string                `json:"run_id" gorm:"type:varchar(36);not null;index:idx_evaluation_stages_run_case,priority:2"`
	CaseID    string                `json:"case_id" gorm:"type:varchar(36);not null;uniqueIndex:uq_evaluation_stages_case_stage_attempt,priority:2;index:idx_evaluation_stages_run_case,priority:3"`
	StageName EvaluationStageName   `json:"stage_name" gorm:"type:varchar(64);not null;uniqueIndex:uq_evaluation_stages_case_stage_attempt,priority:3"`
	Attempt   int                   `json:"attempt" gorm:"not null;default:1;uniqueIndex:uq_evaluation_stages_case_stage_attempt,priority:4"`
	Status    EvaluationStageStatus `json:"status" gorm:"type:varchar(24);not null;default:'pending'"`

	InputSummary   JSON   `json:"input_summary" gorm:"type:jsonb;not null;default:'{}'"`
	OutputSnapshot JSON   `json:"output_snapshot" gorm:"type:jsonb;not null;default:'{}'"`
	UsageSnapshot  JSON   `json:"usage_snapshot" gorm:"type:jsonb;not null;default:'{}'"`
	DurationMS     int64  `json:"duration_ms" gorm:"not null;default:0"`
	ErrorCode      string `json:"error_code,omitempty" gorm:"type:varchar(128);not null;default:''"`
	ErrorMessage   string `json:"error_message,omitempty" gorm:"type:text;not null;default:''"`

	StartedAt   *time.Time `json:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt   time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (EvaluationStage) TableName() string { return "evaluation_stages" }

type EvaluationMetricValue struct {
	ID       string `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID uint64 `json:"tenant_id" gorm:"not null;uniqueIndex:uq_evaluation_metrics_value,priority:1;index:idx_evaluation_metrics_run_category,priority:1"`
	RunID    string `json:"run_id" gorm:"type:varchar(36);not null;uniqueIndex:uq_evaluation_metrics_value,priority:2;index:idx_evaluation_metrics_run_category,priority:2"`
	// CaseID is empty for a run-level aggregate.  It is deliberately NOT NULL:
	// NULL values are distinct in SQL and would defeat the aggregate upsert key.
	CaseID        string                     `json:"case_id,omitempty" gorm:"type:varchar(36);not null;default:'';uniqueIndex:uq_evaluation_metrics_value,priority:3"`
	Category      EvaluationMetricCategory   `json:"category" gorm:"type:varchar(32);not null;index:idx_evaluation_metrics_run_category,priority:3"`
	MetricName    string                     `json:"metric_name" gorm:"type:varchar(128);not null;uniqueIndex:uq_evaluation_metrics_value,priority:4"`
	MetricVersion string                     `json:"metric_version" gorm:"type:varchar(64);not null;uniqueIndex:uq_evaluation_metrics_value,priority:5"`
	Value         *float64                   `json:"value,omitempty"`
	Unit          string                     `json:"unit,omitempty" gorm:"type:varchar(32);not null;default:''"`
	SampleCount   int                        `json:"sample_count" gorm:"not null;default:0"`
	CILow         *float64                   `json:"ci_low,omitempty"`
	CIHigh        *float64                   `json:"ci_high,omitempty"`
	Comparator    EvaluationMetricComparator `json:"comparator,omitempty" gorm:"type:varchar(32);not null;default:''"`
	Metadata      JSON                       `json:"metadata" gorm:"type:jsonb;not null;default:'{}'"`
	CreatedAt     time.Time                  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt     time.Time                  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (EvaluationMetricValue) TableName() string { return "evaluation_metric_values" }

type EvaluationRunListOptions struct {
	Statuses      []EvaluationRunStatus
	GateStatuses  []EvaluationGateStatus
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Limit         int
	Offset        int
}

type EvaluationRunProgressUpdate struct {
	TotalCases      *int
	CompletedCases  *int
	FailedCases     *int
	SkippedCases    *int
	SummarySnapshot *JSON
}

type EvaluationRunStatusUpdate struct {
	ExpectedLeaseOwner string
	ExpectedStatuses   []EvaluationRunStatus
	Status             EvaluationRunStatus
	GateStatus         *EvaluationGateStatus
	ErrorCode          string
	ErrorMessage       string
	CompletedAt        *time.Time
	CancelledAt        *time.Time
}

type EvaluationCaseStatusUpdate struct {
	ExpectedLeaseOwner  string
	ExpectedStatuses    []EvaluationCaseStatus
	Status              EvaluationCaseStatus
	Classification      string
	GeneratedAnswer     string
	LastSuccessfulStage string
	ErrorCode           string
	ErrorMessage        string
	CompletedAt         *time.Time
}

// EvaluationTask contains information about an evaluation task
type EvaluationTask struct {
	ID        string `json:"id"`         // Unique task ID
	TenantID  uint64 `json:"tenant_id"`  // Tenant/Organization ID
	DatasetID string `json:"dataset_id"` // Dataset ID for evaluation

	StartTime time.Time        `json:"start_time"`        // Task start time
	Status    EvaluationStatue `json:"status"`            // Current task status
	ErrMsg    string           `json:"err_msg,omitempty"` // Error message if failed

	Total    int `json:"total,omitempty"`    // Total items to evaluate
	Finished int `json:"finished,omitempty"` // Completed items count
}

// EvaluationDetail contains detailed evaluation information
type EvaluationDetail struct {
	Task   *EvaluationTask `json:"task"`             // Evaluation task info
	Params *ChatManage     `json:"params"`           // Evaluation parameters
	Metric *MetricResult   `json:"metric,omitempty"` // Evaluation metrics
}

// String returns JSON representation of EvaluationTask
func (e *EvaluationTask) String() string {
	b, _ := json.Marshal(e)
	return string(b)
}

// MetricInput contains input data for metric calculation
type MetricInput struct {
	RetrievalGT  [][]int // Ground truth for retrieval
	RetrievalIDs []int   // Retrieved IDs

	GeneratedTexts string // Generated text for evaluation
	GeneratedGT    string // Ground truth text for comparison
}

// MetricResult contains evaluation metrics
type MetricResult struct {
	RetrievalMetrics  RetrievalMetrics  `json:"retrieval_metrics"`  // Retrieval performance metrics
	GenerationMetrics GenerationMetrics `json:"generation_metrics"` // Text generation quality metrics
}

// RetrievalMetrics contains metrics for retrieval evaluation
type RetrievalMetrics struct {
	Precision float64 `json:"precision"` // Precision score
	Recall    float64 `json:"recall"`    // Recall score

	NDCG3  float64 `json:"ndcg3"`  // Normalized Discounted Cumulative Gain at 3
	NDCG10 float64 `json:"ndcg10"` // Normalized Discounted Cumulative Gain at 10
	MRR    float64 `json:"mrr"`    // Mean Reciprocal Rank
	MAP    float64 `json:"map"`    // Mean Average Precision
}

// GenerationMetrics contains metrics for text generation evaluation
type GenerationMetrics struct {
	BLEU1 float64 `json:"bleu1"` // BLEU-1 score
	BLEU2 float64 `json:"bleu2"` // BLEU-2 score
	BLEU4 float64 `json:"bleu4"` // BLEU-4 score

	ROUGE1 float64 `json:"rouge1"` // ROUGE-1 score
	ROUGE2 float64 `json:"rouge2"` // ROUGE-2 score
	ROUGEL float64 `json:"rougel"` // ROUGE-L score
}

// EvalState represents different stages of evaluation process
type EvalState int

const (
	StateBegin             EvalState = iota // Evaluation started
	StateAfterQaPairs                       // After loading QA pairs
	StateAfterDataset                       // After processing dataset
	StateAfterEmbedding                     // After generating embeddings
	StateAfterVectorSearch                  // After vector search
	StateAfterRerank                        // After reranking
	StateAfterComplete                      // After completion
	StateEnd                                // Evaluation ended
)
