package learning

import (
	"math"
	"sort"
	"strings"
)

const recommendationMMRLambda = 0.75

// RecommendationCandidate contains only data already authorized for the
// caller. Permission filtering must happen before candidates reach this pure
// ranker; response-time hiding is not an access-control mechanism.
type RecommendationCandidate struct {
	NodeSlug      string
	Title         string
	PageType      string
	Branch        string
	Prerequisites []string
	LinkCount     int
	Difficulty    float64
	Interest      float64
	Novelty       float64
}

// RecommendationState is the ranker's mastery projection.
type RecommendationState struct {
	Mastery    float64
	Confidence float64
	Status     string
}

// RankedRecommendation exposes every factor instead of a single opaque score.
type RankedRecommendation struct {
	NodeSlug              string
	Title                 string
	Score                 float64
	PrerequisiteReadiness float64
	MasteryGap            float64
	GraphImportance       float64
	InterestAffinity      float64
	DifficultyFit         float64
	Novelty               float64
	PrerequisiteCount     int
	Reasons               []string
	branch                string
	pageType              string
}

// RankRecommendations applies prerequisite hard constraints, the six-factor
// score, and deterministic MMR diversification. Excluded contains dismissed,
// deleted, or otherwise blocked node slugs.
func RankRecommendations(
	candidates []RecommendationCandidate,
	states map[string]RecommendationState,
	excluded map[string]struct{},
	limit int,
) []RankedRecommendation {
	if limit <= 0 {
		limit = 5
	}
	maxLinks := 0
	masterySum := 0.0
	masteryCount := 0
	for _, candidate := range candidates {
		if candidate.LinkCount > maxLinks {
			maxLinks = candidate.LinkCount
		}
		if state, ok := states[candidate.NodeSlug]; ok && state.Confidence > 0 {
			masterySum += clamp01(state.Mastery)
			masteryCount++
		}
	}
	learnerLevel := 0.5
	if masteryCount > 0 {
		learnerLevel = masterySum / float64(masteryCount)
	}
	idealDifficulty := 1 + 4*learnerLevel

	pool := make([]RankedRecommendation, 0, len(candidates))
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.NodeSlug) == "" {
			continue
		}
		if _, blocked := excluded[candidate.NodeSlug]; blocked {
			continue
		}
		state, hasState := states[candidate.NodeSlug]
		if hasState && state.Status == StatusMastered {
			continue
		}

		readiness, ready := prerequisiteReadiness(candidate.Prerequisites, states)
		if !ready {
			continue
		}
		gap := 0.75
		if hasState {
			gap = math.Max(0.05, 1-clamp01(state.Mastery))
		}
		importance := 0.5
		if maxLinks > 0 {
			importance = 0.35 + 0.65*math.Log1p(float64(maxInt(candidate.LinkCount, 0)))/math.Log1p(float64(maxLinks))
		}
		interest := boundedFactor(candidate.Interest, 0.55)
		novelty := boundedFactor(candidate.Novelty, 0.75)
		difficulty := candidate.Difficulty
		if difficulty < 1 || difficulty > 5 || !finite(difficulty) {
			difficulty = 3
		}
		difficultyFit := math.Max(0.35, 1-math.Abs(difficulty-idealDifficulty)/4)
		score := readiness * gap * importance * interest * difficultyFit * novelty
		reasons := []string{"prerequisites_ready", "mastery_gap"}
		if interest >= 0.7 {
			reasons = append(reasons, "interest_match")
		}
		if importance >= 0.7 {
			reasons = append(reasons, "graph_bridge")
		}
		pool = append(pool, RankedRecommendation{
			NodeSlug:              candidate.NodeSlug,
			Title:                 candidate.Title,
			Score:                 score,
			PrerequisiteReadiness: readiness,
			MasteryGap:            gap,
			GraphImportance:       importance,
			InterestAffinity:      interest,
			DifficultyFit:         difficultyFit,
			Novelty:               novelty,
			PrerequisiteCount:     len(candidate.Prerequisites),
			Reasons:               reasons,
			branch:                candidate.Branch,
			pageType:              candidate.PageType,
		})
	}
	if len(pool) == 0 {
		return []RankedRecommendation{}
	}
	maxScore := 0.0
	for _, item := range pool {
		if item.Score > maxScore {
			maxScore = item.Score
		}
	}

	selected := make([]RankedRecommendation, 0, minInt(limit, len(pool)))
	for len(pool) > 0 && len(selected) < limit {
		bestIndex := 0
		bestMMR := math.Inf(-1)
		for i, candidate := range pool {
			normalizedScore := candidate.Score
			if maxScore > 0 {
				normalizedScore /= maxScore
			}
			maxSimilarity := 0.0
			for _, existing := range selected {
				if sim := recommendationSimilarity(candidate, existing); sim > maxSimilarity {
					maxSimilarity = sim
				}
			}
			mmr := recommendationMMRLambda*normalizedScore - (1-recommendationMMRLambda)*maxSimilarity
			if mmr > bestMMR || (mmr == bestMMR && candidate.NodeSlug < pool[bestIndex].NodeSlug) {
				bestMMR = mmr
				bestIndex = i
			}
		}
		selected = append(selected, pool[bestIndex])
		pool = append(pool[:bestIndex], pool[bestIndex+1:]...)
	}
	return selected
}

func prerequisiteReadiness(prerequisites []string, states map[string]RecommendationState) (float64, bool) {
	if len(prerequisites) == 0 {
		return 1, true
	}
	total := 0.0
	seen := make(map[string]struct{}, len(prerequisites))
	for _, prerequisite := range prerequisites {
		prerequisite = strings.TrimSpace(prerequisite)
		if prerequisite == "" {
			continue
		}
		if _, duplicate := seen[prerequisite]; duplicate {
			continue
		}
		seen[prerequisite] = struct{}{}
		state, ok := states[prerequisite]
		if !ok || state.Status != StatusMastered {
			return 0, false
		}
		total += clamp01(state.Mastery)
	}
	if len(seen) == 0 {
		return 1, true
	}
	return total / float64(len(seen)), true
}

func recommendationSimilarity(a, b RankedRecommendation) float64 {
	similarity := 0.0
	if a.branch != "" && a.branch == b.branch {
		similarity += 0.7
	}
	if a.pageType != "" && a.pageType == b.pageType {
		similarity += 0.3
	}
	return math.Min(1, similarity)
}

func boundedFactor(value, fallback float64) float64 {
	if !finite(value) || value <= 0 {
		return fallback
	}
	return math.Max(0.2, math.Min(1, value))
}

func clamp01(value float64) float64 {
	if !finite(value) || value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// SortRecommendationsByScore is useful to consumers that want the raw score
// order instead of MMR order (for diagnostics and benchmark reports).
func SortRecommendationsByScore(items []RankedRecommendation) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Score != items[j].Score {
			return items[i].Score > items[j].Score
		}
		return items[i].NodeSlug < items[j].NodeSlug
	})
}
