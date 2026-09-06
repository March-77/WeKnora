package types

import (
	"errors"
	"strings"
)

// EvaluationBudget bounds provider work, including failed and replayed calls.
// PerCallCostNanos is an operator-reviewed upper bound at the byte/token caps,
// in Currency; it is a reservation, not measured provider spend.
type EvaluationBudget struct {
	// Internal reservation override, never accepted from HTTP/YAML. Used only
	// for a fixed price snapshot explicitly declaring a zero-priced model.
	ReservationCostNanos *int64 `json:"-" yaml:"-"`
	AllowPaid            bool   `json:"allow_paid" yaml:"allowPaid"`
	MaxCalls             int64  `json:"max_calls" yaml:"maxCalls"`
	MaxCostNanos         int64  `json:"max_cost_nanos" yaml:"maxCostNanos"`
	PerCallCostNanos     int64  `json:"per_call_cost_nanos" yaml:"perCallCostNanos"`
	MaxInputBytes        int64  `json:"max_input_bytes" yaml:"maxInputBytes"`
	MaxOutputTokens      int64  `json:"max_output_tokens" yaml:"maxOutputTokens"`
	Currency             string `json:"currency" yaml:"currency"`
}

func (b *EvaluationBudget) Validate() error {
	if b == nil || b.MaxCalls <= 0 || b.MaxCalls > 10_000_000 || b.MaxInputBytes <= 0 || b.MaxInputBytes > 256<<20 || b.MaxOutputTokens <= 0 || b.MaxOutputTokens > 32768 {
		return errors.New("evaluation budget requires positive bounded maxCalls, maxInputBytes and maxOutputTokens")
	}
	if b.MaxCostNanos < 0 || b.PerCallCostNanos < 0 || b.PerCallCostNanos > b.MaxCostNanos {
		return errors.New("invalid evaluation cost reservation bounds")
	}
	if b.ReservationCostNanos != nil && (*b.ReservationCostNanos < 0 || *b.ReservationCostNanos > b.PerCallCostNanos) {
		return errors.New("invalid internal reservation cost")
	}
	if b.AllowPaid && (b.PerCallCostNanos == 0 || b.MaxCostNanos == 0 || strings.TrimSpace(b.Currency) == "") {
		return errors.New("paid evaluation requires currency and positive per-call and total cost limits")
	}
	return nil
}

// EvaluationBudgetUsage is intentionally independent of asynchronous ledgers.
// Reservations are never refunded after a crash or ambiguous provider error.
type EvaluationBudgetUsage struct {
	RunID             string `gorm:"primaryKey;size:64" json:"run_id"`
	TenantID          uint64 `gorm:"index;not null" json:"tenant_id"`
	ReservedCalls     int64  `json:"reserved_calls"`
	ReservedCostNanos int64  `json:"reserved_cost_nanos"`
}

func (EvaluationBudgetUsage) TableName() string { return "evaluation_budget_usage" }
