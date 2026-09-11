package service

import (
	"encoding/json"
	"math"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

type evaluationQuestionGroup struct {
	cases map[string]string // stable scenario key to run-local case ID
	valid bool
}

func evaluationQuestionGroups(cases []*types.EvaluationCase) map[string]*evaluationQuestionGroup {
	groups := map[string]*evaluationQuestionGroup{}
	noise := map[string]bool{}
	for _, item := range cases {
		if item == nil {
			continue
		}
		var meta struct {
			Variant  string `json:"variant"`
			Protocol string `json:"scenario_protocol"`
		}
		_ = json.Unmarshal(item.InputSnapshot, &meta)
		key, valid := item.CaseKey, true
		isNoise := meta.Variant == "noise" && meta.Protocol == "rgb-five-passage-e2e-v1"
		if isNoise {
			before, suffix, found := strings.Cut(key, ":noise=")
			valid = found && (suffix == "0" || suffix == "0.2" || suffix == "0.4" || suffix == "0.6" || suffix == "0.8" || suffix == "1")
			key = before
		}
		if groups[key] == nil {
			groups[key] = &evaluationQuestionGroup{cases: map[string]string{}, valid: true}
		}
		g := groups[key]
		if _, duplicate := g.cases[item.CaseKey]; duplicate {
			valid = false
		}
		g.cases[item.CaseKey] = item.ID
		g.valid = g.valid && valid && item.ID != "" && key != ""
		noise[key] = noise[key] || isNoise
	}
	for key, g := range groups {
		expected := 1
		if noise[key] {
			expected = 6
		}
		g.valid = g.valid && len(g.cases) == expected
	}
	return groups
}

// pairEvaluationQuestionSamples averages complete scenarios within each original
// question before resampling. Missing metric/scenario evidence cannot contribute
// a partial question or inflate the minimum independent paired sample count.
func pairEvaluationQuestionSamples(
	candidateValues []*types.EvaluationMetricValue, candidateCases []*types.EvaluationCase,
	baselineValues []*types.EvaluationMetricValue, baselineCases []*types.EvaluationCase,
) (map[string][]float64, map[string][]float64, *types.EvaluationPairingEvidence) {
	cg, bg := evaluationQuestionGroups(candidateCases), evaluationQuestionGroups(baselineCases)
	evidence := &types.EvaluationPairingEvidence{Protocol: "public-quality-v2", SamplingUnit: "original_question",
		CandidateOriginals: len(cg), BaselineOriginals: len(bg), CandidateExpanded: len(candidateCases), BaselineExpanded: len(baselineCases),
		Metrics: map[string]types.EvaluationPairingMetric{}}
	index := func(values []*types.EvaluationMetricValue) map[string]map[string]float64 {
		result := map[string]map[string]float64{}
		for _, value := range values {
			if value == nil || value.CaseID == "" {
				continue
			}
			if result[value.MetricName] == nil {
				result[value.MetricName] = map[string]float64{}
			}
			v := math.NaN()
			if value.Value != nil {
				v = *value.Value
			}
			if _, duplicate := result[value.MetricName][value.CaseID]; duplicate {
				v = math.NaN()
			}
			result[value.MetricName][value.CaseID] = v
		}
		return result
	}
	ci, bi := index(candidateValues), index(baselineValues)
	keys := map[string]bool{}
	for k := range cg {
		keys[k] = true
	}
	for k := range bg {
		keys[k] = true
	}
	ordered := make([]string, 0, len(keys))
	for k := range keys {
		ordered = append(ordered, k)
	}
	sort.Strings(ordered)
	metrics := map[string]bool{}
	for k := range ci {
		metrics[k] = true
	}
	for k := range bi {
		metrics[k] = true
	}
	candidate, baseline := map[string][]float64{}, map[string][]float64{}
	for metric := range metrics {
		counts := types.EvaluationPairingMetric{Excluded: map[string]string{}}
		for _, key := range ordered {
			c, b := cg[key], bg[key]
			if c == nil || b == nil || !c.valid || !b.valid || len(c.cases) != len(b.cases) {
				counts.Excluded[key] = "original question or complete scenario set unavailable"
				continue
			}
			scenarios := make([]string, 0, len(c.cases))
			for s := range c.cases {
				scenarios = append(scenarios, s)
			}
			sort.Strings(scenarios)
			csum, bsum, complete := 0.0, 0.0, true
			for _, scenario := range scenarios {
				cid := c.cases[scenario]
				bid, present := b.cases[scenario]
				cv, cok := ci[metric][cid]
				bv, bok := bi[metric][bid]
				if !present || !cok || !bok || math.IsNaN(cv) || math.IsNaN(bv) || math.IsInf(cv, 0) || math.IsInf(bv, 0) {
					complete = false
					break
				}
				csum += cv
				bsum += bv
			}
			if !complete {
				counts.Excluded[key] = "paired scenario metric missing, duplicated or non-finite"
				continue
			}
			candidate[metric] = append(candidate[metric], csum/float64(len(scenarios)))
			baseline[metric] = append(baseline[metric], bsum/float64(len(scenarios)))
			counts.PairedOriginals++
			counts.PairedExpanded += len(scenarios)
		}
		evidence.Metrics[metric] = counts
	}
	return candidate, baseline, evidence
}
