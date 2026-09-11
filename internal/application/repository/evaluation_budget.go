package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ClaimEvaluationBudget binds a caller-recorded experiment ID once, before any
// provider request. An ambiguous failure must be inspected, never resubmitted.
func (r *evaluationRepository) ClaimEvaluationBudget(ctx context.Context, tenantID uint64, runID string) error {
	if tenantID == 0 || runID == "" {
		return errors.New("budget claim requires tenant and run")
	}
	return r.db.WithContext(ctx).Create(&types.EvaluationBudgetUsage{RunID: runID, TenantID: tenantID}).Error
}

// GetEvaluationBudgetUsage returns only the requested tenant's durable reservation.
func (r *evaluationRepository) GetEvaluationBudgetUsage(ctx context.Context, tenantID uint64, runID string) (*types.EvaluationBudgetUsage, error) {
	var row types.EvaluationBudgetUsage
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND run_id = ?", tenantID, runID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// ReserveEvaluationBudget atomically consumes one conservative reservation.
// The predicate prevents overspending across workers and process restarts.
func (r *evaluationRepository) ReserveEvaluationBudget(ctx context.Context, tenantID uint64, runID string, budget types.EvaluationBudget) error {
	if tenantID == 0 || runID == "" {
		return errors.New("budget requires tenant and run")
	}
	if err := budget.Validate(); err != nil {
		return err
	}
	cost := budget.PerCallCostNanos
	if budget.ReservationCostNanos != nil {
		cost = *budget.ReservationCostNanos
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row := types.EvaluationBudgetUsage{RunID: runID, TenantID: tenantID}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		result := tx.Model(&types.EvaluationBudgetUsage{}).
			Where("tenant_id = ? AND run_id = ? AND reserved_calls < ? AND reserved_cost_nanos <= ?", tenantID, runID, budget.MaxCalls, budget.MaxCostNanos-cost).
			Updates(map[string]any{"reserved_calls": gorm.Expr("reserved_calls + 1"), "reserved_cost_nanos": gorm.Expr("reserved_cost_nanos + ?", cost)})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("evaluation budget exhausted or tenant mismatch")
		}
		return nil
	})
}
