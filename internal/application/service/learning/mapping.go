package learning

import (
	"sort"
	"strings"
	"unicode"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	MappingVersion       = "wiki-page-mapping/v1"
	MappingDirectNode    = "direct_node"
	MappingSourceRef     = "source_ref"
	MappingTitleExact    = "title_exact"
	MappingLexical       = "lexical"
	MappingUnmapped      = "unmapped"
	weakMappingThreshold = 0.80
	mappingAmbiguityGap  = 0.05
)

// MappingInput represents one piece of evidence before it is attached to a
// Wiki page. SourceRef is preferred over free text; NodeSlug is accepted only
// after the target is verified against the caller-authorized page set.
type MappingInput struct {
	NodeSlug  string
	SourceRef string
	Text      string
}

// MappingCandidate is the non-sensitive page projection used by the mapper.
type MappingCandidate struct {
	Slug       string
	Title      string
	PageType   string
	Aliases    []string
	SourceRefs []string
}

// MappingAlternative is safe to persist for diagnostics: it contains a page
// identifier and score, never the private source text that was compared.
type MappingAlternative struct {
	NodeSlug string  `json:"node_slug"`
	Score    float64 `json:"score"`
}

// MappingResult records both accepted and rejected decisions. A rejected
// result remains useful evidence provenance but must never update mastery.
type MappingResult struct {
	NodeSlug     string
	Method       string
	Score        float64
	Version      string
	Rejected     bool
	Alternatives []MappingAlternative
}

// MapEvidence applies the conservative mapping priority from the Learning
// Graph design: verified node -> source ref -> exact title/alias -> high
// confidence lexical candidate -> reject. Ambiguous candidates are rejected
// even when the best score exceeds the threshold.
func MapEvidence(input MappingInput, pages []MappingCandidate) MappingResult {
	result := MappingResult{Method: MappingUnmapped, Version: MappingVersion, Rejected: true}
	if len(pages) == 0 {
		return result
	}

	if slug := strings.TrimSpace(input.NodeSlug); slug != "" {
		for _, page := range pages {
			if page.Slug == slug {
				return MappingResult{NodeSlug: slug, Method: MappingDirectNode, Score: 1, Version: MappingVersion}
			}
		}
		return result
	}

	if sourceID := types.WikiSourceKnowledgeID(input.SourceRef); sourceID != "" {
		var matched []string
		for _, page := range pages {
			for _, ref := range page.SourceRefs {
				if types.WikiSourceKnowledgeID(ref) == sourceID {
					matched = append(matched, page.Slug)
					break
				}
			}
		}
		sort.Strings(matched)
		if len(matched) == 1 {
			return MappingResult{NodeSlug: matched[0], Method: MappingSourceRef, Score: 1, Version: MappingVersion}
		}
		if len(matched) > 1 {
			// A source document normally has one stable summary page plus a
			// number of concepts it merely contributed to. Prefer that unique
			// summary: it is an exact source mapping, whereas choosing one of the
			// contributed concepts would be an unsupported guess.
			var summarySlug string
			summaryCount := 0
			for _, page := range pages {
				if page.PageType != types.WikiPageTypeSummary {
					continue
				}
				for _, slug := range matched {
					if page.Slug == slug {
						summarySlug = slug
						summaryCount++
					}
				}
			}
			if summaryCount == 1 {
				return MappingResult{NodeSlug: summarySlug, Method: MappingSourceRef, Score: 1, Version: MappingVersion}
			}
			result.Alternatives = make([]MappingAlternative, 0, len(matched))
			for _, slug := range matched {
				result.Alternatives = append(result.Alternatives, MappingAlternative{NodeSlug: slug, Score: 1})
			}
			return result
		}
	}

	query := normalizeMappingText(input.Text)
	if query == "" {
		return result
	}

	var exact []string
	for _, page := range pages {
		for _, label := range append([]string{page.Title}, page.Aliases...) {
			if normalizeMappingText(label) == query {
				exact = append(exact, page.Slug)
				break
			}
		}
	}
	sort.Strings(exact)
	if len(exact) == 1 {
		return MappingResult{NodeSlug: exact[0], Method: MappingTitleExact, Score: 1, Version: MappingVersion}
	}
	if len(exact) > 1 {
		for _, slug := range exact {
			result.Alternatives = append(result.Alternatives, MappingAlternative{NodeSlug: slug, Score: 1})
		}
		return result
	}

	scored := make([]MappingAlternative, 0, len(pages))
	for _, page := range pages {
		best := mappingSimilarity(query, normalizeMappingText(page.Title))
		for _, alias := range page.Aliases {
			if score := mappingSimilarity(query, normalizeMappingText(alias)); score > best {
				best = score
			}
		}
		if best > 0 {
			scored = append(scored, MappingAlternative{NodeSlug: page.Slug, Score: best})
		}
	}
	return SelectScoredMapping(scored)
}

// SelectScoredMapping applies the production acceptance threshold and
// ambiguity margin to candidates from a lexical, entity-linking, or embedding
// retrieval stage. The offline evaluator calls this gate with fixed scored
// candidates; MapEvidence uses it for its built-in lexical fallback.
func SelectScoredMapping(scored []MappingAlternative) MappingResult {
	result := MappingResult{Method: MappingUnmapped, Version: MappingVersion, Rejected: true}
	filtered := make([]MappingAlternative, 0, len(scored))
	for _, candidate := range scored {
		if strings.TrimSpace(candidate.NodeSlug) == "" || !finite(candidate.Score) || candidate.Score <= 0 {
			continue
		}
		candidate.Score = clamp01(candidate.Score)
		filtered = append(filtered, candidate)
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].Score != filtered[j].Score {
			return filtered[i].Score > filtered[j].Score
		}
		return filtered[i].NodeSlug < filtered[j].NodeSlug
	})
	if len(filtered) > 3 {
		filtered = filtered[:3]
	}
	result.Alternatives = filtered
	if len(filtered) == 0 || filtered[0].Score < weakMappingThreshold {
		return result
	}
	if len(filtered) > 1 && filtered[0].Score-filtered[1].Score < mappingAmbiguityGap {
		return result
	}
	result.NodeSlug = filtered[0].NodeSlug
	result.Method = MappingLexical
	result.Score = filtered[0].Score
	result.Rejected = false
	return result
}

func normalizeMappingText(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func mappingSimilarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	// A title embedded in a longer, user-authored evidence sentence is a
	// grounded match, but stays below an exact label match.
	if (strings.Contains(a, b) || strings.Contains(b, a)) && minRuneLen(a, b) >= 4 {
		return 0.88
	}
	aBigrams := runeBigrams(a)
	bBigrams := runeBigrams(b)
	if len(aBigrams) == 0 || len(bBigrams) == 0 {
		return 0
	}
	intersection := 0
	for gram, countA := range aBigrams {
		if countB := bBigrams[gram]; countB > 0 {
			if countA < countB {
				intersection += countA
			} else {
				intersection += countB
			}
		}
	}
	total := 0
	for _, count := range aBigrams {
		total += count
	}
	for _, count := range bBigrams {
		total += count
	}
	return 2 * float64(intersection) / float64(total)
}

func runeBigrams(value string) map[string]int {
	runes := []rune(value)
	grams := make(map[string]int)
	if len(runes) == 1 {
		grams[string(runes)] = 1
		return grams
	}
	for i := 0; i+1 < len(runes); i++ {
		grams[string(runes[i:i+2])]++
	}
	return grams
}

func minRuneLen(a, b string) int {
	la, lb := len([]rune(a)), len([]rune(b))
	if la < lb {
		return la
	}
	return lb
}
