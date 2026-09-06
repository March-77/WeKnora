package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	defaultEvaluationListLimit = 50
	maxEvaluationListLimit     = 200
)

type evaluationRepository struct {
	db *gorm.DB
}

func NewEvaluationRepository(db *gorm.DB) interfaces.EvaluationRepository {
	return &evaluationRepository{db: db}
}

func (r *evaluationRepository) CreateRunWithCases(
	ctx context.Context,
	run *types.EvaluationRun,
	cases []*types.EvaluationCase,
) error {
	if r == nil || r.db == nil {
		return errors.New("evaluation repository: database is required")
	}
	if run == nil {
		return errors.New("evaluation repository: run is required")
	}
	if run.TenantID == 0 {
		return errors.New("evaluation repository: tenant_id is required")
	}
	if len(cases) == 0 {
		return errors.New("evaluation repository: at least one case is required")
	}
	if run.ID == "" {
		run.ID = uuid.NewString()
	}
	if run.ConfigVersion == 0 {
		run.ConfigVersion = types.EvaluationBenchmarkConfigVersion
	}
	if run.Status == "" {
		run.Status = types.EvaluationRunStatusQueued
	}
	if !run.Status.Valid() {
		return fmt.Errorf("evaluation repository: invalid run status %q", run.Status)
	}
	if run.GateStatus == "" {
		run.GateStatus = types.EvaluationGateStatusNotEvaluated
	}
	if !run.GateStatus.Valid() {
		return fmt.Errorf("evaluation repository: invalid gate status %q", run.GateStatus)
	}
	if run.QueuedAt == nil {
		queuedAt := time.Now().UTC()
		run.QueuedAt = &queuedAt
	}
	ensureEvaluationRunJSON(run)
	for name, value := range map[string]types.JSON{
		"config_snapshot":      run.ConfigSnapshot,
		"input_bundle":         run.InputBundle,
		"environment_snapshot": run.EnvironmentSnapshot,
		"model_snapshot":       run.ModelSnapshot,
		"price_snapshot":       run.PriceSnapshot,
		"summary_snapshot":     run.SummarySnapshot,
	} {
		if err := validateEvaluationJSON(value, name); err != nil {
			return err
		}
	}
	run.TotalCases = len(cases)

	seenKeys := make(map[string]struct{}, len(cases))
	seenOrdinals := make(map[int]struct{}, len(cases))
	for i, evaluationCase := range cases {
		if evaluationCase == nil {
			return fmt.Errorf("evaluation repository: case %d is nil", i)
		}
		if evaluationCase.ID == "" {
			evaluationCase.ID = uuid.NewString()
		}
		if evaluationCase.TenantID == 0 {
			evaluationCase.TenantID = run.TenantID
		}
		if evaluationCase.TenantID != run.TenantID {
			return fmt.Errorf("evaluation repository: case %d belongs to another tenant", i)
		}
		if evaluationCase.RunID == "" {
			evaluationCase.RunID = run.ID
		}
		if evaluationCase.RunID != run.ID {
			return fmt.Errorf("evaluation repository: case %d belongs to another run", i)
		}
		evaluationCase.CaseKey = strings.TrimSpace(evaluationCase.CaseKey)
		if evaluationCase.CaseKey == "" {
			return fmt.Errorf("evaluation repository: case %d has no case_key", i)
		}
		if strings.TrimSpace(evaluationCase.Question) == "" {
			return fmt.Errorf("evaluation repository: case %d has no question", i)
		}
		if _, exists := seenKeys[evaluationCase.CaseKey]; exists {
			return fmt.Errorf("evaluation repository: duplicate case_key %q", evaluationCase.CaseKey)
		}
		seenKeys[evaluationCase.CaseKey] = struct{}{}
		if i > 0 && evaluationCase.Ordinal == 0 {
			evaluationCase.Ordinal = i
		}
		if evaluationCase.Ordinal < 0 {
			return fmt.Errorf("evaluation repository: case %q has a negative ordinal", evaluationCase.CaseKey)
		}
		if _, exists := seenOrdinals[evaluationCase.Ordinal]; exists {
			return fmt.Errorf("evaluation repository: duplicate case ordinal %d", evaluationCase.Ordinal)
		}
		seenOrdinals[evaluationCase.Ordinal] = struct{}{}
		if evaluationCase.Status == "" {
			evaluationCase.Status = types.EvaluationCaseStatusPending
		}
		if !evaluationCase.Status.Valid() {
			return fmt.Errorf("evaluation repository: invalid case status %q", evaluationCase.Status)
		}
		if len(evaluationCase.ExpectedPassages) == 0 {
			evaluationCase.ExpectedPassages = types.JSON(`[]`)
		}
		if len(evaluationCase.InputSnapshot) == 0 {
			evaluationCase.InputSnapshot = types.JSON(`{}`)
		}
		if err := validateEvaluationJSON(evaluationCase.ExpectedPassages, "expected_passages"); err != nil {
			return err
		}
		if err := validateEvaluationJSON(evaluationCase.InputSnapshot, "input_snapshot"); err != nil {
			return err
		}
	}

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if run.BaselineRunID != "" {
			var count int64
			if err := tx.Model(&types.EvaluationRun{}).
				Where("tenant_id = ? AND id = ?", run.TenantID, run.BaselineRunID).
				Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				return errors.New("evaluation repository: baseline run not found in tenant")
			}
		}
		if err := tx.Create(run).Error; err != nil {
			return err
		}
		return tx.CreateInBatches(cases, 100).Error
	})
}

