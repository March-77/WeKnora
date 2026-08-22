package learning

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func mappingFixture() []MappingCandidate {
	return []MappingCandidate{
		{Slug: "concept/vector-index", Title: "向量索引", Aliases: []string{"Vector Index"}, SourceRefs: []string{"doc-vector|向量检索指南"}},
		{Slug: "concept/reranking", Title: "重排序", Aliases: []string{"Reranking"}, SourceRefs: []string{"doc-rerank|重排序指南"}},
		{Slug: "concept/embeddings", Title: "文本嵌入", Aliases: []string{"Text Embeddings"}, SourceRefs: []string{"doc-embed|嵌入指南"}},
	}
}

func TestMapEvidenceUsesPriorityOrder(t *testing.T) {
	pages := mappingFixture()

	direct := MapEvidence(MappingInput{NodeSlug: "concept/reranking", SourceRef: "doc-vector"}, pages)
	require.Equal(t, MappingDirectNode, direct.Method)
	require.Equal(t, "concept/reranking", direct.NodeSlug)

	source := MapEvidence(MappingInput{SourceRef: "doc-vector|renamed"}, pages)
	require.Equal(t, MappingSourceRef, source.Method)
	require.Equal(t, "concept/vector-index", source.NodeSlug)

	exact := MapEvidence(MappingInput{Text: "vector index"}, pages)
	require.Equal(t, MappingTitleExact, exact.Method)
	require.Equal(t, "concept/vector-index", exact.NodeSlug)

	weak := MapEvidence(MappingInput{Text: "我正在学习向量索引原理"}, pages)
	require.Equal(t, MappingLexical, weak.Method)
	require.False(t, weak.Rejected)
}

func TestMapEvidenceRejectsUnknownOrUnverifiedTargets(t *testing.T) {
	pages := mappingFixture()
	require.True(t, MapEvidence(MappingInput{NodeSlug: "concept/not-there"}, pages).Rejected)
	require.True(t, MapEvidence(MappingInput{Text: "完全无关的烘焙配方"}, pages).Rejected)
	require.True(t, MapEvidence(MappingInput{}, pages).Rejected)
}

func TestMapEvidenceRejectsAmbiguousSourceAndExactAliases(t *testing.T) {
	pages := mappingFixture()
	pages = append(pages, MappingCandidate{
		Slug: "concept/vector-index-advanced", Title: "高级向量索引",
		Aliases: []string{"Vector Index"}, SourceRefs: []string{"doc-vector|同一来源"},
	})

	source := MapEvidence(MappingInput{SourceRef: "doc-vector"}, pages)
	require.True(t, source.Rejected)
	require.Len(t, source.Alternatives, 2)

	exact := MapEvidence(MappingInput{Text: "Vector Index"}, pages)
	require.True(t, exact.Rejected)
	require.Len(t, exact.Alternatives, 2)
}

func TestMapEvidencePrefersUniqueSummaryForSharedSource(t *testing.T) {
	pages := mappingFixture()
	pages[0].PageType = "concept"
	pages = append(pages, MappingCandidate{
		Slug: "summary/doc-vector", Title: "向量检索指南", PageType: "summary",
		SourceRefs: []string{"doc-vector|向量检索指南"},
	})

	result := MapEvidence(MappingInput{SourceRef: "doc-vector"}, pages)
	require.False(t, result.Rejected)
	require.Equal(t, "summary/doc-vector", result.NodeSlug)
}

func TestMappingSimilarityIsDeterministicForCJKAndLatin(t *testing.T) {
	require.Equal(t, mappingSimilarity("向量索引", "向量索引"), mappingSimilarity("向量索引", "向量索引"))
	require.Greater(t, mappingSimilarity("vectorindex", "vectorindices"), 0.5)
	require.Equal(t, 0.0, mappingSimilarity("", "anything"))
}

func TestSelectScoredMappingUsesProductionThresholdAndMargin(t *testing.T) {
	accepted := SelectScoredMapping([]MappingAlternative{
		{NodeSlug: "concept/vector", Score: 0.84},
		{NodeSlug: "concept/search", Score: 0.34},
	})
	require.False(t, accepted.Rejected)
	require.Equal(t, "concept/vector", accepted.NodeSlug)
	require.Equal(t, MappingLexical, accepted.Method)

	ambiguous := SelectScoredMapping([]MappingAlternative{
		{NodeSlug: "language/python", Score: 0.84},
		{NodeSlug: "biology/python", Score: 0.82},
	})
	require.True(t, ambiguous.Rejected)
	require.Len(t, ambiguous.Alternatives, 2)

	belowThreshold := SelectScoredMapping([]MappingAlternative{{NodeSlug: "concept/vector", Score: 0.79}})
	require.True(t, belowThreshold.Rejected)
}
