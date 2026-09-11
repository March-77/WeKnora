package service

import (
	"encoding/json"
	"reflect"

	"github.com/Tencent/WeKnora/internal/types"
)

// A regression gate measures a code change under a fixed experimental setup.
// Changed models/retrieval protocols need a separately reviewed baseline.
func evaluationBaselineMismatch(baseline, candidate *types.EvaluationRun) string {
	if baseline.Status != types.EvaluationRunStatusSucceeded {
		return "baseline execution did not succeed"
	}
	if baseline.DatasetHash == "" || baseline.DatasetHash != candidate.DatasetHash || baseline.FixtureHash == "" || baseline.FixtureHash != candidate.FixtureHash {
		return "baseline dataset or corpus hash differs"
	}
	var baseEnv, candidateEnv map[string]any
	_ = json.Unmarshal(baseline.EnvironmentSnapshot, &baseEnv)
	_ = json.Unmarshal(candidate.EnvironmentSnapshot, &candidateEnv)
	if baseEnv["accepted_input_sha256"] != candidateEnv["accepted_input_sha256"] {
		return "server-accepted input content differs"
	}
	for _, pair := range [][2]types.JSON{{baseline.ModelSnapshot, candidate.ModelSnapshot}, {baseline.PriceSnapshot, candidate.PriceSnapshot}} {
		if !evaluationSnapshotsEqual(pair[0], pair[1]) {
			return "baseline model or price snapshot differs"
		}
	}
	var left, right types.EvaluationBenchmarkConfig
	if json.Unmarshal(baseline.ConfigSnapshot, &left) != nil || json.Unmarshal(candidate.ConfigSnapshot, &right) != nil {
		return "baseline configuration snapshot is invalid"
	}
	normalize := func(c types.EvaluationBenchmarkConfig) types.EvaluationBenchmarkConfig {
		c.Name, c.Dataset.Path, c.KnowledgeBase.Fixtures = "", "", ""
		c.Budget = nil
		if c.QualityProtocol == "public-quality-v2" {
			if c.Compare != nil {
				comparison := *c.Compare
				comparison.BaselineRunID = ""
				c.Compare = &comparison
			}
		} else {
			c.Compare, c.Thresholds = nil, nil
		}
		c.EmbeddingCacheNamespace = ""
		return c
	}
	if !reflect.DeepEqual(normalize(left), normalize(right)) {
		return "baseline experimental configuration differs; review a new baseline"
	}
	return ""
}

// PostgreSQL jsonb can reorder keys and whitespace on a round trip.
func evaluationSnapshotsEqual(a, b []byte) bool {
	var left, right any
	return json.Unmarshal(a, &left) == nil && json.Unmarshal(b, &right) == nil && reflect.DeepEqual(left, right)
}

func evaluationMetricVersionsMatch(values []*types.EvaluationMetricValue) bool {
	for _, value := range values {
		if value == nil {
			return false
		}
		valid := value.MetricVersion == evaluationMetricVersion
		switch value.MetricName {
		case "answer_em", "answer_f1":
			valid = false
			for _, language := range []string{"zh", "en"} {
				for _, version := range []string{"v1", "v2"} {
					valid = valid || value.MetricVersion == "weknora.answer."+language+"."+version
				}
			}
		case "rgb_answer_accuracy":
			valid = value.MetricVersion == "rgb.and-or.v1" || value.MetricVersion == "rgb.and-or.v2"
		}
		if !valid {
			return false
		}
	}
	return len(values) > 0
}

func evaluationMetricSchemasEqual(left, right []*types.EvaluationMetricValue) bool {
	schema := func(values []*types.EvaluationMetricValue) map[string]string {
		result := map[string]string{}
		for _, v := range values {
			if v == nil {
				return nil
			}
			if old, ok := result[v.MetricName]; ok && old != v.MetricVersion {
				return nil
			}
			result[v.MetricName] = v.MetricVersion
		}
		return result
	}
	l, r := schema(left), schema(right)
	return len(l) > 0 && len(r) > 0 && reflect.DeepEqual(l, r)
}
