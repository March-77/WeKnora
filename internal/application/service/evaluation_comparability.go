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
		c.Budget, c.Compare, c.Thresholds = nil, nil, nil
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
		if value != nil && value.MetricVersion != evaluationMetricVersion {
			return false
		}
	}
	return len(values) > 0
}
