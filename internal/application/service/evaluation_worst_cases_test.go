package service

import (
	"fmt"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestEvaluationWorstCasesRetainsQualityWhenLatencyHasLargerUnits(t *testing.T) {
	var bc, cc []*types.EvaluationCase
	var bm, cm []*types.EvaluationMetricValue
	add := func(id, metric string, before, after float64, lower bool) {
		b, c := before, after
		comparator := types.EvaluationMetricHigherIsBetter
		if lower {
			comparator = types.EvaluationMetricLowerIsBetter
		}
		bm = append(bm, &types.EvaluationMetricValue{CaseID: "b" + id, MetricName: metric, Value: &b, Comparator: comparator})
		cm = append(cm, &types.EvaluationMetricValue{CaseID: "c" + id, MetricName: metric, Value: &c, Comparator: comparator})
	}
	for i := 0; i < 30; i++ {
		id := fmt.Sprintf("%02d", i)
		bc = append(bc, &types.EvaluationCase{ID: "b" + id, CaseKey: id})
		cc = append(cc, &types.EvaluationCase{ID: "c" + id, CaseKey: id})
		add(id, "total_latency_ms", 100, 1000+float64(i), true)
		add(id, "answer_f1", 1, float64(i)/100, false)
	}
	got := evaluationWorstCases(bm, bc, cm, cc)
	require.Len(t, got, 10)
	require.Equal(t, "answer_f1", got[0].MetricName)
	require.Equal(t, "00", got[0].CaseKey)
	require.Equal(t, "total_latency_ms", got[5].MetricName)
	require.Equal(t, "29", got[5].CaseKey)
}