func (r *evaluationRepository) GetRun(
	ctx context.Context,
	tenantID uint64,
	runID string,
) (*types.EvaluationRun, error) {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return nil, err
	}
	var run types.EvaluationRun
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, runID).
		First(&run).Error
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *evaluationRepository) ListRuns(
	ctx context.Context,
	tenantID uint64,
	opts types.EvaluationRunListOptions,
) ([]*types.EvaluationRun, error) {
	if tenantID == 0 {
		return nil, errors.New("evaluation repository: tenant_id is required")
	}
	query := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if len(opts.Statuses) > 0 {
		for _, status := range opts.Statuses {
			if !status.Valid() {
				return nil, fmt.Errorf("evaluation repository: invalid run status %q", status)
			}
		}
		query = query.Where("status IN ?", opts.Statuses)
	}
	if len(opts.GateStatuses) > 0 {
		for _, status := range opts.GateStatuses {
			if !status.Valid() {
				return nil, fmt.Errorf("evaluation repository: invalid gate status %q", status)
			}
		}
		query = query.Where("gate_status IN ?", opts.GateStatuses)
	}
	if opts.CreatedAfter != nil {
		query = query.Where("created_at >= ?", *opts.CreatedAfter)
	}
	if opts.CreatedBefore != nil {
		query = query.Where("created_at <= ?", *opts.CreatedBefore)
	}
	if opts.Offset > 0 {
		query = query.Offset(opts.Offset)
	}
	var runs []*types.EvaluationRun
	err := query.Order("created_at DESC, id DESC").Limit(evaluationListLimit(opts.Limit)).Find(&runs).Error
	return runs, err
}

func (r *evaluationRepository) CountRuns(
	ctx context.Context,
	tenantID uint64,
	opts types.EvaluationRunListOptions,
) (int64, error) {
	if tenantID == 0 {
		return 0, errors.New("evaluation repository: tenant_id is required")
	}
	query := r.db.WithContext(ctx).Model(&types.EvaluationRun{}).Where("tenant_id = ?", tenantID)
	if len(opts.Statuses) > 0 {
		for _, status := range opts.Statuses {
			if !status.Valid() {
				return 0, fmt.Errorf("evaluation repository: invalid run status %q", status)
			}
		}
		query = query.Where("status IN ?", opts.Statuses)
	}
	if len(opts.GateStatuses) > 0 {
		for _, status := range opts.GateStatuses {
			if !status.Valid() {
				return 0, fmt.Errorf("evaluation repository: invalid gate status %q", status)
			}
		}
		query = query.Where("gate_status IN ?", opts.GateStatuses)
	}
	if opts.CreatedAfter != nil {
		query = query.Where("created_at >= ?", *opts.CreatedAfter)
	}
	if opts.CreatedBefore != nil {
		query = query.Where("created_at <= ?", *opts.CreatedBefore)
	}
	var count int64
	return count, query.Count(&count).Error
}

