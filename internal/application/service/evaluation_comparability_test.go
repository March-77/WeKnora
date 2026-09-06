package service

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestBaselineRejectsChangedEvidenceAndAcceptsJSONBRoundTrip(t *testing.T) {
	base := &types.EvaluationRun{Status: types.EvaluationRunStatusSucceeded, DatasetHash: "dataset", FixtureHash: "corpus",
		ConfigSnapshot: types.JSON(`{"version":1,"generation":{"model_ref":"m"},"seed":2026}`),
		ModelSnapshot:  types.JSON(`{"b":2,"a":1}`), PriceSnapshot: types.JSON(`{}`)}
	candidate := *base
	candidate.CodeCommit = "new-code"
	candidate.ModelSnapshot = types.JSON(`{ "a": 1, "b": 2 }`)
	if reason := evaluationBaselineMismatch(base, &candidate); reason != "" {
		t.Fatal(reason)
	}
	for _, mutate := range []func(*types.EvaluationRun){
		func(r *types.EvaluationRun) { r.DatasetHash = "different" },
		func(r *types.EvaluationRun) { r.FixtureHash = "different" },
		func(r *types.EvaluationRun) { r.ModelSnapshot = types.JSON(`{"a":9}`) },
		func(r *types.EvaluationRun) { r.PriceSnapshot = types.JSON(`{"price":"new"}`) },
		func(r *types.EvaluationRun) { r.ConfigSnapshot = types.JSON(`{"version":1,"seed":7}`) },
	} {
		changed := candidate
		mutate(&changed)
		if evaluationBaselineMismatch(base, &changed) == "" {
			t.Fatal("incompatible baseline accepted")
		}
	}
	base.Status = types.EvaluationRunStatusFailed
	if evaluationBaselineMismatch(base, &candidate) == "" {
		t.Fatal("failed baseline accepted")
	}
}

func TestMetricVersionMismatchAndEmptyEvidenceRejected(t *testing.T) {
	if evaluationMetricVersionsMatch(nil) {
		t.Fatal("empty evidence accepted")
	}
	if evaluationMetricVersionsMatch([]*types.EvaluationMetricValue{{MetricVersion: "weknora.evalops.v1"}}) {
		t.Fatal("old metric semantics accepted")
	}
	if !evaluationMetricVersionsMatch([]*types.EvaluationMetricValue{{MetricVersion: evaluationMetricVersion}}) {
		t.Fatal("current metric rejected")
	}
}
