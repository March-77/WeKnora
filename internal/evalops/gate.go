// Package evalops contains deterministic, infrastructure-independent helpers
// used by the evaluation service and the CLI acceptance workflow.
package evalops

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
)

// GateStatus is deliberately independent from the lifecycle status of a run.
type GateStatus string

const (
	GatePass         GateStatus = "pass"
	GateFail         GateStatus = "fail"
	GateInconclusive GateStatus = "inconclusive"
)

// Direction declares whether larger or smaller values are desirable.
type Direction string

const (
	HigherIsBetter Direction = "higher"
	LowerIsBetter  Direction = "lower"
)

// MetricGate describes the policy for one metric. AbsoluteMin and AbsoluteMax
// are evaluated even without a baseline. Relative and absolute regression
// limits are confidence-gated and therefore require paired observations.
type MetricGate struct {
	Metric                string    `json:"metric" yaml:"metric"`
	Direction             Direction `json:"direction" yaml:"direction"`
	AbsoluteMin           *float64  `json:"absolute_min,omitempty" yaml:"absolute_min,omitempty"`
	AbsoluteMax           *float64  `json:"absolute_max,omitempty" yaml:"absolute_max,omitempty"`
	MaxAbsoluteRegression *float64  `json:"max_absolute_regression,omitempty" yaml:"max_absolute_regression,omitempty"`
	MaxRelativeRegression *float64  `json:"max_relative_regression,omitempty" yaml:"max_relative_regression,omitempty"`
	MinSamples            int       `json:"min_samples,omitempty" yaml:"min_samples,omitempty"`
	Confidence            float64   `json:"confidence,omitempty" yaml:"confidence,omitempty"`
	BootstrapSamples      int       `json:"bootstrap_samples,omitempty" yaml:"bootstrap_samples,omitempty"`
}

// MetricGateResult is the auditable decision for one configured metric.
// Regression is positive when the candidate is worse than the baseline.
type MetricGateResult struct {
	Metric         string     `json:"metric"`
	Status         GateStatus `json:"status"`
	Reason         string     `json:"reason"`
	CandidateMean  float64    `json:"candidate_mean"`
	BaselineMean   *float64   `json:"baseline_mean,omitempty"`
	Regression     *float64   `json:"regression,omitempty"`
	RegressionLow  *float64   `json:"regression_ci_low,omitempty"`
	RegressionHigh *float64   `json:"regression_ci_high,omitempty"`
	SampleCount    int        `json:"sample_count"`
	Confidence     float64    `json:"confidence"`
}

// GateResult combines per-metric decisions. A confirmed failure dominates;
// otherwise any statistically undecidable metric makes the overall result
// inconclusive.
type GateResult struct {
	Status  GateStatus         `json:"status"`
	Metrics []MetricGateResult `json:"metrics"`
}

// EvaluateGate evaluates a deterministic set of metric policies. candidate
// and baseline values are keyed by metric and must be paired in case order.
// seed is persisted with the run so the bootstrap interval is reproducible.
func EvaluateGate(policies []MetricGate, candidate, baseline map[string][]float64, seed int64) GateResult {
	result := GateResult{Status: GatePass, Metrics: make([]MetricGateResult, 0, len(policies))}
	for i, policy := range policies {
		metricResult := EvaluateMetricGate(policy, candidate[policy.Metric], baseline[policy.Metric], seed+int64(i)*7919)
		result.Metrics = append(result.Metrics, metricResult)
		switch metricResult.Status {
		case GateFail:
			result.Status = GateFail
		case GateInconclusive:
			if result.Status != GateFail {
				result.Status = GateInconclusive
			}
		}
	}
	if len(policies) == 0 {
		result.Status = GateInconclusive
	}
	return result
}

