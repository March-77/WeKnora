package learning

import "math"

// CalibrationCase compares one predicted mastery probability with a held-out
// binary outcome. Synthetic fixtures validate this implementation; only real
// held-out checks may be presented as product-effect evidence.
type CalibrationCase struct {
	Prediction float64 `json:"prediction"`
	Outcome    float64 `json:"outcome"`
}

type CalibrationBin struct {
	LowerBound       float64 `json:"lower_bound"`
	UpperBound       float64 `json:"upper_bound"`
	Count            int     `json:"count"`
	MeanPrediction   float64 `json:"mean_prediction"`
	ObservedAccuracy float64 `json:"observed_accuracy"`
}

type CalibrationMetrics struct {
	Count      int              `json:"count"`
	BrierScore float64          `json:"brier_score"`
	ECE        float64          `json:"ece"`
	Bins       []CalibrationBin `json:"bins"`
}

// CalculateCalibration computes Brier score and equal-width Expected
// Calibration Error. Invalid cases are skipped and prediction/outcome values
// are clamped into [0,1] to keep imported benchmark files numerically safe.
func CalculateCalibration(cases []CalibrationCase, binCount int) CalibrationMetrics {
	if binCount <= 0 || binCount > 100 {
		binCount = 10
	}
	type accumulator struct {
		count      int
		prediction float64
		outcome    float64
	}
	acc := make([]accumulator, binCount)
	metrics := CalibrationMetrics{Bins: make([]CalibrationBin, binCount)}
	brierSum := 0.0
	for _, item := range cases {
		if !finite(item.Prediction) || !finite(item.Outcome) {
			continue
		}
		prediction := clamp01(item.Prediction)
		outcome := clamp01(item.Outcome)
		index := int(math.Floor(prediction * float64(binCount)))
		if index >= binCount {
			index = binCount - 1
		}
		acc[index].count++
		acc[index].prediction += prediction
		acc[index].outcome += outcome
		delta := prediction - outcome
		brierSum += delta * delta
		metrics.Count++
	}
	if metrics.Count == 0 {
		return metrics
	}
	metrics.BrierScore = brierSum / float64(metrics.Count)
	for i := range acc {
		bin := CalibrationBin{
			LowerBound: float64(i) / float64(binCount),
			UpperBound: float64(i+1) / float64(binCount),
			Count:      acc[i].count,
		}
		if acc[i].count > 0 {
			bin.MeanPrediction = acc[i].prediction / float64(acc[i].count)
			bin.ObservedAccuracy = acc[i].outcome / float64(acc[i].count)
			metrics.ECE += float64(acc[i].count) / float64(metrics.Count) *
				math.Abs(bin.MeanPrediction-bin.ObservedAccuracy)
		}
		metrics.Bins[i] = bin
	}
	return metrics
}

type MappingEvaluationCase struct {
	Mappable bool `json:"mappable"`
	Accepted bool `json:"accepted"`
	Correct  bool `json:"correct"`
}

type MappingMetrics struct {
	Count                       int     `json:"count"`
	Accepted                    int     `json:"accepted"`
	Correct                     int     `json:"correct"`
	Mappable                    int     `json:"mappable"`
	Rejected                    int     `json:"rejected"`
	Precision                   float64 `json:"precision"`
	Recall                      float64 `json:"recall"`
	RejectionRate               float64 `json:"rejection_rate"`
	UnmappableRejectionAccuracy float64 `json:"unmappable_rejection_accuracy"`
}

// CalculateMappingMetrics reports precision and recall together so an
// implementation cannot reach a high precision score by rejecting everything.
func CalculateMappingMetrics(cases []MappingEvaluationCase) MappingMetrics {
	metrics := MappingMetrics{Count: len(cases)}
	unmappable := 0
	correctUnmappableRejections := 0
	for _, item := range cases {
		if item.Mappable {
			metrics.Mappable++
		} else {
			unmappable++
		}
		if item.Accepted {
			metrics.Accepted++
			if item.Correct {
				metrics.Correct++
			}
		} else {
			metrics.Rejected++
			if !item.Mappable {
				correctUnmappableRejections++
			}
		}
	}
	if metrics.Accepted > 0 {
		metrics.Precision = float64(metrics.Correct) / float64(metrics.Accepted)
	}
	if metrics.Mappable > 0 {
		metrics.Recall = float64(metrics.Correct) / float64(metrics.Mappable)
	}
	if metrics.Count > 0 {
		metrics.RejectionRate = float64(metrics.Rejected) / float64(metrics.Count)
	}
	if unmappable > 0 {
		metrics.UnmappableRejectionAccuracy = float64(correctUnmappableRejections) / float64(unmappable)
	}
	return metrics
}
