package learning

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCalculateMasteryStartsUnknownAtNeutralPrior(t *testing.T) {
	snapshot := CalculateMastery(nil, time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC))
	require.Equal(t, 1.0, snapshot.Alpha)
	require.Equal(t, 1.0, snapshot.Beta)
	require.Equal(t, 0.5, snapshot.Mastery)
	require.Equal(t, 0.0, snapshot.Confidence)
	require.Equal(t, StatusUnknown, snapshot.Status)
}

func TestCalculateMasteryUsesEvidenceStrengthAndConfidence(t *testing.T) {
	now := time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC)
	positive := make([]EvidencePoint, 5)
	for i := range positive {
		positive[i] = EvidencePoint{Direction: DirectionPositive, Weight: 1, OccurredAt: now, HalfLifeDays: 90}
	}
	mastered := CalculateMastery(positive, now)
	require.InDelta(t, 6, mastered.Alpha, 1e-9)
	require.InDelta(t, 1, mastered.Beta, 1e-9)
	require.Equal(t, StatusMastered, mastered.Status)

	negative := make([]EvidencePoint, 4)
	for i := range negative {
		negative[i] = EvidencePoint{Direction: DirectionNegative, Weight: 1, OccurredAt: now, HalfLifeDays: 90}
	}
	blindSpot := CalculateMastery(negative, now)
	require.Less(t, blindSpot.Mastery, 0.4)
	require.Greater(t, blindSpot.Confidence, 0.45)
	require.Equal(t, StatusBlindSpot, blindSpot.Status)
}

func TestSelfReportCannotAloneBecomeMastered(t *testing.T) {
	now := time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC)
	snapshot := CalculateMastery([]EvidencePoint{{
		Direction: DirectionPositive, Weight: 0.25, OccurredAt: now,
	}}, now)
	require.NotEqual(t, StatusMastered, snapshot.Status)
	require.Less(t, snapshot.Confidence, masteredConfidenceThreshold)
}

func TestPassiveEvidenceAggregateIsCappedBelowMastery(t *testing.T) {
	now := time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC)
	points := make([]EvidencePoint, 0, 730)
	for day := 0; day < 365; day++ {
		occurredAt := now.Add(-time.Duration(day) * 24 * time.Hour)
		points = append(points,
			EvidencePoint{EvidenceType: "document_view", Direction: DirectionPositive, Weight: 0.08, OccurredAt: occurredAt, HalfLifeDays: 14},
			EvidencePoint{EvidenceType: "recommendation_open", Direction: DirectionPositive, Weight: 0.05, OccurredAt: occurredAt, HalfLifeDays: 14},
		)
	}

	snapshot := CalculateMastery(points, now)
	require.InDelta(t, maxPassiveEvidenceMass, snapshot.EffectiveMass, 1e-12)
	require.NotEqual(t, StatusMastered, snapshot.Status)
	require.Less(t, snapshot.Confidence, masteredConfidenceThreshold)
}

func TestCalculateMasteryDecaysAndClampsFutureEvidence(t *testing.T) {
	now := time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC)
	recent := CalculateMastery([]EvidencePoint{{
		Direction: DirectionPositive, Weight: 1, OccurredAt: now, HalfLifeDays: 30,
	}}, now)
	old := CalculateMastery([]EvidencePoint{{
		Direction: DirectionPositive, Weight: 1, OccurredAt: now.AddDate(0, 0, -30), HalfLifeDays: 30,
	}}, now)
	future := CalculateMastery([]EvidencePoint{{
		Direction: DirectionPositive, Weight: 1, OccurredAt: now.AddDate(0, 0, 30), HalfLifeDays: 30,
	}}, now)
	require.Less(t, old.Alpha, recent.Alpha)
	require.InDelta(t, recent.Alpha, future.Alpha, 1e-9)
}

func TestCalculateMasteryIgnoresInvalidWeightsAndCapsExtremeRows(t *testing.T) {
	now := time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC)
	snapshot := CalculateMastery([]EvidencePoint{
		{Direction: DirectionPositive, Weight: math.NaN(), OccurredAt: now},
		{Direction: DirectionPositive, Weight: math.Inf(1), OccurredAt: now},
		{Direction: DirectionPositive, Weight: -1, OccurredAt: now},
		{Direction: DirectionPositive, Weight: 1e12, OccurredAt: now},
		{Direction: "sideways", Weight: 1, OccurredAt: now},
	}, now)
	require.InDelta(t, 3, snapshot.Alpha, 1e-9)
	require.InDelta(t, 1, snapshot.Beta, 1e-9)
	require.Equal(t, 1, snapshot.EvidenceCount)
}

func TestEvidenceOrderDoesNotChangePosterior(t *testing.T) {
	now := time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC)
	a := EvidencePoint{Direction: DirectionPositive, Weight: 0.7, OccurredAt: now.Add(-24 * time.Hour)}
	b := EvidencePoint{Direction: DirectionNegative, Weight: 0.4, OccurredAt: now.Add(-48 * time.Hour)}
	first := CalculateMastery([]EvidencePoint{a, b}, now)
	second := CalculateMastery([]EvidencePoint{b, a}, now)
	require.InDelta(t, first.Alpha, second.Alpha, 1e-12)
	require.InDelta(t, first.Beta, second.Beta, 1e-12)
}
