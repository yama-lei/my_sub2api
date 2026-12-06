package iqbench

import (
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"os"
	"strings"
	"testing"
)

func TestReasoningSetDeterministic(t *testing.T) {
	a, b := ReasoningSet(42), ReasoningSet(42)
	if len(a.Questions) != 4 {
		t.Fatalf("want 4 questions, got %d", len(a.Questions))
	}
	for i := range a.Questions {
		if a.Questions[i].Turns[0].Prompt != b.Questions[i].Turns[0].Prompt || a.Questions[i].Turns[0].Answer != b.Questions[i].Turns[0].Answer {
			t.Fatalf("question %d differs for the same seed", i)
		}
	}
	if ReasoningSet(43).Questions[0].Turns[0].Prompt == a.Questions[0].Turns[0].Prompt {
		t.Fatal("different seeds gave the same zebra puzzle")
	}
}

// The expected answer, written as a reply, must earn full credit.
func TestReasoningAnswersGradeAsCorrect(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		for _, q := range ReasoningSet(seed).Questions {
			turn := q.Turns[0]
			var reply string
			switch turn.Scoring {
			case ScoringListPartial:
				reply = "work...\nFinal answer: " + strings.ReplaceAll(turn.Answer, ";", "; ")
			case ScoringZebraCells:
				reply = "Reasoning...\n\nFinal answer:\n" + turn.Answer
			case ScoringTour:
				reply = "Final answer: " + optimalRouteForTest(t, turn.Answer)
			}
			if credit, extracted := GradeTurnCredit(turn, reply); math.Abs(credit-1) > 1e-9 {
				t.Fatalf("seed %d %s: credit %.3f (%s)", seed, q.ID, credit, extracted)
			}
		}
	}
}

func TestZebraPuzzleHasUniqueSolution(t *testing.T) {
	for seed := int64(1); seed <= 10; seed++ {
		p := newZebraPuzzle(rand.New(rand.NewSource(seed)), 5, 5)
		if n := countSolutions(5, permutations(5), p.clues, 3); n != 1 {
			t.Fatalf("seed %d: %d solutions", seed, n)
		}
		for i, c := range p.clues {
			if !c.holds(p.solution) {
				t.Fatalf("seed %d: clue %d is false for the solution", seed, i)
			}
		}
	}
}

func TestGradeZebraCellsPartial(t *testing.T) {
	answer := "House 1: alice, red\nHouse 2: bob, blue"
	reply := "Final answer:\nHouse 1: Alice, blue\n**House 2:** bob, red"
	if credit, _ := gradeZebraCells(answer, reply); credit != 0.5 {
		t.Fatalf("want 0.5, got %v", credit)
	}
	// Column order does not matter; a line naming two colors gets no credit for color.
	reply = "Final answer:\nHouse 1: red, alice\nHouse 2: bob, blue, red"
	if credit, _ := gradeZebraCells(answer, reply); credit != 0.75 {
		t.Fatalf("want 0.75, got %v", credit)
	}
}

func TestGradeListPartial(t *testing.T) {
	cases := []struct {
		reply string
		want  float64
	}{
		{"Final answer: 12; 3,456; -7", 1},
		{"Final answer: 12; 3456; 7", 2.0 / 3},
		{"Final answer:\n\n1) 12; 2) 3456; 3) -7", 1},
		{"Final answer: 12, 3456, -7", 1},
		{"no marker 12; 3456; -7", 0},
	}
	for _, c := range cases {
		if got, _ := gradeListPartial("12;3456;-7", c.reply); math.Abs(got-c.want) > 1e-9 {
			t.Fatalf("%q: want %v, got %v", c.reply, c.want, got)
		}
	}
}

