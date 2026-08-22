package learning

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRankRecommendationsEnforcesPrerequisitesAndExclusions(t *testing.T) {
	states := map[string]RecommendationState{
		"concept/basics":   {Mastery: 0.9, Confidence: 0.8, Status: StatusMastered},
		"concept/advanced": {Mastery: 0.2, Confidence: 0.3, Status: StatusLearning},
	}
	candidates := []RecommendationCandidate{
		{NodeSlug: "concept/vector", Title: "Vector", Prerequisites: []string{"concept/basics"}, LinkCount: 8, Interest: 0.9, Novelty: 0.8},
		{NodeSlug: "concept/blocked", Title: "Blocked", Prerequisites: []string{"concept/advanced"}, LinkCount: 20, Interest: 1, Novelty: 1},
		{NodeSlug: "concept/dismissed", Title: "Dismissed", LinkCount: 30, Interest: 1, Novelty: 1},
	}
	ranked := RankRecommendations(candidates, states, map[string]struct{}{"concept/dismissed": {}}, 5)
	require.Len(t, ranked, 1)
	require.Equal(t, "concept/vector", ranked[0].NodeSlug)
	require.Equal(t, 1, ranked[0].PrerequisiteCount)
}

func TestRankRecommendationsNeverReturnsMasteredTarget(t *testing.T) {
	states := map[string]RecommendationState{
		"concept/done": {Mastery: 0.95, Confidence: 0.9, Status: StatusMastered},
	}
	ranked := RankRecommendations([]RecommendationCandidate{{NodeSlug: "concept/done", Title: "Done"}}, states, nil, 5)
	require.Empty(t, ranked)
}

func TestRankRecommendationsUsesMMRForBranchDiversity(t *testing.T) {
	candidates := []RecommendationCandidate{
		{NodeSlug: "a/one", Title: "A1", Branch: "a", PageType: "concept", LinkCount: 10, Interest: 1, Novelty: 1},
		{NodeSlug: "a/two", Title: "A2", Branch: "a", PageType: "concept", LinkCount: 9, Interest: 1, Novelty: 1},
		{NodeSlug: "b/one", Title: "B1", Branch: "b", PageType: "entity", LinkCount: 8, Interest: 1, Novelty: 1},
	}
	ranked := RankRecommendations(candidates, nil, nil, 2)
	require.Len(t, ranked, 2)
	require.Equal(t, "a/one", ranked[0].NodeSlug)
	require.Equal(t, "b/one", ranked[1].NodeSlug)
}

func TestRankRecommendationsTieBreakIsStable(t *testing.T) {
	candidates := []RecommendationCandidate{
		{NodeSlug: "z", Title: "Z", LinkCount: 1},
		{NodeSlug: "a", Title: "A", LinkCount: 1},
	}
	first := RankRecommendations(candidates, nil, nil, 2)
	second := RankRecommendations(candidates, nil, nil, 2)
	require.Equal(t, first, second)
	require.Equal(t, "a", first[0].NodeSlug)
}
