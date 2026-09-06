package evalops

import (
	"math"
	"testing"
)

func TestGradedNDCGPreservesRankingAndGrades(t *testing.T) {
	qrels := map[string]float64{"a": 2, "b": 1}
	if GradedNDCG([]string{"a", "a", "b"}, qrels, 10) != 1 {
		t.Fatal("document deduplication failed")
	}
	if GradedNDCG([]string{"b", "a"}, qrels, 10) >= 1 {
		t.Fatal("grade order ignored")
	}
	if GradedNDCG([]string{"noise", "a", "b"}, qrels, 10) >= 1 {
		t.Fatal("nonrelevant rank removed")
	}
	want := (1 + 2/math.Log2(3)) / (2 + 1/math.Log2(3))
	if math.Abs(GradedNDCG([]string{"b", "a"}, qrels, 10)-want) > 1e-12 {
		t.Fatal("nDCG must use linear relevance gain")
	}
}
