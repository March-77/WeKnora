package service

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/evalops"
	"github.com/Tencent/WeKnora/internal/types"
)

func TestPairEvaluationMetricSamplesUsesCaseKeys(t *testing.T) {
	value := func(number float64) *float64 { return &number }
	candidateCases := []*types.EvaluationCase{
		{ID: "candidate-b", CaseKey: "b"},
		{ID: "candidate-a", CaseKey: "a"},
		{ID: "candidate-only", CaseKey: "candidate-only"},
	}
	baselineCases := []*types.EvaluationCase{
		{ID: "baseline-a", CaseKey: "a"},
		{ID: "baseline-b", CaseKey: "b"},
		{ID: "baseline-only", CaseKey: "baseline-only"},
	}
	candidateValues := []*types.EvaluationMetricValue{
		{CaseID: "candidate-b", MetricName: "mrr", Value: value(.7)},
		{CaseID: "candidate-a", MetricName: "mrr", Value: value(.8)},
		{CaseID: "candidate-only", MetricName: "mrr", Value: value(.9)},
	}
	baselineValues := []*types.EvaluationMetricValue{
		{CaseID: "baseline-a", MetricName: "mrr", Value: value(.85)},
		{CaseID: "baseline-b", MetricName: "mrr", Value: value(.75)},
		{CaseID: "baseline-only", MetricName: "mrr", Value: value(.95)},
	}

	candidate, baseline := pairEvaluationMetricSamples(
		candidateValues, candidateCases, baselineValues, baselineCases,
	)
	if !reflect.DeepEqual(candidate["mrr"], []float64{.8, .7}) {
		t.Fatalf("candidate samples = %v", candidate["mrr"])
	}
	if !reflect.DeepEqual(baseline["mrr"], []float64{.85, .75}) {
		t.Fatalf("baseline samples = %v", baseline["mrr"])
	}
}

func TestEvaluationGenerationCheckpointRequiresCompleteMetrics(t *testing.T) {
	answer := "durable answer"
	stage := &types.EvaluationStage{
		StageName:      types.EvaluationStageGeneration,
		Status:         types.EvaluationStageStatusSucceeded,
		OutputSnapshot: mustEvalJSON(evaluationGenerationOutput{GeneratedAnswer: answer}),
	}
	metrics := make([]*types.EvaluationMetricValue, 0, evaluationDeterministicMetricCount)
	for _, name := range evaluationDeterministicMetricNames {
		metrics = append(metrics, &types.EvaluationMetricValue{MetricName: name, MetricVersion: evaluationMetricVersion})
	}
	if checkpoint, _ := evaluationGenerationCheckpoint([]*types.EvaluationStage{stage}, metrics[:len(metrics)-1]); checkpoint != nil {
		t.Fatal("partial metrics must not make a resumable checkpoint")
	}
	checkpoint, judgeComplete := evaluationGenerationCheckpoint([]*types.EvaluationStage{stage}, metrics)
	if checkpoint == nil || checkpoint.GeneratedAnswer != answer || judgeComplete {
		t.Fatalf("checkpoint=%#v judgeComplete=%v", checkpoint, judgeComplete)
	}
	judge := &types.EvaluationStage{StageName: types.EvaluationStageJudge, Status: types.EvaluationStageStatusSucceeded}
	_, judgeComplete = evaluationGenerationCheckpoint([]*types.EvaluationStage{stage, judge}, metrics)
	if !judgeComplete {
		t.Fatal("successful judge stage was not detected")
	}
	arbitrary := make([]*types.EvaluationMetricValue, evaluationDeterministicMetricCount)
	for index := range arbitrary {
		arbitrary[index] = &types.EvaluationMetricValue{MetricName: string(rune('a' + index)), MetricVersion: evaluationMetricVersion}
	}
	if checkpoint, _ := evaluationGenerationCheckpoint([]*types.EvaluationStage{stage}, arbitrary); checkpoint != nil {
		t.Fatal("unrelated metric names must not satisfy the generation checkpoint")
	}
}

