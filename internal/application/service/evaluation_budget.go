package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
)

type evaluationBudgetRepository interface {
	ReserveEvaluationBudget(context.Context, uint64, string, types.EvaluationBudget) error
}

func (e *EvaluationService) withEvaluationBudget(ctx context.Context, run *types.EvaluationRun, config types.EvaluationBenchmarkConfig) (context.Context, error) {
	if modelcall.DefaultRecorder() == nil {
		return ctx, errors.New("evaluation requires an active model call recorder")
	}
	if err := config.Budget.Validate(); err != nil {
		return ctx, err
	}
	repo, ok := e.evaluationRepository.(evaluationBudgetRepository)
	if !ok {
		return ctx, errors.New("durable budget repository unavailable")
	}
	budget := *config.Budget
	allowed := map[string]bool{}
	models, err := e.resolveEvaluationModelEntities(ctx, config)
	if err != nil {
		return ctx, err
	}
	for _, model := range []*types.Model{models.embedding, models.generation, models.rerank, models.judge} {
		if model == nil {
			continue
		}
		if model.Source != types.ModelSourceLocal && !budget.AllowPaid {
			return ctx, errors.New("remote models require explicit paid opt-in")
		}
		allowed[model.ID] = true
	}
	var saved map[string]struct {
		ModelID  string                  `json:"model_id"`
		Status   string                  `json:"status"`
		Snapshot modelcall.PriceSnapshot `json:"snapshot"`
	}
	if err := json.Unmarshal(run.PriceSnapshot, &saved); err != nil {
		return ctx, err
	}
	prices := map[string]modelcall.PriceSnapshot{}
	for _, entry := range saved {
		if entry.Status == "priced" {
			prices[entry.ModelID] = entry.Snapshot
		}
	}
	ctx = modelcall.WithPriceSnapshots(ctx, prices)
	ctx = modelcall.WithEvidenceState(ctx)
	ctx = modelcall.WithEvalScope(ctx, run.ID, "")
	ctx = modelcall.WithEmbeddingCacheBypass(ctx, config.EmbeddingCacheBypass)
	ctx = modelcall.WithEmbeddingCacheNamespace(ctx, config.EmbeddingCacheNamespace)
	return modelcall.WithBudgetGuard(ctx, func(callCtx context.Context, modelID string, input, output int64) error {
		current, err := e.evaluationRepository.GetRun(callCtx, run.TenantID, run.ID)
		if err != nil {
			return err
		}
		if current.LeaseOwner != run.LeaseOwner || current.LeaseExpiresAt == nil || !current.LeaseExpiresAt.After(time.Now()) || current.Status.Terminal() || current.Status == types.EvaluationRunStatusCancelling {
			return errors.New("evaluation ownership lost or cancellation requested")
		}
		if err := modelcall.EvidenceError(callCtx); err != nil {
			return err
		}
		if !allowed[modelID] {
			return fmt.Errorf("model %s is outside the fixed evaluation model set", modelID)
		}
		if input < 0 || input > budget.MaxInputBytes || output < 0 || output > budget.MaxOutputTokens {
			return errors.New("evaluation input/output exceeds reserved per-call bounds")
		}
		if (modelID == models.generation.ID || models.judge != nil && modelID == models.judge.ID) && output == 0 {
			return errors.New("evaluation generation requires a finite output token limit")
		}
		reserved := budget
		// Free cloud embedding/rerank still requires remote opt-in, call limits,
		// durable reservations and ledger evidence. Missing pricing is never free.
		if explicitlyFreeEvaluationModel(models, modelID, prices[modelID], budget.Currency) {
			zero := int64(0)
			reserved.ReservationCostNanos = &zero
		}
		return repo.ReserveEvaluationBudget(callCtx, run.TenantID, run.ID, reserved)
	}), nil
}

func explicitlyFreeEvaluationModel(models evaluationResolvedModels, modelID string, price modelcall.PriceSnapshot, currency string) bool {
	if models.embedding != nil && modelID == models.embedding.ID {
		return explicitlyFreeEvaluationPrice(price, currency, modelcall.MeterEmbeddingToken)
	}
	if models.rerank != nil && modelID == models.rerank.ID {
		return explicitlyFreeEvaluationPrice(price, currency, modelcall.MeterRerankItem)
	}
	return false
}

func explicitlyFreeEvaluationPrice(price modelcall.PriceSnapshot, currency string, required modelcall.Meter) bool {
	if price.Version == "" || price.Currency != currency || len(price.Rates) == 0 {
		return false
	}
	found := false
	seen := map[modelcall.Meter]bool{}
	for _, rate := range price.Rates {
		if rate.Meter == "" || rate.UnitNanos != 0 || rate.PerUnits <= 0 || seen[rate.Meter] {
			return false
		}
		seen[rate.Meter] = true
		found = found || rate.Meter == required
	}
	return found && seen[modelcall.MeterRequest]
}