func (r *evaluationRepository) ClaimRun(
	ctx context.Context,
	tenantID uint64,
	runID, leaseOwner string,
	now, leaseUntil time.Time,
) (bool, error) {
	if err := validateEvaluationLease(tenantID, runID, leaseOwner, now, leaseUntil); err != nil {
		return false, err
	}
	result := r.db.WithContext(ctx).Model(&types.EvaluationRun{}).
		Where("tenant_id = ? AND id = ?", tenantID, runID).
		Where(
			"status = ? OR (status IN ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))",
			types.EvaluationRunStatusQueued,
			[]types.EvaluationRunStatus{
				types.EvaluationRunStatusPreparing,
				types.EvaluationRunStatusRunning,
				types.EvaluationRunStatusCancelling,
			},
			now,
		).
		Updates(map[string]any{
			"status":           gorm.Expr("CASE WHEN status = ? THEN status ELSE ? END", types.EvaluationRunStatusCancelling, types.EvaluationRunStatusRunning),
			"lease_owner":      leaseOwner,
			"lease_expires_at": leaseUntil,
			"heartbeat_at":     now,
			"started_at":       gorm.Expr("COALESCE(started_at, ?)", now),
			"attempt":          gorm.Expr("attempt + 1"),
			"updated_at":       now,
		})
	return result.RowsAffected == 1, result.Error
}

func (r *evaluationRepository) RenewRunLease(
	ctx context.Context,
	tenantID uint64,
	runID, leaseOwner string,
	heartbeatAt, leaseUntil time.Time,
) (bool, error) {
	if err := validateEvaluationLease(tenantID, runID, leaseOwner, heartbeatAt, leaseUntil); err != nil {
		return false, err
	}
	result := r.db.WithContext(ctx).Model(&types.EvaluationRun{}).
		Where("tenant_id = ? AND id = ? AND lease_owner = ?", tenantID, runID, leaseOwner).
		Where("status IN ?", []types.EvaluationRunStatus{
			types.EvaluationRunStatusPreparing,
			types.EvaluationRunStatusRunning,
			types.EvaluationRunStatusCancelling,
		}).
		Updates(map[string]any{
			"lease_expires_at": leaseUntil,
			"heartbeat_at":     heartbeatAt,
			"updated_at":       heartbeatAt,
		})
	return result.RowsAffected == 1, result.Error
}

func (r *evaluationRepository) ClaimCase(
	ctx context.Context,
	tenantID uint64,
	runID, caseID, leaseOwner string,
	now, leaseUntil time.Time,
) (bool, error) {
	if err := validateEvaluationLease(tenantID, runID, leaseOwner, now, leaseUntil); err != nil {
		return false, err
	}
	if caseID == "" {
		return false, errors.New("evaluation repository: case_id is required")
	}
	result := r.db.WithContext(ctx).Model(&types.EvaluationCase{}).
		Where("tenant_id = ? AND run_id = ? AND id = ?", tenantID, runID, caseID).
		Where(
			"status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))",
			types.EvaluationCaseStatusPending,
			types.EvaluationCaseStatusRunning,
			now,
		).
		Updates(map[string]any{
			"status":           types.EvaluationCaseStatusRunning,
			"lease_owner":      leaseOwner,
			"lease_expires_at": leaseUntil,
			"started_at":       gorm.Expr("COALESCE(started_at, ?)", now),
			"attempt":          gorm.Expr("attempt + 1"),
			"updated_at":       now,
		})
	return result.RowsAffected == 1, result.Error
}

func (r *evaluationRepository) RenewCaseLease(
	ctx context.Context,
	tenantID uint64,
	runID, caseID, leaseOwner string,
	leaseUntil time.Time,
) (bool, error) {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return false, err
	}
	if caseID == "" || strings.TrimSpace(leaseOwner) == "" || leaseUntil.IsZero() {
		return false, errors.New("evaluation repository: case_id, lease_owner, and lease_until are required")
	}
	result := r.db.WithContext(ctx).Model(&types.EvaluationCase{}).
		Where(
			"tenant_id = ? AND run_id = ? AND id = ? AND lease_owner = ? AND status = ?",
			tenantID, runID, caseID, leaseOwner, types.EvaluationCaseStatusRunning,
		).
		Updates(map[string]any{"lease_expires_at": leaseUntil, "updated_at": time.Now().UTC()})
	return result.RowsAffected == 1, result.Error
}

