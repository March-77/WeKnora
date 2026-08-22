package learning

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCalculateCalibrationPerfectPredictions(t *testing.T) {
	metrics := CalculateCalibration([]CalibrationCase{
		{Prediction: 0, Outcome: 0},
		{Prediction: 1, Outcome: 1},
	}, 10)
	require.Equal(t, 2, metrics.Count)
	require.Zero(t, metrics.BrierScore)
	require.Zero(t, metrics.ECE)
	require.Equal(t, 1, metrics.Bins[9].Count, "p=1 belongs in the final bin")
}

func TestCalculateCalibrationKnownBrierAndECE(t *testing.T) {
	metrics := CalculateCalibration([]CalibrationCase{
		{Prediction: 0.25, Outcome: 0},
		{Prediction: 0.75, Outcome: 1},
	}, 2)
	require.InDelta(t, 0.0625, metrics.BrierScore, 1e-12)
	require.InDelta(t, 0.25, metrics.ECE, 1e-12)
}

func TestCalculateMappingMetricsReportsRecallAndRejection(t *testing.T) {
	metrics := CalculateMappingMetrics([]MappingEvaluationCase{
		{Mappable: true, Accepted: true, Correct: true},
		{Mappable: true, Accepted: false},
		{Mappable: false, Accepted: false},
		{Mappable: false, Accepted: true, Correct: false},
	})
	require.InDelta(t, 0.5, metrics.Precision, 1e-12)
	require.InDelta(t, 0.5, metrics.Recall, 1e-12)
	require.InDelta(t, 0.5, metrics.RejectionRate, 1e-12)
	require.InDelta(t, 0.5, metrics.UnmappableRejectionAccuracy, 1e-12)
}
