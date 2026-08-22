package learning

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const RubricVersion = "feynman-keypoints/v1"

var sentenceBoundary = regexp.MustCompile(`[\n\r。！？!?；;]+`)

// RubricResult keeps the reason behind a Feynman-style assessment. The model
// may help author page key points in the Wiki pipeline, but this score is a
// deterministic, versioned calculation rather than an LLM-provided mastery
// number.
type RubricResult struct {
	Version          string   `json:"version"`
	Coverage         float64  `json:"coverage"`
	MatchedKeyPoints []string `json:"matched_key_points"`
	MissingKeyPoints []string `json:"missing_key_points"`
}

// DeriveKeyPoints uses authored metadata first and traceable Wiki summary text
// second. It never invents facts that are absent from the page.
func DeriveKeyPoints(authored []string, summary, title string, limit int) []string {
	if limit <= 0 || limit > 5 {
		limit = 5
	}
	seen := make(map[string]struct{})
	add := func(target *[]string, value string) {
		value = strings.TrimSpace(value)
		if utf8.RuneCountInString(value) < 3 {
			return
		}
		key := normalizeMappingText(value)
		if key == "" {
			return
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		*target = append(*target, value)
	}

	points := make([]string, 0, limit)
	for _, point := range authored {
		add(&points, point)
		if len(points) == limit {
			return points
		}
	}
	for _, sentence := range sentenceBoundary.Split(summary, -1) {
		add(&points, sentence)
		if len(points) == limit {
			return points
		}
	}
	if len(points) == 0 {
		add(&points, title)
	}
	return points
}

// ScoreExplanation scores key-point coverage using normalized token overlap.
// It deliberately does not judge prose quality or educational ability.
func ScoreExplanation(explanation string, keyPoints []string) RubricResult {
	result := RubricResult{Version: RubricVersion}
	if len(keyPoints) == 0 {
		return result
	}
	explanationNorm := normalizeMappingText(explanation)
	explanationTokens := rubricTokens(explanation)
	for _, point := range keyPoints {
		point = strings.TrimSpace(point)
		if point == "" {
			continue
		}
		pointNorm := normalizeMappingText(point)
		matched := pointNorm != "" && len([]rune(pointNorm)) >= 4 && strings.Contains(explanationNorm, pointNorm)
		if !matched {
			pointTokens := rubricTokens(point)
			matched = tokenCoverage(pointTokens, explanationTokens) >= 0.45
		}
		if matched {
			result.MatchedKeyPoints = append(result.MatchedKeyPoints, point)
		} else {
			result.MissingKeyPoints = append(result.MissingKeyPoints, point)
		}
	}
	total := len(result.MatchedKeyPoints) + len(result.MissingKeyPoints)
	if total > 0 {
		result.Coverage = float64(len(result.MatchedKeyPoints)) / float64(total)
	}
	return result
}

func rubricTokens(value string) map[string]struct{} {
	normalized := strings.ToLower(strings.TrimSpace(value))
	tokens := make(map[string]struct{})
	var word strings.Builder
	flush := func() {
		if word.Len() >= 2 {
			tokens[word.String()] = struct{}{}
		}
		word.Reset()
	}
	var hanRun []rune
	flushHan := func() {
		if len(hanRun) == 1 {
			tokens[string(hanRun)] = struct{}{}
		}
		for i := 0; i+1 < len(hanRun); i++ {
			tokens[string(hanRun[i:i+2])] = struct{}{}
		}
		hanRun = nil
	}
	for _, r := range normalized {
		switch {
		case unicode.Is(unicode.Han, r):
			flush()
			hanRun = append(hanRun, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushHan()
			word.WriteRune(r)
		default:
			flush()
			flushHan()
		}
	}
	flush()
	flushHan()
	return tokens
}

func tokenCoverage(expected, actual map[string]struct{}) float64 {
	if len(expected) == 0 {
		return 0
	}
	matched := 0
	for token := range expected {
		if _, ok := actual[token]; ok {
			matched++
		}
	}
	return float64(matched) / float64(len(expected))
}

// SortedKeyPoints makes persisted rubric details deterministic even when an
// authored metadata source was assembled through a map.
func SortedKeyPoints(points []string) []string {
	copyOf := append([]string(nil), points...)
	sort.Strings(copyOf)
	return copyOf
}