func (r *evaluationRepository) UpdateRunProgress(
	ctx context.Context,
	tenantID uint64,
	runID string,
	update types.EvaluationRunProgressUpdate,
) error {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return err
	}
	updates := make(map[string]any, 6)
	for name, value := range map[string]*int{
		"total_cases":     update.TotalCases,
		"completed_cases": update.CompletedCases,
		"failed_cases":    update.FailedCases,
		"skipped_cases":   update.SkippedCases,
	} {
		if value != nil {
			if *value < 0 {
				return fmt.Errorf("evaluation repository: %s cannot be negative", name)
			}
			updates[name] = *value
		}
	}
	if update.SummarySnapshot != nil {
		if err := validateEvaluationJSON(*update.SummarySnapshot, "summary_snapshot"); err != nil {
			return err
		}
		updates["summary_snapshot"] = *update.SummarySnapshot
	}
	if len(updates) == 0 {
		var count int64
		err := r.db.WithContext(ctx).Model(&types.EvaluationRun{}).
			Where("tenant_id = ? AND id = ?", tenantID, runID).Count(&count).Error
		if err != nil {
			return err
		}
		if count == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	}
	updates["updated_at"] = time.Now().UTC()
	result := r.db.WithContext(ctx).Model(&types.EvaluationRun{}).
		Where("tenant_id = ? AND id = ?", tenantID, runID).
		Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *evaluationRepository) TransitionRunStatus(
	ctx context.Context,
	tenantID uint64,
	runID string,
	update types.EvaluationRunStatusUpdate,
) (bool, error) {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return false, err
	}
	if !update.Status.Valid() {
		return false, fmt.Errorf("evaluation repository: invalid run status %q", update.Status)
	}
	for _, status := range update.ExpectedStatuses {
		if !status.Valid() {
			return false, fmt.Errorf("evaluation repository: invalid expected run status %q", status)
		}
	}
	updates := map[string]any{
		"status":        update.Status,
		"error_code":    update.ErrorCode,
		"error_message": update.ErrorMessage,
		"updated_at":    time.Now().UTC(),
	}
	if update.GateStatus != nil {
		if !update.GateStatus.Valid() {
			return false, fmt.Errorf("evaluation repository: invalid gate status %q", *update.GateStatus)
		}
		updates["gate_status"] = *update.GateStatus
	}
	if update.Status.Terminal() {
		completedAt := update.CompletedAt
		if completedAt == nil {
			now := time.Now().UTC()
			completedAt = &now
		}
		updates["completed_at"] = *completedAt
		updates["lease_owner"] = ""
		updates["lease_expires_at"] = nil
		if update.Status == types.EvaluationRunStatusCancelled {
			cancelledAt := update.CancelledAt
			if cancelledAt == nil {
				cancelledAt = completedAt
			}
			updates["cancelled_at"] = *cancelledAt
		}
	}
	query := r.db.WithContext(ctx).Model(&types.EvaluationRun{}).
		Where("tenant_id = ? AND id = ?", tenantID, runID)
	if update.ExpectedLeaseOwner != "" {
		query = query.Where("lease_owner = ? AND lease_expires_at > ?", update.ExpectedLeaseOwner, time.Now().UTC())
	}
	if len(update.ExpectedStatuses) > 0 {
		query = query.Where("status IN ?", update.ExpectedStatuses)
	}
	result := query.Updates(updates)
	return result.RowsAffected == 1, result.Error
}

