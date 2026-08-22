package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDatasetIterateUsesStableQuestionAndPassageOrder(t *testing.T) {
	d := &dataset{
		queries: map[int64]string{20: "question-20", 3: "question-3", 11: "question-11"},
		corpus:  map[int64]string{9: "passage-9", 2: "passage-2", 7: "passage-7"},
		answers: map[int64]string{30: "answer-3", 110: "answer-11", 200: "answer-20"},
		qrels:   map[int64][]int64{20: {9, 2}, 3: {7, 2}, 11: {9}},
		qas:     map[int64]int64{20: 200, 3: 30, 11: 110},
	}

	first := d.Iterate()
	second := d.Iterate()

	require.Equal(t, first, second)
	require.Len(t, first, 3)
	require.Equal(t, []int{3, 11, 20}, []int{first[0].QID, first[1].QID, first[2].QID})
	require.Equal(t, []int{2, 7}, first[0].PIDs)
	require.Equal(t, []string{"passage-2", "passage-7"}, first[0].Passages)
	require.Equal(t, []int{2, 9}, first[2].PIDs)
	require.Equal(t, []string{"passage-2", "passage-9"}, first[2].Passages)
}
