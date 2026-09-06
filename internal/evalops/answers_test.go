package evalops

import "testing"

func TestAnswerScoresLanguageAndAliases(t *testing.T) {
	for _, tt := range []struct {
		prediction string
		answers    []string
		language   string
		em, f1     float64
	}{
		{"The North Pole!", []string{"north pole", "arctic"}, "en", 1, 1},
		{"北京大学", []string{"北京"}, "zh", 0, 2.0 / 3},
		{"yes indeed", []string{"yes"}, "en", 0, 0},
	} {
		em, f1 := AnswerScores(tt.prediction, tt.answers, tt.language)
		if em != tt.em || f1 != tt.f1 {
			t.Fatalf("%s: got %v %v", tt.prediction, em, f1)
		}
	}
}

func TestRGBRequiresEveryAnswerGroup(t *testing.T) {
	groups := []any{[]any{"January 3", "Jan 3"}, "January 12"}
	if RGBAnswerCorrect("Jan 3", groups, "en") != 0 {
		t.Fatal("partial multi-hop answer accepted")
	}
	if RGBAnswerCorrect("Jan 3 and January 12", groups, "en") != 1 {
		t.Fatal("aliases rejected")
	}
}
