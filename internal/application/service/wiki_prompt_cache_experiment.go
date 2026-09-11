package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"math"
	"strings"

	"github.com/Tencent/WeKnora/internal/evalops/wikiab"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	wikiABMaxCases       = 25
	wikiABMaxRepetitions = 10
	wikiABMaxInputBytes  = 4 << 20
)

// RunWikiPromptCacheExperiment is the operator-facing entry point for the
// fixed-query-set A/B harness. It resolves an existing tenant-scoped model and
// uses the same ledger-wrapped ChatStream implementation as production.
func (e *EvaluationService) RunWikiPromptCacheExperiment(
	ctx context.Context, request *types.WikiPromptCacheExperimentRequest,
) (*types.WikiPromptCacheExperimentReport, error) {
	if err := validateWikiPromptCacheExperiment(request); err != nil {
		return nil, err
	}
	if e.modelService == nil {
		return nil, errors.New("model service is unavailable")
	}
	model, err := e.modelService.GetChatModel(ctx, strings.TrimSpace(request.ModelID))
	if err != nil {
		return nil, fmt.Errorf("resolve wiki A/B chat model: %w", err)
	}
	if model == nil {
		return nil, errors.New("wiki A/B chat model is unavailable")
	}

	if err := request.Budget.Validate(); err != nil {
		return nil, err
	}
	models, err := e.modelService.ListModels(ctx)
	if err != nil {
		return nil, err
	}
	var entity *types.Model
	for _, candidate := range models {
		if candidate.ID == request.ModelID {
			entity = candidate
		}
	}
	if entity == nil || entity.Source != types.ModelSourceLocal && !request.Budget.AllowPaid {
		return nil, errors.New("Wiki experiment requires explicit remote model opt-in")
	}
	repo, ok := e.evaluationRepository.(evaluationBudgetRepository)
	if !ok {
		return nil, errors.New("durable budget repository unavailable")
	}
	runID := uuid.NewString()
	if request.ExperimentID != "" {
		runID = request.ExperimentID
		claimer, ok := e.evaluationRepository.(interface {
			ClaimEvaluationBudget(context.Context, uint64, string) error
		})
		if !ok {
			return nil, errors.New("experiment identity claims unavailable")
		}
		if err := claimer.ClaimEvaluationBudget(ctx, types.MustTenantIDFromContext(ctx), runID); err != nil {
			return nil, errors.New("experiment identity already claimed or unavailable; inspect existing evidence")
		}
	}
	price, priced := modelcall.PriceSnapshotForContext(ctx, request.ModelID)
	prices := map[string]modelcall.PriceSnapshot{}
	if priced {
		prices[request.ModelID] = price
	}
	ctx = modelcall.WithPriceSnapshots(ctx, prices)
	ctx = modelcall.WithEvidenceState(modelcall.WithEvalScope(ctx, runID, ""))
	ctx = modelcall.WithBudgetGuard(ctx, func(callCtx context.Context, modelID string, input, output int64) error {
		if modelID != request.ModelID || input > request.Budget.MaxInputBytes || output <= 0 || output > request.Budget.MaxOutputTokens {
			return errors.New("Wiki request exceeds budget bounds")
		}
		if err := modelcall.EvidenceError(callCtx); err != nil {
			return err
		}
		return repo.ReserveEvaluationBudget(callCtx, types.MustTenantIDFromContext(ctx), runID, *request.Budget)
	})
	thinking := false
	options := &chat.ChatOptions{
		Temperature: request.Temperature, TopP: request.TopP, Seed: request.Seed,
		MaxTokens: request.MaxTokens, Thinking: &thinking,
	}
	cases := make([]wikiab.PairedCase, len(request.Cases))
	for index, item := range request.Cases {
		cases[index] = wikiab.PairedCase{
			CaseKey: strings.TrimSpace(item.CaseKey), LegacyRenderedPrompt: item.LegacyRenderedPrompt,
			PageLocal: item.PageLocal,
		}
	}
	report, err := wikiab.RunPairedWithConfig(
		ctx, model, request.SystemRules, request.SharedContext, cases, options,
		wikiab.ExperimentConfig{Repetitions: request.Repetitions, Price: price},
	)
	if err != nil {
		return nil, fmt.Errorf("run wiki prompt-cache A/B: %w", err)
	}
	if err := modelcall.EvidenceError(ctx); err != nil {
		return nil, err
	}
	report.RunID = runID
	if encoded, encodeErr := json.Marshal(request); encodeErr == nil {
		digest := sha256.Sum256(encoded)
		report.InputFingerprint = hex.EncodeToString(digest[:])
	}
	return &report, nil
}

func validateWikiPromptCacheExperiment(request *types.WikiPromptCacheExperimentRequest) error {
	if request == nil {
		return errors.New("wiki A/B request is required")
	}
	if request.ExperimentID != "" {
		if _, err := uuid.Parse(request.ExperimentID); err != nil {
			return errors.New("experiment_id must be a UUID")
		}
	}
	if modelID := strings.TrimSpace(request.ModelID); modelID == "" || len(modelID) > 64 {
		return errors.New("model_id is required and must be at most 64 bytes")
	}
	if strings.TrimSpace(request.SystemRules) == "" || strings.TrimSpace(request.SharedContext) == "" {
		return errors.New("system_rules and shared_context are required")
	}
	if len(request.Cases) < 2 || len(request.Cases) > wikiABMaxCases {
		return fmt.Errorf("cases must contain 2..%d fixed pages", wikiABMaxCases)
	}
	if request.Repetitions < 2 || request.Repetitions > wikiABMaxRepetitions {
		return fmt.Errorf("repetitions must be in 2..%d", wikiABMaxRepetitions)
	}
	if math.IsNaN(request.Temperature) || math.IsInf(request.Temperature, 0) || request.Temperature < 0 || request.Temperature > 2 {
		return errors.New("temperature must be finite and in 0..2")
	}
	if math.IsNaN(request.TopP) || math.IsInf(request.TopP, 0) || request.TopP < 0 || request.TopP > 1 {
		return errors.New("top_p must be finite and in 0..1")
	}
	if request.MaxTokens < 0 || request.MaxTokens > 32768 {
		return errors.New("max_tokens must be in 0..32768")
	}
	totalBytes := len(request.SystemRules) + len(request.SharedContext)
	caseKeys := make(map[string]struct{}, len(request.Cases))
	for index, item := range request.Cases {
		key := strings.TrimSpace(item.CaseKey)
		if key == "" || len(key) > 128 {
			return fmt.Errorf("cases[%d].case_key is required and must be at most 128 bytes", index)
		}
		if _, duplicate := caseKeys[key]; duplicate {
			return fmt.Errorf("duplicate case_key %q", key)
		}
		caseKeys[key] = struct{}{}
		if strings.TrimSpace(item.LegacyRenderedPrompt) == "" || strings.TrimSpace(item.PageLocal) == "" {
			return fmt.Errorf("cases[%d] requires legacy_rendered_prompt and page_local", index)
		}
		totalBytes += len(item.LegacyRenderedPrompt) + len(item.PageLocal)
	}
	if totalBytes > wikiABMaxInputBytes {
		return fmt.Errorf("wiki A/B input exceeds %d bytes", wikiABMaxInputBytes)
	}
	return nil
}
