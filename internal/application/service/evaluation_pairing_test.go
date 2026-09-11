package service

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/Tencent/WeKnora/internal/evalops"
	"github.com/Tencent/WeKnora/internal/types"
)

func TestEvaluationQuestionPairingDoesNotCountScenariosAsIndependent(t *testing.T) {
	var cases []*types.EvaluationCase
	var values []*types.EvaluationMetricValue
	for question := 0; question < 8; question++ {
		for i, rate := range []string{"0", "0.2", "0.4", "0.6", "0.8", "1"} {
			key := fmt.Sprintf("noise:%d:noise=%s", question, rate)
			cases = append(cases, &types.EvaluationCase{ID: key, CaseKey: key, InputSnapshot: types.JSON(`{"variant":"noise","scenario_protocol":"rgb-five-passage-e2e-v1"}`)})
			v := float64(i) / 5
			values = append(values, &types.EvaluationMetricValue{CaseID: key, MetricName: "rgb_answer_accuracy", Value: &v})
		}
	}
	c, b, evidence := pairEvaluationQuestionSamples(values, cases, values, cases)
	if len(c["rgb_answer_accuracy"]) != 8 || evidence.Metrics["rgb_answer_accuracy"].PairedExpanded != 48 {
		t.Fatalf("wrong denominators: %+v", evidence)
	}
	limit := .05
	gate := evalops.EvaluateMetricGate(evalops.MetricGate{Metric: "rgb_answer_accuracy", Direction: evalops.HigherIsBetter, MaxRelativeRegression: &limit, MinSamples: 24}, c["rgb_answer_accuracy"], b["rgb_answer_accuracy"], 2026)
	if gate.Status != evalops.GateInconclusive || gate.SampleCount != 8 {
		t.Fatalf("expanded cases satisfied independent minimum: %+v", gate)
	}
	for _, value := range c["rgb_answer_accuracy"] {
		if value != .5 {
			t.Fatal("scenario weights changed")
		}
	}
	reversed := append([]*types.EvaluationCase(nil), cases...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	other, _, _ := pairEvaluationQuestionSamples(values, reversed, values, cases)
	if !reflect.DeepEqual(c, other) {
		t.Fatal("pair order depends on database order")
	}
	// One missing scenario metric excludes the entire question, not just the scenario.
	c, _, evidence = pairEvaluationQuestionSamples(values[1:], cases, values, cases)
	if len(c["rgb_answer_accuracy"]) != 7 || len(evidence.Metrics["rgb_answer_accuracy"].Excluded) != 1 {
		t.Fatalf("partial question accepted: %+v", evidence)
	}
	// A matching but incomplete scenario set in both runs is still invalid.
	c, _, evidence = pairEvaluationQuestionSamples(values[1:], cases[1:], values[1:], cases[1:])
	if len(c["rgb_answer_accuracy"]) != 7 || len(evidence.Metrics["rgb_answer_accuracy"].Excluded) != 1 {
		t.Fatal("identically truncated scenario sets accepted")
	}
}

func TestEvaluationQualityProtocolCannotPairWithLegacy(t *testing.T) {
	base := &types.EvaluationRun{Status: types.EvaluationRunStatusSucceeded, DatasetHash: "d", FixtureHash: "f", ModelSnapshot: types.JSON(`{}`), PriceSnapshot: types.JSON(`{}`), ConfigSnapshot: types.JSON(`{"answer_scoring_version":"v2"}`)}
	candidate := *base
	candidate.ConfigSnapshot = types.JSON(`{"answer_scoring_version":"v2","quality_protocol":"public-quality-v2"}`)
	if evaluationBaselineMismatch(base, &candidate) == "" {
		t.Fatal("incompatible statistical units paired")
	}
}

func TestEvaluationQualityProtocolRejectsChangedGatePolicy(t *testing.T) {
	base := &types.EvaluationRun{Status: types.EvaluationRunStatusSucceeded, DatasetHash: "d", FixtureHash: "f", ModelSnapshot: types.JSON(`{}`), PriceSnapshot: types.JSON(`{}`), ConfigSnapshot: types.JSON(`{"quality_protocol":"public-quality-v2","thresholds":{"recall":{"max_regression":0.05}},"compare":{"min_paired_cases":24}}`)}
	candidate := *base
	for _, config := range []string{
		`{"quality_protocol":"public-quality-v2","thresholds":{"recall":{"max_regression":0.1}},"compare":{"min_paired_cases":24}}`,
		`{"quality_protocol":"public-quality-v2","thresholds":{"recall":{"max_regression":0.05}},"compare":{"min_paired_cases":8}}`,
	} {
		candidate.ConfigSnapshot = types.JSON(config)
		if evaluationBaselineMismatch(base, &candidate) == "" {
			t.Fatal("changed gate policy accepted")
		}
	}
	candidate.ConfigSnapshot = types.JSON(`{"quality_protocol":"public-quality-v2","thresholds":{"recall":{"max_regression":0.05}},"compare":{"min_paired_cases":24,"baseline_run_id":"baseline"}}`)
	if reason := evaluationBaselineMismatch(base, &candidate); reason != "" {
		t.Fatal(reason)
	}
}
