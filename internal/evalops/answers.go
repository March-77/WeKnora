package evalops

import (
	"regexp"
	"strings"
	"unicode"
)

var englishArticles = regexp.MustCompile(`\b(a|an|the)\b`)

// AnswerBody removes only WeKnora citation tags, including their attributes.
// It does not extract a short answer, remove explanations, or assert correctness.
var kbCitation = regexp.MustCompile(`(?is)</?kb\b(?:"[^"]*"|'[^']*'|[^'">])*>`)

func AnswerBody(prediction string) string {
	return strings.TrimSpace(kbCitation.ReplaceAllString(prediction, ""))
}

// RGBAnswerCorrectV2 retains AND-of-OR groups, but scores the answer body and
// requires numeric aliases to match a complete numeric token. The v1 function
// below remains available for reproducibility of historical results.
func RGBAnswerCorrectV2(prediction string, groups []any, language string) float64 {
	prediction = strings.ToLower(AnswerBody(prediction))
	if language == "zh" {
		prediction = strings.ReplaceAll(prediction, " ", "")
	}
	if len(groups) == 0 {
		return 0
	}
	for _, group := range groups {
		aliases := []any{group}
		if list, ok := group.([]any); ok {
			aliases = list
		}
		matched := false
		for _, alias := range aliases {
			value, ok := alias.(string)
			if !ok || value == "" {
				continue
			}
			value = strings.ToLower(value)
			if numericAlias.MatchString(value) {
				for _, token := range numericToken.FindAllString(prediction, -1) {
					// Some locked RGB labels omit the percent unit (e.g. 5.7).
					// Keep that existing convention; never match a numeric substring.
					if !strings.HasSuffix(value, "%") && !strings.HasSuffix(value, "％") {
						token = strings.TrimRight(token, "%％")
					}
					if token == value {
						matched = true
					}
				}
			} else if strings.Contains(prediction, value) {
				matched = true
			}
		}
		if !matched {
			return 0
		}
	}
	return 1
}

var numericAlias = regexp.MustCompile(`^[+-]?[0-9]+(?:[.,][0-9]+)*(?:%|％)?$`)
var numericToken = regexp.MustCompile(`[+-]?[0-9]+(?:[.,][0-9]+)*(?:%|％)?`)

// AnswerScores computes best-reference normalized EM and bag-of-token F1.
// Chinese uses Unicode characters (an adapted E2E metric, not CMRC's official
// mixed-segmentation/LCS scorer). English follows Hotpot's normalization.
func AnswerScores(prediction string, answers []string, language string) (float64, float64) {
	normalize := func(value string) string {
		value = strings.ToLower(value)
		value = strings.Map(func(r rune) rune {
			if language == "zh" && (unicode.IsPunct(r) || unicode.IsSpace(r)) {
				return -1
			}
			if language != "zh" && strings.ContainsRune(`!"#$%&'()*+,-./:;<=>?@[\]^_`+"`"+`{|}~`, r) {
				return -1
			}
			return r
		}, value)
		if language != "zh" {
			value = englishArticles.ReplaceAllString(value, " ")
		}
		return strings.Join(strings.Fields(value), " ")
	}
	tokens := func(value string) []string {
		if language == "zh" {
			return strings.Split(value, "")
		}
		return strings.Fields(value)
	}
	p := normalize(prediction)
	em, best := 0.0, 0.0
	for _, answer := range answers {
		a := normalize(answer)
		if p == a {
			em = 1
			best = 1
			continue
		}
		if language != "zh" && (p == "yes" || p == "no" || p == "noanswer" || a == "yes" || a == "no" || a == "noanswer") {
			continue
		}
		pt, at := tokens(p), tokens(a)
		counts := map[string]int{}
		for _, token := range at {
			counts[token]++
		}
		overlap := 0
		for _, token := range pt {
			if counts[token] > 0 {
				overlap++
				counts[token]--
			}
		}
		if len(pt)+len(at) > 0 {
			best = max(best, 2*float64(overlap)/float64(len(pt)+len(at)))
		}
	}
	return em, best
}

// RGBAnswerCorrect preserves the upstream AND-of-OR answer convention.
func RGBAnswerCorrect(prediction string, groups []any, language string) float64 {
	prediction = strings.ToLower(prediction)
	if language == "zh" {
		prediction = strings.ReplaceAll(prediction, " ", "")
	}
	if len(groups) == 0 {
		return 0
	}
	for _, group := range groups {
		matched := false
		switch value := group.(type) {
		case string:
			matched = value != "" && strings.Contains(prediction, strings.ToLower(value))
		case []any:
			for _, alias := range value {
				if text, ok := alias.(string); ok && text != "" && strings.Contains(prediction, strings.ToLower(text)) {
					matched = true
				}
			}
		}
		if !matched {
			return 0
		}
	}
	return 1
}
