package learning

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeriveKeyPointsPrefersAuthoredThenSummary(t *testing.T) {
	points := DeriveKeyPoints(
		[]string{"向量索引使用近似最近邻", "召回率与延迟需要权衡"},
		"索引构建需要选择距离度量。查询阶段返回候选。",
		"向量索引",
		3,
	)
	require.Equal(t, []string{
		"向量索引使用近似最近邻",
		"召回率与延迟需要权衡",
		"索引构建需要选择距离度量",
	}, points)
}

func TestScoreExplanationReturnsMatchedAndMissingReasons(t *testing.T) {
	result := ScoreExplanation(
		"向量索引通常通过近似最近邻降低查询延迟，但需要在召回率和速度之间做权衡。",
		[]string{"使用近似最近邻", "召回率与延迟需要权衡", "必须执行精确全表扫描"},
	)
	require.Equal(t, RubricVersion, result.Version)
	require.Len(t, result.MatchedKeyPoints, 2)
	require.Len(t, result.MissingKeyPoints, 1)
	require.InDelta(t, 2.0/3.0, result.Coverage, 1e-9)
}

func TestScoreExplanationDoesNotInventCoverage(t *testing.T) {
	result := ScoreExplanation("我还不理解这个主题", []string{"倒排索引", "BM25 词频"})
	require.Zero(t, result.Coverage)
	require.Empty(t, result.MatchedKeyPoints)
	require.Len(t, result.MissingKeyPoints, 2)
}
