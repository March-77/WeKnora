package types

import "testing"

func TestEvaluationBudgetRequiresExplicitFinitePaidBounds(t *testing.T) {
	var missing *EvaluationBudget
	if missing.Validate() == nil {
		t.Fatal("missing budget accepted")
	}
	local := EvaluationBudget{MaxCalls: 10, MaxInputBytes: 1024, MaxOutputTokens: 32}
	if err := local.Validate(); err != nil {
		t.Fatal(err)
	}
	paid := local
	paid.AllowPaid = true
	if paid.Validate() == nil {
		t.Fatal("unbounded paid budget accepted")
	}
	paid.Currency, paid.PerCallCostNanos, paid.MaxCostNanos = "USD", 2, 10
	if err := paid.Validate(); err != nil {
		t.Fatal(err)
	}
	paid.PerCallCostNanos = 11
	if paid.Validate() == nil {
		t.Fatal("one call exceeds total budget")
	}
}