func (r *evaluationRepository) TransitionCaseStatus(
	ctx context.Context,
	tenantID uint64,
	runID, caseID string,
	update types.EvaluationCaseStatusUpdate,
) (bool, error) {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return false, err
	}
	if caseID == "" {
		return false, errors.New("evaluation repository: case_id is required")
	}
	if !update.Status.Valid() {
		return false, fmt.Errorf("evaluation repository: invalid case status %q", update.Status)
	}
	for _, status := range update.ExpectedStatuses {
		if !status.Valid() {
			return false, fmt.Errorf("evaluation repository: invalid expected case status %q", status)
		}
	}
	updates := map[string]any{
		"status":                update.Status,
		"classification":        update.Classification,
		"generated_answer":      update.GeneratedAnswer,
		"last_successful_stage": update.LastSuccessfulStage,
		"error_code":            update.ErrorCode,
		"error_message":         update.ErrorMessage,
		"updated_at":            time.Now().UTC(),
	}
	if update.Status.Terminal() {
		completedAt := update.CompletedAt
		if completedAt == nil {
			now := time.Now().UTC()
			completedAt = &now
		}
		updates["completed_at"] = *completedAt
		updates["lease_owner"] = ""
		updates["lease_expires_at"] = nil
	}
	query := r.db.WithContext(ctx).Model(&types.EvaluationCase{}).
		Where("tenant_id = ? AND run_id = ? AND id = ?", tenantID, runID, caseID)
	if update.ExpectedLeaseOwner != "" {
		query = query.Where("lease_owner = ? AND lease_expires_at > ?", update.ExpectedLeaseOwner, time.Now().UTC())
	}
	if len(update.ExpectedStatuses) > 0 {
		query = query.Where("status IN ?", update.ExpectedStatuses)
	}
	result := query.Updates(updates)
	return result.RowsAffected == 1, result.Error
}

func (r *evaluationRepository) RequestCancel(
	ctx context.Context,
	tenantID uint64,
	runID string,
	requestedAt time.Time,
) (bool, error) {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return false, err
	}
	if requestedAt.IsZero() {
		return false, errors.New("evaluation repository: requested_at is required")
	}
	result := r.db.WithContext(ctx).Model(&types.EvaluationRun{}).
		Where("tenant_id = ? AND id = ?", tenantID, runID).
		Where("status IN ?", []types.EvaluationRunStatus{
			types.EvaluationRunStatusQueued,
			types.EvaluationRunStatusPreparing,
			types.EvaluationRunStatusRunning,
			types.EvaluationRunStatusCancelling,
			types.EvaluationRunStatusCancelled,
		}).
		Updates(map[string]any{
			"status": gorm.Expr(
				"CASE WHEN status = ? THEN ? WHEN status = ? THEN ? ELSE ? END",
				types.EvaluationRunStatusQueued, types.EvaluationRunStatusCancelled,
				types.EvaluationRunStatusCancelled, types.EvaluationRunStatusCancelled,
				types.EvaluationRunStatusCancelling,
			),
			"cancel_requested_at": gorm.Expr("COALESCE(cancel_requested_at, ?)", requestedAt),
			"cancelled_at": gorm.Expr(
				"CASE WHEN status IN (?, ?) THEN COALESCE(cancelled_at, ?) ELSE cancelled_at END",
				types.EvaluationRunStatusQueued, types.EvaluationRunStatusCancelled, requestedAt,
			),
			"completed_at": gorm.Expr(
				"CASE WHEN status IN (?, ?) THEN COALESCE(completed_at, ?) ELSE completed_at END",
				types.EvaluationRunStatusQueued, types.EvaluationRunStatusCancelled, requestedAt,
			),
			"updated_at": requestedAt,
		})
	return result.RowsAffected == 1, result.Error
}

func (r *evaluationRepository) SetTemporaryResourceLease(
	ctx context.Context,
	tenantID uint64,
	runID, knowledgeBaseID string,
	expiresAt time.Time,
) error {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return err
	}
	if strings.TrimSpace(knowledgeBaseID) == "" || expiresAt.IsZero() {
		return errors.New("evaluation repository: knowledge_base_id and expires_at are required")
	}
	result := r.db.WithContext(ctx).Model(&types.EvaluationRun{}).
		Where("tenant_id = ? AND id = ?", tenantID, runID).
		Updates(map[string]any{
			"temporary_knowledge_base_id":         knowledgeBaseID,
			"temporary_resource_lease_expires_at": expiresAt,
			"temporary_resource_released_at":      nil,
			"updated_at":                          time.Now().UTC(),
		})
	return evaluationUpdateError(result)
}

