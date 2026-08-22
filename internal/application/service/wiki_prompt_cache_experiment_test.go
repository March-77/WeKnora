package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

type wikiABServiceChat struct{}

func (*wikiABServiceChat) Chat(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
	return nil, nil
}
func (*wikiABServiceChat) GetModelName() string { return "wiki-ab" }
func (*wikiABServiceChat) GetModelID() string   { return "wiki-ab-model" }
func (*wikiABServiceChat) ChatStream(_ context.Context, messages []chat.Message, _ *chat.ChatOptions) (<-chan types.StreamResponse, error) {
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
	service := &EvaluationService{modelService: &stubModelService{chatModel: &wikiABServiceChat{}}}
	request := &types.WikiPromptCacheExperimentRequest{
		ModelID: "wiki-ab-model", SystemRules: "rules", SharedContext: "shared", Repetitions: 2,
		Cases: []types.WikiPromptCacheExperimentCase{
			{CaseKey: "alpha", LegacyRenderedPrompt: "legacy alpha", PageLocal: "page alpha"},
			{CaseKey: "beta", LegacyRenderedPrompt: "legacy beta", PageLocal: "page beta"},
		},
	}
	report, err := service.RunWikiPromptCacheExperiment(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if report.ModelID != "wiki-ab-model" || report.CacheHitRateDeltaPP == nil || *report.CacheHitRateDeltaPP != 100 {
		t.Fatalf("report=%+v", report)
	}
	if len(report.Variants) != 2 || report.Variants[0].UniquePrefixes != 2 || report.Variants[1].UniquePrefixes != 1 {
		t.Fatalf("prefix evidence=%+v", report.Variants)
	}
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
