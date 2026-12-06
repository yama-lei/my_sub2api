package iqbench

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"
)

// Candy puzzles are worst-case counting problems in the style of the
// codexradar "candy" task, generated with fresh numbers each run: a bag holds
// candies of several flavors in two shapes; shape can be felt, flavor cannot.
// The solver decides in advance how many candies of each shape to draw and
// must be guaranteed to meet a goal however the flavors fall. The answer is
// the smallest total that guarantees the goal, found by exhaustive search.

var candyFlavors = []string{"apple", "peach", "grape", "lemon", "mango", "cherry"}

var candyShapes = [2]string{"round", "star-shaped"}

// candy goal kinds
const (
	candyGoalCrossPair  = iota // flavors X and Y in different shapes
	candyGoalAllFlavors        // every flavor at least once
	candyGoalSameKind          // two candies of the same flavor and shape
	candyGoalCount
)

type candyPuzzle struct {
	flavors []string
	count   [2][]int // count[shape][flavor]
	goal    int
	x, y    int // flavors named by candyGoalCrossPair
}

// met reports whether a hand with drawn[shape][flavor] candies meets the goal.
func (p candyPuzzle) met(drawn [2][]int) bool {
	switch p.goal {
	case candyGoalCrossPair:
		return (drawn[0][p.x] > 0 && drawn[1][p.y] > 0) || (drawn[0][p.y] > 0 && drawn[1][p.x] > 0)
	case candyGoalAllFlavors:
		for f := range p.flavors {
			if drawn[0][f]+drawn[1][f] == 0 {
				return false
			}
		}
		return true
	default: // candyGoalSameKind
		for s := 0; s < 2; s++ {
			for f := range p.flavors {
				if drawn[s][f] >= 2 {
					return true
				}
			}
		}
		return false
	}
}

// boundedSplits lists every way to split total into len(limit) parts with
// part i at most limit[i].
func boundedSplits(total int, limit []int) [][]int {
	var out [][]int
	cur := make([]int, len(limit))
	var rec func(i, left int)
	rec = func(i, left int) {
		if i == len(limit)-1 {
			if left <= limit[i] {
				cur[i] = left
				out = append(out, append([]int(nil), cur...))
			}
			return
		}
		for v := 0; v <= limit[i] && v <= left; v++ {
			cur[i] = v
			rec(i+1, left-v)
		}
	}
	rec(0, total)
	return out
}

// guaranteed reports whether drawing r round and s star candies meets the goal
// for every possible flavor outcome.
func (p candyPuzzle) guaranteed(r, s int) bool {
	rounds, stars := boundedSplits(r, p.count[0]), boundedSplits(s, p.count[1])
	for _, a := range rounds {
		for _, b := range stars {
			if !p.met([2][]int{a, b}) {
				return false
			}
		}
	}
	return true
}

// minimumDraw is the smallest r+s that guarantees the goal, or -1 if even
// the whole bag does not.
func (p candyPuzzle) minimumDraw() int {
	totalR, totalS := sum(p.count[0]), sum(p.count[1])
	for n := 0; n <= totalR+totalS; n++ {
		for r := 0; r <= n && r <= totalR; r++ {
			if s := n - r; s <= totalS && p.guaranteed(r, s) {
				return n
			}
		}
	}
	return -1
}

func sum(xs []int) int {
	t := 0
	for _, x := range xs {
		t += x
	}
	return t
}

func newCandyPuzzle(rng *rand.Rand, goal int) candyPuzzle {
	nf := 3 + rng.Intn(2)
	perm := rng.Perm(len(candyFlavors))
	p := candyPuzzle{goal: goal}
	for _, i := range perm[:nf] {
		p.flavors = append(p.flavors, candyFlavors[i])
	}
	for s := 0; s < 2; s++ {
		p.count[s] = make([]int, nf)
		for f := range p.count[s] {
			p.count[s][f] = 2 + rng.Intn(8)
		}
	}
	p.x = rng.Intn(nf)
	p.y = (p.x + 1 + rng.Intn(nf-1)) % nf
	return p
}

func (p candyPuzzle) text() string {
	var inv []string
	for s := 0; s < 2; s++ {
		for f, name := range p.flavors {
			inv = append(inv, fmt.Sprintf("%d %s %s", p.count[s][f], candyShapes[s], name))
		}
	}
	var goal string
	switch p.goal {
	case candyGoalCrossPair:
		goal = fmt.Sprintf("a %s candy and a %s candy that have different shapes (a round %[1]s with a star-shaped %[2]s, or a round %[2]s with a star-shaped %[1]s)", p.flavors[p.x], p.flavors[p.y])
	case candyGoalAllFlavors:
		goal = "at least one candy of every flavor in the bag"
	default:
		goal = "two candies of the same flavor and the same shape"
	}
	return fmt.Sprintf("A bag contains %s. You can feel each candy's shape inside the bag, but you cannot tell its flavor until after you have finished drawing. "+
		"Before drawing you decide how many round and how many star-shaped candies to take. "+
		"What is the smallest total number of candies that guarantees you end up holding %s?", strings.Join(inv, ", "), goal)
}

// candyTask asks three generated candy puzzles in one prompt, one per goal
// kind in random order; credit is the share answered exactly.
func candyTask(rng *rand.Rand) Question {
	var parts, answers []string
	for i, goal := range rng.Perm(candyGoalCount) {
		var p candyPuzzle
		n := -1
		for n < 0 {
			p = newCandyPuzzle(rng, goal)
			n = p.minimumDraw()
		}
		parts = append(parts, fmt.Sprintf("Puzzle %d. %s", i+1, p.text()))
		answers = append(answers, strconv.Itoa(n))
	}
	prompt := "Solve each puzzle. Think about the worst case carefully.\n\n" + strings.Join(parts, "\n\n") +
		"\n\nEnd your response with a line of the form 'Final answer: <n1>; <n2>; <n3>' giving the three minimum totals in order."
	return Question{
		ID:       "rs_candy",
		Source:   "generated",
		Category: "combinatorics",
		Weight:   1,
		Turns:    []Turn{{Prompt: prompt, Answer: strings.Join(answers, ";"), Scoring: ScoringListPartial}},
	}
}