func (r *evaluationRepository) MarkTemporaryResourceReleased(
	ctx context.Context,
	tenantID uint64,
	runID string,
	releasedAt time.Time,
) error {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return err
	}
	if releasedAt.IsZero() {
		return errors.New("evaluation repository: released_at is required")
	}
	result := r.db.WithContext(ctx).Model(&types.EvaluationRun{}).
		Where("tenant_id = ? AND id = ?", tenantID, runID).
		Updates(map[string]any{
			"temporary_resource_released_at": releasedAt,
			"updated_at":                     releasedAt,
		})
	return evaluationUpdateError(result)
}

func (r *evaluationRepository) UpsertStage(
	ctx context.Context,
	tenantID uint64,
	stage *types.EvaluationStage,
) error {
	if tenantID == 0 {
		return errors.New("evaluation repository: tenant_id is required")
	}
	if stage == nil {
		return errors.New("evaluation repository: stage is required")
	}
	if stage.TenantID == 0 {
		stage.TenantID = tenantID
	}
	if stage.TenantID != tenantID {
		return errors.New("evaluation repository: stage belongs to another tenant")
	}
	if stage.RunID == "" || stage.CaseID == "" {
		return errors.New("evaluation repository: stage run_id and case_id are required")
	}
	if !stage.StageName.Valid() {
		return fmt.Errorf("evaluation repository: invalid stage name %q", stage.StageName)
	}
	if stage.Attempt == 0 {
		stage.Attempt = 1
	}
	if stage.Attempt < 1 {
		return errors.New("evaluation repository: stage attempt must be positive")
	}
	if stage.Status == "" {
		stage.Status = types.EvaluationStageStatusPending
	}
	if !stage.Status.Valid() {
		return fmt.Errorf("evaluation repository: invalid stage status %q", stage.Status)
	}
	if err := r.requireEvaluationCase(ctx, tenantID, stage.RunID, stage.CaseID); err != nil {
		return err
	}
	hasInput := len(stage.InputSummary) > 0
	hasOutput := len(stage.OutputSnapshot) > 0
	hasUsage := len(stage.UsageSnapshot) > 0
	if !hasInput {
		stage.InputSummary = types.JSON(`{}`)
	}
	if !hasOutput {
		stage.OutputSnapshot = types.JSON(`{}`)
	}
	if !hasUsage {
		stage.UsageSnapshot = types.JSON(`{}`)
	}
	for name, value := range map[string]types.JSON{
		"input_summary": stage.InputSummary, "output_snapshot": stage.OutputSnapshot, "usage_snapshot": stage.UsageSnapshot,
	} {
		if err := validateEvaluationJSON(value, name); err != nil {
			return err
		}
	}
	if stage.ID == "" {
		stage.ID = uuid.NewString()
	}
	columns := []string{
		"status", "duration_ms", "error_code", "error_message", "started_at", "completed_at", "updated_at",
	}
	if hasInput {
		columns = append(columns, "input_summary")
	}
	if hasOutput {
		columns = append(columns, "output_snapshot")
	}
	if hasUsage {
		columns = append(columns, "usage_snapshot")
	}
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "tenant_id"}, {Name: "case_id"}, {Name: "stage_name"}, {Name: "attempt"},
		},
		DoUpdates: clause.AssignmentColumns(columns),
	}).Create(stage).Error
	if err != nil {
		return err
	}
	var stored types.EvaluationStage
	if err := r.db.WithContext(ctx).
		Where(
			"tenant_id = ? AND run_id = ? AND case_id = ? AND stage_name = ? AND attempt = ?",
			tenantID, stage.RunID, stage.CaseID, stage.StageName, stage.Attempt,
		).
		First(&stored).Error; err != nil {
		return err
	}
	*stage = stored
	return nil
}

