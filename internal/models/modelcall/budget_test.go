package modelcall

import (
	"context"
	"errors"
	"testing"
)

func TestBudgetGuardFailsClosedForEvaluation(t *testing.T) {
	ctx := WithEvidenceState(WithEvalScope(context.Background(), "run", "case"))
	if Reserve(ctx, "model", 1, 1) == nil {
		t.Fatal("unguarded evaluation reached provider")
	}
	stop := errors.New("exhausted")
	ctx = WithBudgetGuard(ctx, func(context.Context, string, int64, int64) error { return stop })
	if !errors.Is(Reserve(ctx, "model", 1, 1), stop) {
		t.Fatal("budget rejection lost")
	}
	if !errors.Is(EvidenceError(ctx), stop) {
		t.Fatal("a pipeline could swallow the budget rejection")
	}
	if Reserve(context.Background(), "model", 1, 1) != nil {
		t.Fatal("ordinary application traffic affected")
	}
}

func TestSubBatchRequestPricingUsesObservedProviderCount(t *testing.T) {
	event := Event{Descriptor: Descriptor{CallType: CallTypeEmbedding}, ProviderRequests: 3, AppCacheMisses: 9}
	if event.Quantities()[MeterRequest] != 3 {
		t.Fatal("sub-batch request charges were collapsed")
	}
	event.ProviderRequests, event.AppCacheMisses, event.AppCacheHits = 0, 0, 9
	if event.Quantities()[MeterRequest] != 0 {
		t.Fatal("fully cached embedding charged a provider request")
	}
}
