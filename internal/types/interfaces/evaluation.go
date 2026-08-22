package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/hibiken/asynq"
)

// EvaluationRepository persists EvalOps runs and their case-level execution
// records. Every operation takes an explicit tenant id; implementations must
// include it in every read, update, conflict check, and recovery query.
type EvaluationRepository interface {
	CreateRunWithCases(ctx context.Context, run *types.EvaluationRun, cases []*types.EvaluationCase) error
	GetRun(ctx context.Context, tenantID uint64, runID string) (*types.EvaluationRun, error)
	ListRuns(ctx context.Context, tenantID uint64, opts types.EvaluationRunListOptions) ([]*types.EvaluationRun, error)
	CountRuns(ctx context.Context, tenantID uint64, opts types.EvaluationRunListOptions) (int64, error)

	ClaimRun(ctx context.Context, tenantID uint64, runID, leaseOwner string, now, leaseUntil time.Time) (bool, error)
	RenewRunLease(ctx context.Context, tenantID uint64, runID, leaseOwner string, heartbeatAt, leaseUntil time.Time) (bool, error)
	ClaimCase(ctx context.Context, tenantID uint64, runID, caseID, leaseOwner string, now, leaseUntil time.Time) (bool, error)
	RenewCaseLease(ctx context.Context, tenantID uint64, runID, caseID, leaseOwner string, leaseUntil time.Time) (bool, error)

	UpdateRunProgress(ctx context.Context, tenantID uint64, runID string, update types.EvaluationRunProgressUpdate) error
	TransitionRunStatus(ctx context.Context, tenantID uint64, runID string, update types.EvaluationRunStatusUpdate) (bool, error)
	TransitionCaseStatus(ctx context.Context, tenantID uint64, runID, caseID string, update types.EvaluationCaseStatusUpdate) (bool, error)
	RequestCancel(ctx context.Context, tenantID uint64, runID string, requestedAt time.Time) (bool, error)

	SetTemporaryResourceLease(ctx context.Context, tenantID uint64, runID, knowledgeBaseID string, expiresAt time.Time) error
	MarkTemporaryResourceReleased(ctx context.Context, tenantID uint64, runID string, releasedAt time.Time) error

	UpsertStage(ctx context.Context, tenantID uint64, stage *types.EvaluationStage) error
	UpsertMetricValue(ctx context.Context, tenantID uint64, metric *types.EvaluationMetricValue) error
	GetCase(ctx context.Context, tenantID uint64, runID, caseID string) (*types.EvaluationCase, error)
	ListCases(ctx context.Context, tenantID uint64, runID string) ([]*types.EvaluationCase, error)
	ListStages(ctx context.Context, tenantID uint64, runID, caseID string) ([]*types.EvaluationStage, error)
	ListMetricValues(ctx context.Context, tenantID uint64, runID, caseID string) ([]*types.EvaluationMetricValue, error)

	ListRecoverableRuns(ctx context.Context, tenantID uint64, now time.Time, limit int) ([]*types.EvaluationRun, error)
	ListExpiredTemporaryResources(ctx context.Context, tenantID uint64, now time.Time, limit int) ([]*types.EvaluationRun, error)
}

// EvaluationService defines operations for evaluation tasks
type EvaluationService interface {
	CreateRun(ctx context.Context, request *types.EvaluationCreateRunRequest) (*types.EvaluationRun, error)
	ListRuns(ctx context.Context, opts types.EvaluationRunListOptions) ([]*types.EvaluationRun, error)
	CountRuns(ctx context.Context, opts types.EvaluationRunListOptions) (int64, error)
	GetRunDetail(ctx context.Context, runID string) (*types.EvaluationRunDetail, error)
	ListCases(ctx context.Context, runID string) ([]*types.EvaluationCase, error)
	GetCaseDetail(ctx context.Context, runID, caseID string) (*types.EvaluationCaseDetail, error)
	CompareRuns(ctx context.Context, request types.EvaluationCompareRequest) (*types.EvaluationCompareResult, error)
	RunWikiPromptCacheExperiment(ctx context.Context, request *types.WikiPromptCacheExperimentRequest) (*types.WikiPromptCacheExperimentReport, error)
	CancelRun(ctx context.Context, runID string) (*types.EvaluationRun, error)
	ProcessEvaluationRun(ctx context.Context, task *asynq.Task) error
	RecoverRuns(ctx context.Context) error

	// Evaluation starts a new evaluation task
	Evaluation(ctx context.Context, datasetID string, knowledgeBaseID string,
		chatModelID string, rerankModelID string,
	) (*types.EvaluationDetail, error)
	// EvaluationResult retrieves evaluation result by task ID
	EvaluationResult(ctx context.Context, taskID string) (*types.EvaluationDetail, error)
}

// Metrics defines interface for computing evaluation metrics
type Metrics interface {
	// Compute calculates metric score based on input data
	Compute(metricInput *types.MetricInput) float64
}

// EvalHook defines interface for evaluation process hooks
type EvalHook interface {
	// Handle processes evaluation state change
	Handle(ctx context.Context, state types.EvalState, index int, data interface{}) error
}

// DatasetService defines operations for dataset management
type DatasetService interface {
	// GetDatasetByID retrieves QA pairs from dataset by ID
	GetDatasetByID(ctx context.Context, datasetID string) ([]*types.QAPair, error)
}
