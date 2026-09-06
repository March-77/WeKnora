package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type wikiABServiceChat struct{}

func (*wikiABServiceChat) Chat(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
	return nil, nil
}
func (*wikiABServiceChat) GetModelName() string { return "wiki-ab" }
func (*wikiABServiceChat) GetModelID() string   { return "wiki-ab-model" }
func (*wikiABServiceChat) ChatStream(ctx context.Context, messages []chat.Message, opts *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	if err := modelcall.Reserve(ctx, "wiki-ab-model", 100, int64(opts.MaxTokens)); err != nil {
		return nil, err
	}
	status, cached := types.PromptCacheStatusMiss, 0
	if len(messages) > 0 && messages[0].Role == "system" {
		status, cached = types.PromptCacheStatusHit, 80
	}
	stream := make(chan types.StreamResponse, 1)
	stream <- types.StreamResponse{Content: "ok", Usage: &types.TokenUsage{
		PromptTokens: 100, CompletionTokens: 5, CacheReadTokens: cached,
		CacheStatus: status, CacheReported: true,
	}}
	close(stream)
	return stream, nil
}

func TestRunWikiPromptCacheExperimentExecutesPairedFixedSet(t *testing.T) {
	repo := &wikiBudgetStub{}
	service := &EvaluationService{evaluationRepository: repo, modelService: &stubModelService{chatModel: &wikiABServiceChat{}, availableModels: []*types.Model{{ID: "wiki-ab-model", Source: types.ModelSourceLocal}}}}
	request := &types.WikiPromptCacheExperimentRequest{
		Budget: &types.EvaluationBudget{MaxCalls: 8, MaxInputBytes: 1024, MaxOutputTokens: 32}, MaxTokens: 32,
		ModelID: "wiki-ab-model", SystemRules: "rules", SharedContext: "shared", Repetitions: 2,
		Cases: []types.WikiPromptCacheExperimentCase{
			{CaseKey: "alpha", LegacyRenderedPrompt: "legacy alpha", PageLocal: "page alpha"},
			{CaseKey: "beta", LegacyRenderedPrompt: "legacy beta", PageLocal: "page beta"},
		},
	}
	report, err := service.RunWikiPromptCacheExperiment(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7)), request)
	if err != nil {
		t.Fatal(err)
	}
	if report.ModelID != "wiki-ab-model" || report.CacheHitRateDeltaPP == nil || *report.CacheHitRateDeltaPP != 100 {
		t.Fatalf("report=%+v", report)
	}
	if len(report.Variants) != 2 || report.Variants[0].UniquePrefixes != 2 || report.Variants[1].UniquePrefixes != 1 {
		t.Fatalf("prefix evidence=%+v", report.Variants)
	}
	if repo.calls != 8 || len(report.RunID) != 36 {
		t.Fatalf("budget and ledger linkage: calls=%d run=%s", repo.calls, report.RunID)
	}
}

type wikiBudgetStub struct {
	interfaces.EvaluationRepository
	calls int64
}

func (s *wikiBudgetStub) ReserveEvaluationBudget(_ context.Context, tenant uint64, _ string, b types.EvaluationBudget) error {
	if tenant != 7 || s.calls >= b.MaxCalls {
		return errors.New("budget exhausted")
	}
	s.calls++
	return nil
}

func TestValidateWikiPromptCacheExperimentRejectsDuplicateCase(t *testing.T) {
	request := &types.WikiPromptCacheExperimentRequest{
		ModelID: "model", SystemRules: "rules", SharedContext: "shared", Repetitions: 2,
		Cases: []types.WikiPromptCacheExperimentCase{
			{CaseKey: "same", LegacyRenderedPrompt: "legacy a", PageLocal: "page a"},
			{CaseKey: "same", LegacyRenderedPrompt: "legacy b", PageLocal: "page b"},
		},
	}
	if err := validateWikiPromptCacheExperiment(request); err == nil {
		t.Fatal("expected duplicate case_key validation error")
	}
}
