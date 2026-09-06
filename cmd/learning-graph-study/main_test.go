package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func developmentDataset(t *testing.T) dataset {
	t.Helper()
	payload, err := os.ReadFile("../../benchmarks/learning-graph/study/development.json")
	require.NoError(t, err)
	var d dataset
	require.NoError(t, json.Unmarshal(payload, &d))
	return d
}
func TestStudyRejectsSyntheticAsEffectiveness(t *testing.T) {
	d := developmentDataset(t)
	require.Error(t, validate(d, false))
	require.NoError(t, validate(d, true))
}
func TestStudyRejectsFutureOutcomeLeakage(t *testing.T) {
	d := developmentDataset(t)
	for i := range d.Cases {
		if d.Cases[i].Kind == "mastery" {
			d.Cases[i].OutcomeAt = d.Cases[i].AsOf.Add(-time.Hour)
		}
	}
	require.Error(t, validate(d, true))
}
func TestStudyUsesEvidenceRatherThanSuppliedPrediction(t *testing.T) {
	d := developmentDataset(t)
	rows := evaluate(d)
	require.NotEmpty(t, rows)
	for _, r := range rows {
		if r.Kind == "mastery" && r.Method == "production" {
			require.NotNil(t, r.Metrics["brier"])
			require.GreaterOrEqual(t, r.Metrics["prediction"], 0.0)
			require.LessOrEqual(t, r.Metrics["prediction"], 1.0)
		}
	}
}
func TestStudyEmptyAcceptanceIsUndefinedPrecision(t *testing.T) {
	rows := []observation{{Kind: "mapping", Method: "production", Stratum: "reject", Metrics: map[string]float64{"accepted": 0, "correct_accepted": 0, "mappable": 1, "rejected": 1}}}
	s := summarize(rows)
	require.Nil(t, s["mapping/production"]["precision"])
	require.Equal(t, 0.0, s["mapping/production"]["recall"])
}
func TestStudyRankingPenalizesShortList(t *testing.T) {
	m := rankingMetrics([]string{"a"}, []string{"a", "b"})
	require.Equal(t, .2, m["precision_at_5"])
	require.Equal(t, .5, m["recall_at_5"])
	require.Less(t, m["ndcg_at_5"], 1.0)
}

func TestPublicStudyRequiresRealProvenanceAndAllowsPartialChains(t *testing.T) {
	d := developmentDataset(t)
	d.Status = "public_observed"
	d.Annotators = nil
	d.LabelOrigin = "Publisher actual answers"
	for _, c := range d.Cases {
		if c.Kind == "mastery" {
			d.Cases = []studyCase{c}
			break
		}
	}
	d.Cases[0].Adjudicated = false
	d.Cases[0].Reference = "KT1/u1.csv#q99"
	d.Cases[0].OutcomeItem = "q99"
	d.Cases[0].HistoryItems = []string{"q1"}
	require.NoError(t, validate(d, false))
	d.Cases[0].HistoryItems = append(d.Cases[0].HistoryItems, "q99")
	require.Error(t, validate(d, false), "future answer cannot enter history")
	d.Cases[0].HistoryItems = nil
	d.Cases[0].Reference = ""
	require.Error(t, validate(d, false))
}
