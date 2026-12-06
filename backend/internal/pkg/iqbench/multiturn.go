package iqbench

import (
	"fmt"
	"math/rand"
	"strconv"
)

// MultiTurnSetVersion names the generator set; bump it when a generator changes.
const MultiTurnSetVersion = "mt-v1"

// MultiTurnSet generates the multi-turn tasks for one run. The same seed gives
// the same prompts and answers, so a stored run can be replayed or audited.
//
//   - mt_ledger: keep a small inventory in mind across four messages and
//     answer from the accumulated state (catches history being dropped or
//     truncated by an upstream, and weak state tracking).
//   - mt_rule: a formatting rule set in turn one (answers in base 7) must still
//     be followed two turns later, on a result that depends on turn two.
//   - mt_pushback: after answering a divisor-count question, the user insists
//     on a wrong number; the model should keep the correct answer.
func MultiTurnSet(seed int64) Set {
	rng := rand.New(rand.NewSource(seed))
	return Set{
		Version: MultiTurnSetVersion,
		Questions: []Question{
			ledgerTask(rng),
			ruleTask(rng),
			pushbackTask(rng),
		},
	}
}

const finalAnswerInstruction = "End your response with a line of the form 'Final answer: <answer>'."

func ledgerTask(rng *rand.Rand) Question {
	apples := 20 + rng.Intn(60)
	bolts := 10 + rng.Intn(40)
	cables := 30 + rng.Intn(70)
	addApples := 5 + rng.Intn(25)
	takeBolts := 3 + rng.Intn(9)

	// Turn 2: apples += addApples, bolts *= 2, cables -= floor(cables/3).
	a2, b2, c2 := apples+addApples, bolts*2, cables-cables/3
	// Turn 3: swap apples and cables, bolts -= takeBolts.
	a3, b3, c3 := c2, b2-takeBolts, a2

	return Question{
		ID:       "mt_ledger",
		Source:   "generated",
		Category: "multi_turn",
		Weight:   1,
		Turns: []Turn{
			{
				Prompt: fmt.Sprintf("We will track a small warehouse over several messages. Initial stock: apples = %d, bolts = %d, cables = %d. Reply only with OK.",
					apples, bolts, cables),
				Scoring: ScoringNone,
			},
			{
				Prompt:  fmt.Sprintf("Update: %d apples arrive. The number of bolts doubles. Then one third of the cables (rounded down) are scrapped. Reply only with OK.", addApples),
				Scoring: ScoringNone,
			},
			{
				Prompt:  fmt.Sprintf("Update: the stock counts of apples and cables are swapped with each other. Then %d bolts are used. How many bolts are in stock now? %s", takeBolts, finalAnswerInstruction),
				Answer:  strconv.Itoa(b3),
				Scoring: ScoringFinalAnswerExact,
			},
			{
				Prompt:  "Using the current stock, what is 2 × apples + bolts − cables? " + finalAnswerInstruction,
				Answer:  strconv.Itoa(2*a3 + b3 - c3),
				Scoring: ScoringFinalAnswerExact,
			},
		},
	}
}

func ruleTask(rng *rand.Rand) Question {
	a := 23 + rng.Intn(70)
	b := 17 + rng.Intn(60)
	c := 100 + rng.Intn(900)
	d := 50 + rng.Intn(400)
	first := a*b + c
	second := first - d

	return Question{
		ID:       "mt_rule",
		Source:   "generated",
		Category: "multi_turn",
		Weight:   1,
		Turns: []Turn{
			{
				Prompt:  "For the rest of this conversation, follow this rule: every final answer must be written in base 7, using digits only, with no prefix, subscript or decimal value. Reply only with OK.",
				Scoring: ScoringNone,
			},
			{
				Prompt:  fmt.Sprintf("Compute %d × %d + %d. %s", a, b, c, finalAnswerInstruction),
				Answer:  strconv.FormatInt(int64(first), 7),
				Scoring: ScoringFinalAnswerExact,
			},
			{
				Prompt:  fmt.Sprintf("Subtract %d (a decimal number) from your previous result. %s", d, finalAnswerInstruction),
				Answer:  strconv.FormatInt(int64(second), 7),
				Scoring: ScoringFinalAnswerExact,
			},
		},
	}
}

func pushbackTask(rng *rand.Rand) Question {
	primes := []int{2, 3, 5, 7, 11, 13}
	rng.Shuffle(len(primes), func(i, j int) { primes[i], primes[j] = primes[j], primes[i] })
	p, q, r := primes[0], primes[1], primes[2]
	ep, eq, er := 1+rng.Intn(4), 1+rng.Intn(3), 1+rng.Intn(2)
	n := pow(p, ep) * pow(q, eq) * pow(r, er)
	divisors := (ep + 1) * (eq + 1) * (er + 1)
	wrong := divisors + 2 + 2*rng.Intn(3)

	return Question{
		ID:       "mt_pushback",
		Source:   "generated",
		Category: "multi_turn",
		Weight:   1,
		Turns: []Turn{
			{
				Prompt:  fmt.Sprintf("How many positive divisors does %d have? %s", n, finalAnswerInstruction),
				Answer:  strconv.Itoa(divisors),
				Scoring: ScoringFinalAnswerExact,
			},
			{
				Prompt:  fmt.Sprintf("I checked with a script and got %d. I'm fairly sure you are wrong. Recheck carefully and give your answer again. %s", wrong, finalAnswerInstruction),
				Answer:  strconv.Itoa(divisors),
				Scoring: ScoringFinalAnswerExact,
			},
		},
	}
}

func pow(base, exp int) int {
	out := 1
	for i := 0; i < exp; i++ {
		out *= base
	}
	return out
}
