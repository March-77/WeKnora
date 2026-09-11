package evalops

import (
	"math"
	"testing"
)

func ptr(value float64) *float64 { return &value }

func TestMissingBaselineHasZeroActualPairs(t *testing.T) {
	result := EvaluateMetricGate(MetricGate{Metric: "recall", Direction: HigherIsBetter, MaxRelativeRegression: ptr(.05)}, []float64{1, 1}, nil, 2026)
	if result.Status != GateInconclusive || result.SampleCount != 0 { t.Fatal(result) }
}

func TestEvaluateMetricGateAbsoluteFailure(t *testing.T) {
	result := EvaluateMetricGate(MetricGate{
		Metric:      "answer.faithfulness",
		Direction:   HigherIsBetter,
		AbsoluteMin: ptr(0.8),
	}, []float64{0.7, 0.8, 0.75}, nil, 42)
	if result.Status != GateFail {
		t.Fatalf("status = %q, want fail", result.Status)
	}
}

func TestEvaluateMetricGateConfirmedRelativeRegression(t *testing.T) {
	baseline := make([]float64, 40)
	candidate := make([]float64, 40)
	for i := range baseline {
		baseline[i] = 0.9 + float64(i%3)*0.001
		candidate[i] = baseline[i] - 0.12
	}
	result := EvaluateMetricGate(MetricGate{
		Metric:                "retrieval.ndcg_10",
		Direction:             HigherIsBetter,
		MaxRelativeRegression: ptr(0.05),
		MinSamples:            20,
	}, candidate, baseline, 2026)
	if result.Status != GateFail {
		t.Fatalf("status = %q, want fail (%s)", result.Status, result.Reason)
	}
}

func TestEvaluateMetricGateSmallSampleIsInconclusive(t *testing.T) {
	result := EvaluateMetricGate(MetricGate{
		Metric:                "latency.total_ms",
		Direction:             LowerIsBetter,
		MaxRelativeRegression: ptr(0.1),
		MinSamples:            20,
	}, []float64{101, 99}, []float64{100, 100}, 1)
	if result.Status != GateInconclusive {
		t.Fatalf("status = %q, want inconclusive", result.Status)
	}
}

func TestEvaluateMetricGateDeterministic(t *testing.T) {
	policy := MetricGate{Metric: "mrr", Direction: HigherIsBetter, MaxAbsoluteRegression: ptr(0.1), MinSamples: 5}
	candidate := []float64{0.8, 0.9, 0.7, 0.85, 0.82, 0.81}
	baseline := []float64{0.82, 0.91, 0.74, 0.84, 0.83, 0.82}
	a := EvaluateMetricGate(policy, candidate, baseline, 99)
	b := EvaluateMetricGate(policy, candidate, baseline, 99)
	if a.RegressionLow == nil || b.RegressionLow == nil || *a.RegressionLow != *b.RegressionLow || *a.RegressionHigh != *b.RegressionHigh {
		t.Fatalf("bootstrap output is not deterministic: %#v %#v", a, b)
	}
}

func TestEvaluateMetricGateRejectsNonFinite(t *testing.T) {
	result := EvaluateMetricGate(MetricGate{Metric: "x", Direction: HigherIsBetter}, []float64{math.NaN()}, nil, 1)
	if result.Status != GateInconclusive {
		t.Fatalf("status = %q, want inconclusive", result.Status)
	}
}

func TestEvaluateGateFailureDominatesInconclusive(t *testing.T) {
	result := EvaluateGate([]MetricGate{
		{Metric: "small", Direction: HigherIsBetter, MaxAbsoluteRegression: ptr(0.1), MinSamples: 20},
		{Metric: "bad", Direction: HigherIsBetter, AbsoluteMin: ptr(0.9)},
	}, map[string][]float64{"small": {1}, "bad": {0.2}}, map[string][]float64{"small": {1}}, 10)
	if result.Status != GateFail {
		t.Fatalf("status = %q, want fail", result.Status)
	}
}
