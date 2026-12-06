// Package iqbench holds the account "IQ" question set and its grading.
//
// A question is one or more conversation turns. Each turn sends a user prompt;
// the model's reply is appended to the conversation before the next turn. A
// turn with a scoring rule is graded; a question's score is the fraction of
// its graded turns that are correct.
//
// Two suites are served:
//   - SuiteSingle: fixed single-turn questions (ARC-AGI-2, HLE, SmallMath)
//     chosen by measured pass rates on GPT relay pools, embedded from JSON;
//   - SuiteMultiTurn: multi-turn tasks generated from a seed (state tracking,
//     instruction persistence, resisting a wrong user claim), so the answers
//     cannot be memorized or cached upstream;
//   - SuiteReasoning: generated single-turn tasks with partial credit (logic
//     grid, shortest tour, code tracing, long multiplication), meant to
//     separate reasoning efforts rather than only catch a weaker model.
package iqbench

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

const (
	SuiteSingle    = "single"
	SuiteMultiTurn = "multi_turn"
	SuiteReasoning = "reasoning"

	ScoringGridExact        = "grid_exact"
	ScoringFinalAnswerExact = "final_answer_exact"
	// ScoringNone marks a setup turn: it is sent and its reply kept as
	// context, but it is not graded.
	ScoringNone = "none"
)

// Turn is one user message and how to grade the reply to it.
type Turn struct {
	Prompt  string `json:"prompt"`
	Answer  string `json:"answer,omitempty"`
	Scoring string `json:"scoring"`
}

// Graded reports whether the turn's reply is scored.
func (t Turn) Graded() bool { return t.Scoring != "" && t.Scoring != ScoringNone }

// Question is a single- or multi-turn task.
type Question struct {
	ID       string  `json:"id"`
	Source   string  `json:"source"`
	Category string  `json:"category"`
	Level    *int    `json:"level,omitempty"`
	Weight   float64 `json:"weight"`
	// BaselinePassRate is the measured pass rate on healthy pools (single suite).
	BaselinePassRate float64 `json:"baseline_pass_rate,omitempty"`
	Turns            []Turn  `json:"turns"`
}

// Set is a versioned list of questions.
type Set struct {
	Version   string     `json:"version"`
	Note      string     `json:"note,omitempty"`
	Questions []Question `json:"questions"`
}

//go:embed questions_v1.json
var questionsV1JSON []byte

var (
	singleOnce sync.Once
	singleSet  Set
	singleErr  error
)

// SingleTurnSet returns the embedded single-turn question set.
func SingleTurnSet() (Set, error) {
	singleOnce.Do(func() {
		singleErr = json.Unmarshal(questionsV1JSON, &singleSet)
		if singleErr == nil && len(singleSet.Questions) == 0 {
			singleErr = fmt.Errorf("iqbench: embedded question set is empty")
		}
	})
	return singleSet, singleErr
}

// GradeTurn grades one reply against a turn. The extracted answer is returned
// for display even when it is wrong.
func GradeTurn(t Turn, reply string) (correct bool, extracted string) {
	switch t.Scoring {
	case ScoringGridExact:
		return GridEqual(reply, t.Answer), lastGridText(reply)
	case ScoringFinalAnswerExact:
		fa, ok := FinalAnswer(reply)
		if !ok {
			return false, ""
		}
		return NormalizeAnswer(fa) == NormalizeAnswer(t.Answer), fa
	case ScoringListPartial, ScoringZebraCells, ScoringTour:
		credit, extracted := GradeTurnCredit(t, reply)
		return credit >= 1, extracted
	default:
		return false, ""
	}
}

// GradeTurnCredit grades one reply with partial credit in [0, 1]. Right/wrong
// scorings give 0 or 1.
func GradeTurnCredit(t Turn, reply string) (credit float64, extracted string) {
	switch t.Scoring {
	case ScoringListPartial:
		return gradeListPartial(t.Answer, reply)
	case ScoringZebraCells:
		return gradeZebraCells(t.Answer, reply)
	case ScoringTour:
		return gradeTour(t.Answer, reply)
	default:
		ok, extracted := GradeTurn(t, reply)
		if ok {
			return 1, extracted
		}
		return 0, extracted
	}
}

// QuestionResult is the graded outcome of one question.
type QuestionResult struct {
	ID     string
	Weight float64
	Graded int
	// Credit sums the per-turn credit in [0, 1]: 1 per correct turn for
	// right/wrong scorings, a fraction for partial-credit scorings.
	Credit   float64
	Answered bool // at least one graded turn produced a reply
}

// Fraction is the average credit over graded turns.
func (r QuestionResult) Fraction() float64 {
	if r.Graded == 0 {
		return 0
	}
	return r.Credit / float64(r.Graded)
}

// Score returns the weighted 0-100 score over questions that were answered.
// Questions whose every request failed are excluded, so an upstream outage
// does not read as low intelligence; ok is false when nothing was answered.
func Score(results []QuestionResult) (score float64, ok bool) {
	var num, den float64
	for _, r := range results {
		if !r.Answered || r.Graded == 0 {
			continue
		}
		w := r.Weight
		if w <= 0 {
			w = 1
		}
		num += w * r.Fraction()
		den += w
	}
	if den == 0 {
		return 0, false
	}
	return 100 * num / den, true
}
