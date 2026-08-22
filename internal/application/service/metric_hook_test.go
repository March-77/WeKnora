package service

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestHookMetricPreservesNonRelevantRanks(t *testing.T) {
	hook := NewHookMetric(1)
	hook.recordInit(0)
	hook.recordQaPair(0, &types.QAPair{
		QID: 1, Question: "q", PIDs: []int{2}, Passages: []string{"relevant"}, Answer: "answer",
	})
	hook.recordSearchResult(0, []*types.SearchResult{
		{ChunkIndex: 99, Content: "irrelevant"},
		{ChunkIndex: 2, Content: "relevant"},
	})
	hook.recordFinish(0)

	result := hook.MetricResult()
	require.InDelta(t, 0.5, result.RetrievalMetrics.Precision, 1e-9)
	require.InDelta(t, 0.5, result.RetrievalMetrics.MRR, 1e-9)
	require.InDelta(t, 0.5, result.RetrievalMetrics.MAP, 1e-9)
	require.Less(t, result.RetrievalMetrics.NDCG3, 1.0)
}

func TestEvaluationPassageIDPrefersStableMetadata(t *testing.T) {
	require.Equal(t, 7, evaluationPassageID(&types.SearchResult{
		ChunkIndex: 99,
		Metadata:   map[string]string{"eval_passage_id": "7"},
	}))
	require.Equal(t, 8, evaluationPassageID(&types.SearchResult{
		ChunkIndex:    99,
		ChunkMetadata: types.JSON(`{"eval_passage_id":"8"}`),
	}))
	require.Equal(t, 99, evaluationPassageID(&types.SearchResult{ChunkIndex: 99}))
}
