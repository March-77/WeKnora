// Package learning implements the evidence-backed Learning Graph.
package learning

import (
	"math"
	"time"
)

const (
	// AlgorithmVersion is persisted with every derived state and recommendation.
	// Changing thresholds, decay, or ranking semantics requires a new version so
	// stored explanations never silently change meaning.
	AlgorithmVersion = "learning-graph/v2"

	StatusUnknown   = "unknown"
	StatusLearning  = "learning"
	StatusMastered  = "mastered"
	StatusBlindSpot = "blind_spot"

	DirectionPositive = "positive"
	DirectionNegative = "negative"

	defaultEvidenceHalfLifeDays  = 90.0
	confidenceScale              = 4.0
	masteredMasteryThreshold     = 0.75
	masteredConfidenceThreshold  = 0.45
	blindSpotMasteryThreshold    = 0.40
	blindSpotConfidenceThreshold = 0.45
	unknownEvidenceMassThreshold = 0.15
	maxSingleEvidenceWeight      = 2.0
	// Passive interaction only proves exposure. Capping the aggregate
	// contribution prevents repeated opens/views from ever becoming a proxy
	// for demonstrated mastery, even when both event types are emitted daily.
	maxPassiveEvidenceMass = 0.30
)

// EvidencePoint is the minimal, storage-independent input to the Beta model.
// Weight is intentionally bounded here even though API and repository layers
// also validate it: historical or imported rows must not be able to dominate a
// profile forever merely because they pre-date newer validation rules.
type EvidencePoint struct {
	EvidenceType string
	Direction    string
	Weight       float64
	OccurredAt   time.Time
	HalfLifeDays float64
}

// MasterySnapshot is the fully explainable result of folding evidence into a
// Beta posterior. Alpha and Beta retain the prior of one each.
type MasterySnapshot struct {
	Alpha         float64
	Beta          float64
	Mastery       float64
	Confidence    float64
	EffectiveMass float64
	EvidenceCount int
	Status        string
}

// CalculateMastery deterministically folds evidence at evaluationTime.
//
// Future timestamps are treated as occurring now rather than receiving a
// multiplier above one. Invalid, non-positive, NaN, and infinite weights are
// ignored. These guards keep imported data numerically stable without turning
// a malformed row into a positive or negative assertion.
func CalculateMastery(points []EvidencePoint, evaluationTime time.Time) MasterySnapshot {
	if evaluationTime.IsZero() {
		evaluationTime = time.Now().UTC()
	}

	alphaMass := 0.0
	betaMass := 0.0
	passivePositiveMass := 0.0
	passiveNegativeMass := 0.0
	count := 0
	for _, point := range points {
		weight := boundedEvidenceWeight(point.Weight)
		if weight == 0 {
			continue
		}
		halfLife := point.HalfLifeDays
		if !finite(halfLife) || halfLife <= 0 {
			halfLife = defaultEvidenceHalfLifeDays
		}
		occurredAt := point.OccurredAt
		if occurredAt.IsZero() || occurredAt.After(evaluationTime) {
			occurredAt = evaluationTime
		}
		ageDays := evaluationTime.Sub(occurredAt).Hours() / 24
		decayed := weight * math.Exp(-math.Ln2*ageDays/halfLife)
		if !finite(decayed) || decayed <= 0 {
			continue
		}
		passive := isPassiveEvidenceType(point.EvidenceType)
		switch point.Direction {
		case DirectionPositive:
			if passive {
				passivePositiveMass += decayed
			} else {
				alphaMass += decayed
			}
		case DirectionNegative:
			if passive {
				passiveNegativeMass += decayed
			} else {
				betaMass += decayed
			}
		default:
			continue
		}
		count++
	}
	alphaMass += math.Min(passivePositiveMass, maxPassiveEvidenceMass)
	betaMass += math.Min(passiveNegativeMass, maxPassiveEvidenceMass)
	alpha := 1 + alphaMass
	beta := 1 + betaMass
	effectiveMass := alphaMass + betaMass

	mastery := alpha / (alpha + beta)
	confidence := 1 - math.Exp(-effectiveMass/confidenceScale)
	status := classifyMastery(mastery, confidence, effectiveMass)
	return MasterySnapshot{
		Alpha:         alpha,
		Beta:          beta,
		Mastery:       mastery,
		Confidence:    confidence,
		EffectiveMass: effectiveMass,
		EvidenceCount: count,
		Status:        status,
	}
}

func isPassiveEvidenceType(evidenceType string) bool {
	switch evidenceType {
	case "document_view", "recommendation_open", "source_used", "self_assessment", "memory_association", "explanation":
		return true
	default:
		return false
	}
}

func classifyMastery(mastery, confidence, effectiveMass float64) string {
	if effectiveMass < unknownEvidenceMassThreshold {
		return StatusUnknown
	}
	if mastery >= masteredMasteryThreshold && confidence >= masteredConfidenceThreshold {
		return StatusMastered
	}
	if mastery < blindSpotMasteryThreshold && confidence >= blindSpotConfidenceThreshold {
		return StatusBlindSpot
	}
	return StatusLearning
}

func boundedEvidenceWeight(weight float64) float64 {
	if !finite(weight) || weight <= 0 {
		return 0
	}
	if weight > maxSingleEvidenceWeight {
		return maxSingleEvidenceWeight
	}
	return weight
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