func (r *evaluationRepository) UpsertMetricValue(
	ctx context.Context,
	tenantID uint64,
	metric *types.EvaluationMetricValue,
) error {
	if tenantID == 0 {
		return errors.New("evaluation repository: tenant_id is required")
	}
	if metric == nil {
		return errors.New("evaluation repository: metric is required")
	}
	if metric.TenantID == 0 {
		metric.TenantID = tenantID
	}
	if metric.TenantID != tenantID {
		return errors.New("evaluation repository: metric belongs to another tenant")
	}
	if metric.RunID == "" || strings.TrimSpace(metric.MetricName) == "" || strings.TrimSpace(metric.MetricVersion) == "" {
		return errors.New("evaluation repository: metric run_id, name, and version are required")
	}
	if !metric.Category.Valid() {
		return fmt.Errorf("evaluation repository: invalid metric category %q", metric.Category)
	}
	if metric.Comparator != "" && !metric.Comparator.Valid() {
		return fmt.Errorf("evaluation repository: invalid metric comparator %q", metric.Comparator)
	}
	if err := r.requireEvaluationRun(ctx, tenantID, metric.RunID); err != nil {
		return err
	}
	if metric.CaseID != "" {
		if err := r.requireEvaluationCase(ctx, tenantID, metric.RunID, metric.CaseID); err != nil {
			return err
		}
	}
	hasMetadata := len(metric.Metadata) > 0
	if !hasMetadata {
		metric.Metadata = types.JSON(`{}`)
	}
	if err := validateEvaluationJSON(metric.Metadata, "metadata"); err != nil {
		return err
	}
	if metric.ID == "" {
		metric.ID = uuid.NewString()
	}
	columns := []string{
		"category", "value", "unit", "sample_count", "ci_low", "ci_high", "comparator", "updated_at",
	}
	if hasMetadata {
		columns = append(columns, "metadata")
	}
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "tenant_id"}, {Name: "run_id"}, {Name: "case_id"}, {Name: "metric_name"}, {Name: "metric_version"},
		},
		DoUpdates: clause.AssignmentColumns(columns),
	}).Create(metric).Error
	if err != nil {
		return err
	}
	var stored types.EvaluationMetricValue
	if err := r.db.WithContext(ctx).
		Where(
			"tenant_id = ? AND run_id = ? AND case_id = ? AND metric_name = ? AND metric_version = ?",
			tenantID, metric.RunID, metric.CaseID, metric.MetricName, metric.MetricVersion,
		).
		First(&stored).Error; err != nil {
		return err
	}
	*metric = stored
	return nil
}

func (r *evaluationRepository) GetCase(
	ctx context.Context,
	tenantID uint64,
	runID, caseID string,
) (*types.EvaluationCase, error) {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return nil, err
	}
	if caseID == "" {
		return nil, errors.New("evaluation repository: case_id is required")
	}
	var evaluationCase types.EvaluationCase
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND run_id = ? AND id = ?", tenantID, runID, caseID).
		First(&evaluationCase).Error
	if err != nil {
		return nil, err
	}
	return &evaluationCase, nil
}

func (r *evaluationRepository) ListCases(
	ctx context.Context,
	tenantID uint64,
	runID string,
) ([]*types.EvaluationCase, error) {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return nil, err
	}
	var cases []*types.EvaluationCase
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND run_id = ?", tenantID, runID).
		Order("ordinal ASC, id ASC").Find(&cases).Error
	return cases, err
}

func (r *evaluationRepository) ListStages(
	ctx context.Context,
	tenantID uint64,
	runID, caseID string,
) ([]*types.EvaluationStage, error) {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return nil, err
	}
	query := r.db.WithContext(ctx).Where("tenant_id = ? AND run_id = ?", tenantID, runID)
	if caseID != "" {
		query = query.Where("case_id = ?", caseID)
	}
	var stages []*types.EvaluationStage
	err := query.Order("case_id ASC, attempt ASC, stage_name ASC, id ASC").Find(&stages).Error
	return stages, err
}

func (r *evaluationRepository) ListMetricValues(
	ctx context.Context,
	tenantID uint64,
	runID, caseID string,
) ([]*types.EvaluationMetricValue, error) {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return nil, err
	}
	query := r.db.WithContext(ctx).Where("tenant_id = ? AND run_id = ?", tenantID, runID)
	if caseID != "" {
		query = query.Where("case_id = ?", caseID)
	}
	var values []*types.EvaluationMetricValue
	err := query.Order("category ASC, metric_name ASC, metric_version ASC, case_id ASC, id ASC").Find(&values).Error
	return values, err
}

