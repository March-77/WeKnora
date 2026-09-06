package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type queryBoundaryRepository struct {
	interfaces.EvaluationRepository
}

func (*queryBoundaryRepository) ListStages(context.Context, uint64, string, string) ([]*types.EvaluationStage, error) {
	return nil, nil
}
func (*queryBoundaryRepository) ListMetricValues(context.Context, uint64, string, string) ([]*types.EvaluationMetricValue, error) {
	return nil, nil
}
func (*queryBoundaryRepository) UpsertStage(context.Context, uint64, *types.EvaluationStage) error {
	return nil
}

type queryBoundarySession struct {
	interfaces.SessionService
	t      *testing.T
	task   string
	called bool
	err    error
}

func (s *queryBoundarySession) KnowledgeQAByEvent(_ context.Context, managed *types.ChatManage, pipeline []types.EventType) error {
	s.called = true
	require.Equal(s.t, "雅芳河还叫什么？", managed.Query)
	require.Equal(s.t, managed.Query, managed.RewriteQuery, "search must embed the actual question without an LLM rewrite")
	require.Equal(s.t, "cloud-chat", managed.ChatModelID)
	require.NotNil(s.t, managed.SummaryConfig.Thinking)
	require.False(s.t, *managed.SummaryConfig.Thinking)
	require.Equal(s.t, 256, managed.SummaryConfig.MaxTokens)
	if s.task == "retrieval" {
		require.Equal(s.t, []types.EventType{types.CHUNK_SEARCH, types.CHUNK_RERANK}, pipeline)
	} else {
		require.Equal(s.t, types.Pipline["rag"], pipeline)
	}
	return s.err // Stop at the real session boundary; this offline test never invokes providers.
}

func TestEvaluationPassesQuestionToRetrievalBoundary(t *testing.T) {
	for _, task := range []string{"retrieval", "qa"} {
		t.Run(task, func(t *testing.T) {
			thinking := false
			cfg := types.EvaluationBenchmarkConfig{Generation: types.EvaluationGenerationConfig{Thinking: &thinking, MaxTokens: 256}}
			session := &queryBoundarySession{t: t, task: task, err: errors.New("stop after query boundary")}
			svc := &EvaluationService{config: &config.Config{Conversation: &config.ConversationConfig{Summary: &config.SummaryConfig{}}}, evaluationRepository: &queryBoundaryRepository{}, sessionService: session}
			run := &types.EvaluationRun{ID: "offline", ConfigSnapshot: mustEvalJSON(cfg)}
			item := &types.EvaluationCase{Question: "雅芳河还叫什么？", InputSnapshot: mustEvalJSON(map[string]string{"task": task})}
			err := svc.executeEvaluationCase(context.Background(), run, item, "kb", evaluationFixtureIndex{}, evaluationResolvedModels{generation: &types.Model{ID: "cloud-chat"}})
			require.ErrorIs(t, err, session.err)
			require.True(t, session.called)
		})
	}
}