func TestEvaluationRetrievalCheckpointAcceptsEmptyAnswer(t *testing.T) {
	stage := &types.EvaluationStage{StageName: types.EvaluationStageGeneration, Status: types.EvaluationStageStatusSucceeded,
		OutputSnapshot: mustEvalJSON(evaluationGenerationOutput{})}
	var metrics []*types.EvaluationMetricValue
	for _, name := range evaluationDeterministicMetricNames {
		if !strings.HasPrefix(name, "bleu") && !strings.HasPrefix(name, "rouge") {
			metrics = append(metrics, &types.EvaluationMetricValue{MetricName: name, MetricVersion: evaluationMetricVersion})
		}
	}
	if checkpoint, _ := evaluationGenerationCheckpoint([]*types.EvaluationStage{stage}, metrics, true); checkpoint == nil {
		t.Fatal("a completed retrieval checkpoint must not repeat upstream calls")
	}
	if checkpoint, _ := evaluationGenerationCheckpoint([]*types.EvaluationStage{stage}, metrics[:len(metrics)-1], true); checkpoint != nil {
		t.Fatal("partial retrieval metrics must not make a checkpoint")
	}
	stage.OutputSnapshot = []byte("null")
	if checkpoint, _ := evaluationGenerationCheckpoint([]*types.EvaluationStage{stage}, metrics, true); checkpoint != nil {
		t.Fatal("missing retrieval output must not make a checkpoint")
	}
}

func TestEvaluationGateAbsoluteThresholdUsesAllCandidateSamples(t *testing.T) {
	minimum, regression := .7, .05
	decision := evaluateEvaluationPolicies([]evalops.MetricGate{{
		Metric: "mrr", Direction: evalops.HigherIsBetter,
		AbsoluteMin: &minimum, MaxRelativeRegression: &regression, MinSamples: 1,
	}}, map[string][]float64{
		"mrr": {.9, .1}, // all-candidate mean .5 must fail the absolute floor
	}, map[string][]float64{
		"mrr": {.9}, // paired-only mean would incorrectly pass
	}, map[string][]float64{
		"mrr": {.9},
	}, true, 2, 2026)
	if decision.Status != evalops.GateFail || len(decision.Metrics) != 1 {
		t.Fatalf("decision=%+v", decision)
	}
	if decision.Metrics[0].CandidateMean != .5 {
		t.Fatalf("absolute candidate mean=%v want .5", decision.Metrics[0].CandidateMean)
	}
}

func TestEvaluationGateMissingJudgeObservationIsInconclusive(t *testing.T) {
	minimum := .7
	decision := evaluateEvaluationPolicies([]evalops.MetricGate{{
		Metric: "faithfulness", Direction: evalops.HigherIsBetter, AbsoluteMin: &minimum,
	}}, map[string][]float64{"faithfulness": {.9}}, nil, nil, false, 2, 2026)
	if decision.Status != evalops.GateInconclusive || len(decision.Metrics) != 1 {
		t.Fatalf("decision=%+v", decision)
	}
}

func TestEvaluationGateIncompleteCasesCannotPass(t *testing.T) {
	gate := types.EvaluationGateResult{Status: types.EvaluationGateStatusPass}
	applyEvaluationCompletenessGate(&types.EvaluationRun{
		TotalCases: 10, CompletedCases: 9, FailedCases: 1,
	}, &gate)
	if gate.Status != types.EvaluationGateStatusInconclusive || len(gate.Rules) != 1 || gate.Rules[0].Metric != "case_completion" {
		t.Fatalf("gate=%+v", gate)
	}

	failing := types.EvaluationGateResult{Status: types.EvaluationGateStatusFail}
	applyEvaluationCompletenessGate(&types.EvaluationRun{TotalCases: 2, CompletedCases: 1, FailedCases: 1}, &failing)
	if failing.Status != types.EvaluationGateStatusFail {
		t.Fatalf("confirmed quality failure must dominate incompleteness: %+v", failing)
	}
}

func TestEvaluationGateMissingOrUnstableJudgeCannotPass(t *testing.T) {
	gate := types.EvaluationGateResult{Status: types.EvaluationGateStatusPass}
	applyEvaluationJudgeEvidenceGate(&types.EvaluationRun{CompletedCases: 3}, 2, &gate)
	if gate.Status != types.EvaluationGateStatusInconclusive || len(gate.Rules) != 1 || gate.Rules[0].Metric != "judge_evidence" {
		t.Fatalf("gate=%+v", gate)
	}
}