// EvaluateMetricGate evaluates one metric gate.
func EvaluateMetricGate(policy MetricGate, candidate, baseline []float64, seed int64) MetricGateResult {
	confidence := policy.Confidence
	if confidence == 0 {
		confidence = 0.95
	}
	minimum := policy.MinSamples
	if minimum == 0 {
		minimum = 20
	}
	result := MetricGateResult{
		Metric:      policy.Metric,
		Status:      GatePass,
		SampleCount: len(candidate),
		Confidence:  confidence,
	}
	if policy.Direction != HigherIsBetter && policy.Direction != LowerIsBetter {
		result.Status = GateInconclusive
		result.Reason = "metric direction must be higher or lower"
		return result
	}
	if len(candidate) == 0 || !allFinite(candidate) {
		result.Status = GateInconclusive
		result.Reason = "candidate has no finite observations"
		return result
	}
	result.CandidateMean = mean(candidate)
	if policy.AbsoluteMin != nil && result.CandidateMean < *policy.AbsoluteMin {
		result.Status = GateFail
		result.Reason = fmt.Sprintf("candidate mean %.6g is below absolute minimum %.6g", result.CandidateMean, *policy.AbsoluteMin)
		return result
	}
	if policy.AbsoluteMax != nil && result.CandidateMean > *policy.AbsoluteMax {
		result.Status = GateFail
		result.Reason = fmt.Sprintf("candidate mean %.6g is above absolute maximum %.6g", result.CandidateMean, *policy.AbsoluteMax)
		return result
	}

	hasRegressionGate := policy.MaxAbsoluteRegression != nil || policy.MaxRelativeRegression != nil
	if !hasRegressionGate {
		result.Reason = "absolute thresholds satisfied"
		return result
	}
	if len(candidate) != len(baseline) || len(baseline) == 0 || !allFinite(baseline) {
		result.SampleCount = 0
		result.Status = GateInconclusive
		result.Reason = "paired baseline observations are unavailable"
		return result
	}
	baselineMean := mean(baseline)
	result.BaselineMean = &baselineMean
	if len(candidate) < minimum {
		result.Status = GateInconclusive
		result.Reason = fmt.Sprintf("%d paired samples are below the minimum %d", len(candidate), minimum)
		return result
	}
	if confidence <= 0 || confidence >= 1 {
		result.Status = GateInconclusive
		result.Reason = "confidence must be between 0 and 1"
		return result
	}

	differences := make([]float64, len(candidate))
	for i := range candidate {
		if policy.Direction == HigherIsBetter {
			differences[i] = baseline[i] - candidate[i]
		} else {
			differences[i] = candidate[i] - baseline[i]
		}
	}
	regression := mean(differences)
	iterations := policy.BootstrapSamples
	if iterations <= 0 {
		iterations = 4000
	}
	low, high := BootstrapMeanInterval(differences, confidence, seed, iterations)
	result.Regression = &regression
	result.RegressionLow = &low
	result.RegressionHigh = &high

	limits := make([]float64, 0, 2)
	labels := make([]string, 0, 2)
	if policy.MaxAbsoluteRegression != nil {
		limits = append(limits, *policy.MaxAbsoluteRegression)
		labels = append(labels, "absolute")
	}
	if policy.MaxRelativeRegression != nil {
		denominator := math.Abs(baselineMean)
		if denominator <= 1e-12 {
			result.Status = GateInconclusive
			result.Reason = "relative regression is undefined for a zero baseline mean"
			return result
		}
		limits = append(limits, *policy.MaxRelativeRegression*denominator)
		labels = append(labels, "relative")
	}

	// All configured limits must be satisfied. A CI entirely beyond any limit
	// is a confirmed failure; overlap with any limit is undecidable.
	for i, limit := range limits {
		if low > limit {
			result.Status = GateFail
			result.Reason = fmt.Sprintf("%.0f%% CI [%.6g, %.6g] confirms %s regression above %.6g", confidence*100, low, high, labels[i], limit)
			return result
		}
	}
	for i, limit := range limits {
		if high > limit {
			result.Status = GateInconclusive
			result.Reason = fmt.Sprintf("%.0f%% CI [%.6g, %.6g] overlaps the %s regression limit %.6g", confidence*100, low, high, labels[i], limit)
			return result
		}
	}
	result.Reason = fmt.Sprintf("%.0f%% CI [%.6g, %.6g] is within all regression limits", confidence*100, low, high)
	return result
}

func allFinite(values []float64) bool {
	for _, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return false
		}
	}
	return true
}

func mean(values []float64) float64 {
	var sum float64
	for _, value := range values {
		sum += value
	}
	return sum / float64(len(values))
}

// BootstrapMeanInterval returns a deterministic percentile interval for the
// sample mean. Callers persist the seed and iteration count as provenance.
func BootstrapMeanInterval(values []float64, confidence float64, seed int64, iterations int) (float64, float64) {
	if len(values) == 0 || iterations <= 0 || confidence <= 0 || confidence >= 1 {
		return math.NaN(), math.NaN()
	}
	if len(values) == 1 {
		return values[0], values[0]
	}
	rng := rand.New(rand.NewSource(seed)) // #nosec G404: reproducible statistical resampling, not cryptography.
	means := make([]float64, iterations)
	for iteration := range means {
		var sum float64
		for range values {
			sum += values[rng.Intn(len(values))]
		}
		means[iteration] = sum / float64(len(values))
	}
	sort.Float64s(means)
	alpha := (1 - confidence) / 2
	lowIndex := int(math.Floor(alpha * float64(iterations-1)))
	highIndex := int(math.Ceil((1 - alpha) * float64(iterations-1)))
	return means[lowIndex], means[highIndex]
}
