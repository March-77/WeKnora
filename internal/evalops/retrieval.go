package evalops

import (
	"math"
	"sort"
)

// GradedNDCG uses linear qrel gains, as in trec_eval's ndcg_cut.
// Duplicate retrieved document ids count once, as chunks map to source docs.
func GradedNDCG(retrieved []string, qrels map[string]float64, k int) float64 {
	if k <= 0 {
		return 0
	}
	ideal := []float64{}
	for _, grade := range qrels {
		if grade > 0 {
			ideal = append(ideal, grade)
		}
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(ideal)))
	dcg, idcg := 0.0, 0.0
	for i, grade := range ideal {
		if i >= k {
			break
		}
		idcg += grade / math.Log2(float64(i+2))
	}
	seen := map[string]bool{}
	rank := 0
	for _, id := range retrieved {
		if seen[id] {
			continue
		}
		seen[id] = true
		if rank >= k {
			break
		}
		if grade := qrels[id]; grade > 0 {
			dcg += grade / math.Log2(float64(rank+2))
		}
		rank++
	}
	if idcg == 0 {
		return 0
	}
	return dcg / idcg
}