func TestGradeTourCredit(t *testing.T) {
	// Unit square: optimum 4 via A,B,C,D; the crossing route A,C,B,D is 2+2√2.
	answer := "opt=4.000|A:0,0|B:0,1|C:1,1|D:1,0"
	if c, _ := gradeTour(answer, "Final answer: A, B, C, D, A"); c != 1 {
		t.Fatalf("optimal route: %v", c)
	}
	gap := (2+2*math.Sqrt2)/4 - 1
	want := math.Max(0, 1-gap/tourZeroCreditGap)
	if c, _ := gradeTour(answer, "Final answer: A -> C -> B -> D"); math.Abs(c-want) > 1e-9 {
		t.Fatalf("crossing route: want %v, got %v", want, c)
	}
	for _, bad := range []string{"Final answer: A, B, C", "Final answer: B, A, C, D", "Final answer: A, B, B, D", "A, B, C, D"} {
		if c, _ := gradeTour(answer, bad); c != 0 {
			t.Fatalf("%q should get 0, got %v", bad, c)
		}
	}
}

func TestOptimalTourMatchesBruteForce(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for trial := 0; trial < 5; trial++ {
		cities := make([]city, 7)
		for i := range cities {
			cities[i] = city{cityLabel(i), rng.Intn(100), rng.Intn(100)}
		}
		best := math.Inf(1)
		for _, perm := range permutations(6) {
			route := append([]int{0}, perm...)
			for i := range route[1:] {
				route[i+1]++
			}
			d := 0.0
			for i := range route {
				d += tourDist(cities[route[i]], cities[route[(i+1)%len(route)]])
			}
			best = math.Min(best, d)
		}
		if got := optimalTourLength(cities); math.Abs(got-best) > 1e-6 {
			t.Fatalf("held-karp %v, brute force %v", got, best)
		}
	}
}

func TestMulDecimal(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	for i := 0; i < 200; i++ {
		a, b := randomDigits(rng, 1+rng.Intn(20)), randomDigits(rng, 1+rng.Intn(20))
		x, _ := new(big.Int).SetString(a, 10)
		y, _ := new(big.Int).SetString(b, 10)
		if got, want := mulDecimal(a, b), new(big.Int).Mul(x, y).String(); got != want {
			t.Fatalf("%s×%s: got %s want %s", a, b, got, want)
		}
	}
}

// optimalRouteForTest finds an optimal route by brute force over the cities in
// a tour answer; it is slow but only used to build a full-credit reply.
func optimalRouteForTest(t *testing.T, answer string) string {
	t.Helper()
	opt, cities, labels, ok := parseTourAnswer(answer)
	if !ok {
		t.Fatalf("bad tour answer %q", answer)
	}
	// Greedy + 2-opt until no improvement, then check it reaches the optimum.
	route := append([]string(nil), labels...)
	length := func(r []string) float64 {
		d := 0.0
		for i := range r {
			d += tourDist(cities[r[i]], cities[r[(i+1)%len(r)]])
		}
		return d
	}
	for start := 0; start < 200; start++ {
		r := append([]string{labels[0]}, shuffled(labels[1:], int64(start))...)
		for improved := true; improved; {
			improved = false
			for i := 1; i < len(r)-1; i++ {
				for j := i + 1; j < len(r); j++ {
					c := append([]string(nil), r...)
					for a, b := i, j; a < b; a, b = a+1, b-1 {
						c[a], c[b] = c[b], c[a]
					}
					if length(c) < length(r)-1e-9 {
						r, improved = c, true
					}
				}
			}
		}
		if length(r) < length(route) {
			route = r
		}
		if math.Abs(length(route)-opt) < 1e-3 {
			return strings.Join(route, ", ")
		}
	}
	t.Fatalf("2-opt did not reach the optimum %.3f (best %.3f)", opt, length(route))
	return ""
}

func shuffled(in []string, seed int64) []string {
	out := append([]string(nil), in...)
	rand.New(rand.NewSource(seed)).Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// TestDumpReasoningSamples prints sample prompts and answers for review:
// IQBENCH_DUMP=1 go test ./internal/pkg/iqbench -run Dump -v
func TestDumpReasoningSamples(t *testing.T) {
	if os.Getenv("IQBENCH_DUMP") == "" {
		t.Skip("set IQBENCH_DUMP=1 to print samples")
	}
	for _, q := range ReasoningSet(20261205).Questions {
		fmt.Printf("===== %s (%s)\n%s\n----- expected:\n%s\n\n", q.ID, q.Turns[0].Scoring, q.Turns[0].Prompt, q.Turns[0].Answer)
	}
}