func (r *evaluationRepository) ListRecoverableRuns(
	ctx context.Context,
	tenantID uint64,
	now time.Time,
	limit int,
) ([]*types.EvaluationRun, error) {
	if tenantID == 0 || now.IsZero() {
		return nil, errors.New("evaluation repository: tenant_id and now are required")
	}
	var runs []*types.EvaluationRun
	err := r.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Where(
			"status = ? OR (status IN ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))",
			types.EvaluationRunStatusQueued,
			[]types.EvaluationRunStatus{
				types.EvaluationRunStatusPreparing,
				types.EvaluationRunStatusRunning,
				types.EvaluationRunStatusCancelling,
			},
			now,
		).
		Order("created_at ASC, id ASC").Limit(evaluationListLimit(limit)).Find(&runs).Error
	return runs, err
}

func (r *evaluationRepository) ListExpiredTemporaryResources(
	ctx context.Context,
	tenantID uint64,
	now time.Time,
	limit int,
) ([]*types.EvaluationRun, error) {
	if tenantID == 0 || now.IsZero() {
		return nil, errors.New("evaluation repository: tenant_id and now are required")
	}
	var runs []*types.EvaluationRun
	err := r.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Where("temporary_knowledge_base_id <> ''").
		Where("temporary_resource_released_at IS NULL").
		Where("temporary_resource_lease_expires_at IS NOT NULL AND temporary_resource_lease_expires_at <= ?", now).
		Where("lease_expires_at IS NULL OR lease_expires_at <= ?", now).
		Order("temporary_resource_lease_expires_at ASC, id ASC").
		Limit(evaluationListLimit(limit)).Find(&runs).Error
	return runs, err
}

func (r *evaluationRepository) requireEvaluationRun(ctx context.Context, tenantID uint64, runID string) error {
	var count int64
	err := r.db.WithContext(ctx).Model(&types.EvaluationRun{}).
		Where("tenant_id = ? AND id = ?", tenantID, runID).Count(&count).Error
	if err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *evaluationRepository) requireEvaluationCase(
	ctx context.Context,
	tenantID uint64,
	runID, caseID string,
) error {
	var count int64
	err := r.db.WithContext(ctx).Model(&types.EvaluationCase{}).
		Where("tenant_id = ? AND run_id = ? AND id = ?", tenantID, runID, caseID).Count(&count).Error
	if err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func ensureEvaluationRunJSON(run *types.EvaluationRun) {
	fields := []*types.JSON{
		&run.ConfigSnapshot,
		&run.InputBundle,
		&run.EnvironmentSnapshot,
		&run.ModelSnapshot,
		&run.PriceSnapshot,
		&run.SummarySnapshot,
	}
	for _, field := range fields {
		if len(*field) == 0 {
			*field = types.JSON(`{}`)
		}
	}
}

func validateEvaluationJSON(value types.JSON, field string) error {
	if len(value) == 0 || !json.Valid(value) {
		return fmt.Errorf("evaluation repository: %s must contain valid JSON", field)
	}
	return nil
}

func validateEvaluationScope(tenantID uint64, runID string) error {
	if tenantID == 0 || strings.TrimSpace(runID) == "" {
		return errors.New("evaluation repository: tenant_id and run_id are required")
	}
	return nil
}

func validateEvaluationLease(
	tenantID uint64,
	runID, leaseOwner string,
	now, leaseUntil time.Time,
) error {
	if err := validateEvaluationScope(tenantID, runID); err != nil {
		return err
	}
	if strings.TrimSpace(leaseOwner) == "" || now.IsZero() || leaseUntil.IsZero() {
		return errors.New("evaluation repository: lease_owner, now, and lease_until are required")
	}
	if !leaseUntil.After(now) {
		return errors.New("evaluation repository: lease_until must be after now")
	}
	return nil
}

func evaluationListLimit(limit int) int {
	if limit <= 0 {
		return defaultEvaluationListLimit
	}
	if limit > maxEvaluationListLimit {
		return maxEvaluationListLimit
	}
	return limit
}

func evaluationUpdateError(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

var _ interfaces.EvaluationRepository = (*evaluationRepository)(nil)
