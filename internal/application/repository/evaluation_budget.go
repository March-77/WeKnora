package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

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
