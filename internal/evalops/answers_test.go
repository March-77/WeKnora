package evalops

import "testing"

func TestAnswerBodyAndNumericV2(t *testing.T) {
	for _, tt := range []struct {
		answer, gold string
		score        float64
	}{
		{`12.3%`, "2.3%", 0}, {`2.3%`, "2.3%", 1}, {`-2.3%`, "2.3%", 0},
		{`2.30%`, "2.3%", 0}, {`110`, "10", 0}, {`10%`, "10", 1}, {`5.7%`, "5.7", 1},
		{`1,010`, "10", 0}, {`64<kb id="10"/>`, "10", 0},
		{`10<kb id="64"/>`, "10", 1}, {`答案为10。`, "10", 1},
		{`<kb id="x>10"/>64`, "10", 0},
	} {
		if got := RGBAnswerCorrectV2(tt.answer, []any{tt.gold}, "zh"); got != tt.score {
			t.Errorf("%q against %q: got %v want %v", tt.answer, tt.gold, got, tt.score)
		}
	}
	if RGBAnswerCorrect(`12.3%`, []any{"2.3%"}, "zh") != 1 {
		t.Fatal("v1 changed")
	}
	if got := AnswerBody(`北京<kb id="10"/><kb id='x'>大学</kb>`); got != "北京大学" {
		t.Fatal(got)
	}
	if em, f1 := AnswerScores(AnswerBody(`北京<kb id="10"/>`), []string{"北京"}, "zh"); em != 1 || f1 != 1 {
		t.Fatal(em, f1)
	}
	if em, _ := AnswerScores(AnswerBody(`答案是北京<kb id="10"/>`), []string{"北京"}, "zh"); em != 0 {
		t.Fatal("explanation silently extracted")
	}
	groups := []any{[]any{"Jan 3", "January 3"}, "January 12"}
	if RGBAnswerCorrectV2("Jan 3", groups, "en") != 0 || RGBAnswerCorrectV2("Jan 3 and January 12", groups, "en") != 1 {
		t.Fatal("AND-of-OR changed")
	}
}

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
