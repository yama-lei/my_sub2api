package iqbench

import (
	"strconv"
	"testing"
)

func TestSingleTurnSetLoads(t *testing.T) {
	set, err := SingleTurnSet()
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Questions) != 10 {
		t.Fatalf("want 10 questions, got %d", len(set.Questions))
	}
	for _, q := range set.Questions {
		if len(q.Turns) != 1 || !q.Turns[0].Graded() || q.Turns[0].Answer == "" || q.Weight < 1 {
			t.Fatalf("bad question %s: %+v", q.ID, q)
		}
	}
}

func TestNormalizeAnswer(t *testing.T) {
	cases := map[string]string{
		`\(\frac{e}{2}\)`: "e/2",
		`\boxed{1064}`:    "1064",
		"**9**":           "9",
		"$296,187$":       "296187",
		"38.":             "38",
		"`2405`":          "2405",
		`\text{Harada}`:   "harada",
		"Final answer: 5": "5",
		"+8":              "8",
	}
	for in, want := range cases {
		if got := NormalizeAnswer(in); got != want {
			t.Errorf("NormalizeAnswer(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFinalAnswer(t *testing.T) {
	reply := "Working...\nFinal answer: 4\nWait, recheck.\n**Final answer:** 5"
	got, ok := FinalAnswer(reply)
	if !ok || NormalizeAnswer(got) != "5" {
		t.Fatalf("got %q ok=%v", got, ok)
	}
	if _, ok := FinalAnswer("no answer here"); ok {
		t.Fatal("expected no final answer")
	}
}

func TestGridEqual(t *testing.T) {
	want := "535\n335\n535"
	if !GridEqual("```\n535\n335\n535\n```", want) {
		t.Fatal("fenced grid should match")
	}
	if !GridEqual("5 3 5\n3 3 5\n5 3 5", want) {
		t.Fatal("spaced grid should match")
	}
	if GridEqual("535\n335", want) {
		t.Fatal("short grid must not match")
	}
}

func TestScoreSkipsUnanswered(t *testing.T) {
	score, ok := Score([]QuestionResult{
		{Weight: 1, Graded: 1, Credit: 1, Answered: true},
		{Weight: 2, Graded: 1, Credit: 0, Answered: true},
		{Weight: 5, Graded: 1, Credit: 0, Answered: false},
	})
	if !ok || score < 33.3 || score > 33.4 {
		t.Fatalf("score = %v ok=%v", score, ok)
	}
	if _, ok := Score([]QuestionResult{{Weight: 1, Graded: 1}}); ok {
		t.Fatal("nothing answered must not score")
	}
}

func TestMultiTurnSetDeterministic(t *testing.T) {
	a, b := MultiTurnSet(42), MultiTurnSet(42)
	for i := range a.Questions {
		for j := range a.Questions[i].Turns {
			if a.Questions[i].Turns[j] != b.Questions[i].Turns[j] {
				t.Fatalf("seed must reproduce turn %s/%d", a.Questions[i].ID, j)
			}
		}
	}
	for _, q := range a.Questions {
		graded := 0
		for _, turn := range q.Turns {
			if turn.Graded() {
				graded++
				if turn.Answer == "" {
					t.Fatalf("%s graded turn without answer", q.ID)
				}
			}
		}
		if graded == 0 {
			t.Fatalf("%s has no graded turn", q.ID)
		}
	}
}

func TestRuleTaskAnswersInBase7(t *testing.T) {
	q := MultiTurnSet(7).Questions[1]
	for _, turn := range q.Turns[1:] {
		if _, err := strconv.ParseInt(turn.Answer, 7, 64); err != nil {
			t.Fatalf("answer %q is not base 7", turn.Answer)
		}
	}
}
