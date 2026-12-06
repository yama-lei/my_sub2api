package iqbench

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"
)

// ReasoningSetVersion names the generator set; bump it when a generator or its
// grading changes, so scores from different versions are not compared.
const ReasoningSetVersion = "rs-v1"

// Partial-credit scorings used by the reasoning suite. Each reply earns a
// fraction in [0, 1] instead of right/wrong, so one request already gives a
// graded signal and efforts can be told apart.
const (
	// ScoringListPartial: Answer is "v1;v2;...". Credit is the share of
	// positions whose value matches.
	ScoringListPartial = "list_partial"
	// ScoringZebraCells: Answer is one "House k: v1, v2, ..." line per house.
	// Credit is the share of (house, attribute) cells filled correctly.
	ScoringZebraCells = "zebra_cells"
	// ScoringTour: Answer encodes the city coordinates and the optimal tour
	// length. Credit falls linearly from 1 at the optimum to 0 at
	// tourZeroCreditGap above it; an invalid tour gets 0.
	ScoringTour = "tour"
)

// ReasoningSet generates the reasoning tasks for one run. The tasks are modelled
// on procedurally generated benchmarks (ZebraLogic logic grids, Reasoning Gym
// style code tracing and arithmetic, small TSP instances): answers are computed
// here, prompts change with every seed so nothing can be memorized, and every
// task grants partial credit.
//
// The same seed gives the same prompts and answers.
func ReasoningSet(seed int64) Set {
	rng := rand.New(rand.NewSource(seed))
	return Set{
		Version: ReasoningSetVersion,
		Questions: []Question{
			zebraTask(rng, 5, 5),
			tourTask(rng, 12),
			codeTraceTask(rng),
			arithmeticLadderTask(rng),
		},
	}
}

// --- arithmetic ladder ------------------------------------------------------

// arithmeticLadderDigits are the operand lengths of the multiplications, from
// easy to hard; credit is the share computed exactly.
var arithmeticLadderDigits = []int{4, 6, 8, 10, 12, 15}

func arithmeticLadderTask(rng *rand.Rand) Question {
	var lines, answers []string
	for i, n := range arithmeticLadderDigits {
		a, b := randomDigits(rng, n), randomDigits(rng, n)
		lines = append(lines, fmt.Sprintf("%d. %s × %s", i+1, a, b))
		answers = append(answers, mulDecimal(a, b))
	}
	prompt := "Compute each product exactly. Do not round or use scientific notation.\n\n" +
		strings.Join(lines, "\n") +
		"\n\nEnd your response with a line of the form 'Final answer: <p1>; <p2>; ...' giving the products in order, separated by semicolons, digits only, without thousands separators."
	return Question{
		ID:       "rs_arith",
		Source:   "generated",
		Category: "arithmetic",
		Weight:   1,
		Turns:    []Turn{{Prompt: prompt, Answer: strings.Join(answers, ";"), Scoring: ScoringListPartial}},
	}
}

func randomDigits(rng *rand.Rand, n int) string {
	b := make([]byte, n)
	b[0] = byte('1' + rng.Intn(9))
	for i := 1; i < n; i++ {
		b[i] = byte('0' + rng.Intn(10))
	}
	return string(b)
}

// mulDecimal multiplies two non-negative decimal strings.
func mulDecimal(a, b string) string {
	out := make([]int, len(a)+len(b))
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			out[i+j+1] += int(a[i]-'0') * int(b[j]-'0')
		}
	}
	for k := len(out) - 1; k > 0; k-- {
		out[k-1] += out[k] / 10
		out[k] %= 10
	}
	var sb strings.Builder
	for _, d := range out {
		if sb.Len() == 0 && d == 0 {
			continue
		}
		sb.WriteByte(byte('0' + d))
	}
	if sb.Len() == 0 {
		return "0"
	}
	return sb.String()
}

// --- code tracing -----------------------------------------------------------

// codeTraceTask writes a short Python program with a loop, branches and
// modular updates, runs it here, and asks for everything it prints.
func codeTraceTask(rng *rand.Rand) Question {
	const mod = 97
	vars := []string{"a", "b", "c"}
	vals := map[string]int{"a": 2 + rng.Intn(40), "b": 2 + rng.Intn(40), "c": 2 + rng.Intn(40)}
	iters := 10 + rng.Intn(4)
	p := 2 + rng.Intn(2) // if i % p == 0
	printEvery := 3 + rng.Intn(2)

	type rule struct {
		text  string
		apply func(i int)
	}
	pick := func() rule {
		v := vars[rng.Intn(3)]
		w := vars[rng.Intn(3)]
		for w == v {
			w = vars[rng.Intn(3)]
		}
		k := 2 + rng.Intn(9)
		switch rng.Intn(4) {
		case 0:
			return rule{fmt.Sprintf("%s = (%s * %d + %s) %% %d", v, v, k, w, mod), func(int) { vals[v] = pyMod(vals[v]*k+vals[w], mod) }}
		case 1:
			return rule{fmt.Sprintf("%s = (%s + %s * i) %% %d", v, v, w, mod), func(i int) { vals[v] = pyMod(vals[v]+vals[w]*i, mod) }}
		case 2:
			return rule{fmt.Sprintf("%s = (%s - %s - %d) %% %d", v, w, v, k, mod), func(int) { vals[v] = pyMod(vals[w]-vals[v]-k, mod) }}
		default:
			return rule{fmt.Sprintf("%s = (%s * %s + %d) %% %d", v, v, v, k, mod), func(int) { vals[v] = pyMod(vals[v]*vals[v]+k, mod) }}
		}
	}
	r1, r2, r3 := pick(), pick(), pick()
	cx, cy := vars[rng.Intn(3)], vars[rng.Intn(3)]
	for cy == cx {
		cy = vars[rng.Intn(3)]
	}

	code := fmt.Sprintf(`a, b, c = %d, %d, %d
for i in range(1, %d):
    if i %% %d == 0:
        %s
    elif %s > %s:
        %s
    else:
        %s
    if i %% %d == 0:
        print(a, b, c)
print(a + b + c)`, vals["a"], vals["b"], vals["c"], iters+1, p, r1.text, cx, cy, r2.text, r3.text, printEvery)

	var printed []string
	for i := 1; i <= iters; i++ {
		switch {
		case i%p == 0:
			r1.apply(i)
		case vals[cx] > vals[cy]:
			r2.apply(i)
		default:
			r3.apply(i)
		}
		if i%printEvery == 0 {
			printed = append(printed, strconv.Itoa(vals["a"]), strconv.Itoa(vals["b"]), strconv.Itoa(vals["c"]))
		}
	}
	printed = append(printed, strconv.Itoa(vals["a"]+vals["b"]+vals["c"]))

	prompt := "What does this Python 3 program print? Trace it by hand.\n\n```python\n" + code + "\n```\n\n" +
		"End your response with a line of the form 'Final answer: <n1>; <n2>; ...' listing every printed number in the order printed, separated by semicolons."
	return Question{
		ID:       "rs_trace",
		Source:   "generated",
		Category: "code_trace",
		Weight:   1,
		Turns:    []Turn{{Prompt: prompt, Answer: strings.Join(printed, ";"), Scoring: ScoringListPartial}},
	}
}

// pyMod is Python's %, which is never negative for a positive modulus.
func pyMod(a, m int) int {
	r := a % m
	if r < 0 {
		r += m
	}
	return r
}
