package iqbench

import (
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"
)

// closedFormFails decides, without enumeration, whether the adversary can
// defeat a draw of r round and s star candies.
func closedFormFails(p candyPuzzle, r, s int) bool {
	R, S := sum(p.count[0]), sum(p.count[1])
	switch p.goal {
	case candyGoalCrossPair:
		x, y := p.x, p.y
		otherR := R - p.count[0][x] - p.count[0][y]
		otherS := S - p.count[1][x] - p.count[1][y]
		return r <= otherR || // no round X and no round Y
			s <= otherS || // no star X and no star Y
			(r <= R-p.count[0][x] && s <= S-p.count[1][x]) || // no X at all
			(r <= R-p.count[0][y] && s <= S-p.count[1][y]) // no Y at all
	case candyGoalAllFlavors:
		for f := range p.flavors {
			if r <= R-p.count[0][f] && s <= S-p.count[1][f] {
				return true
			}
		}
		return false
	default: // every count is at least 2, so one of each kind is always possible
		return r <= len(p.flavors) && s <= len(p.flavors)
	}
}

func TestCandyMinimumMatchesClosedForm(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for trial := 0; trial < 60; trial++ {
		p := newCandyPuzzle(rng, trial%candyGoalCount)
		R, S := sum(p.count[0]), sum(p.count[1])
		want := -1
		for n := 0; n <= R+S && want < 0; n++ {
			for r := 0; r <= n && r <= R; r++ {
				if s := n - r; s <= S && !closedFormFails(p, r, s) {
					want = n
					break
				}
			}
		}
		if got := p.minimumDraw(); got != want {
			t.Fatalf("trial %d goal %d: enumeration %d, closed form %d\n%s", trial, p.goal, got, want, p.text())
		}
	}
}

func TestCandyTaskGradesExpectedAnswer(t *testing.T) {
	for seed := int64(1); seed <= 10; seed++ {
		q := candyTask(rand.New(rand.NewSource(seed)))
		turn := q.Turns[0]
		reply := "...\nFinal answer: " + strings.ReplaceAll(turn.Answer, ";", "; ")
		if c, _ := GradeTurnCredit(turn, reply); c != 1 {
			t.Fatalf("seed %d: credit %v", seed, c)
		}
		if os.Getenv("IQBENCH_DUMP") != "" && seed == 1 {
			fmt.Printf("%s\n----- expected: %s\n", turn.Prompt, turn.Answer)
		}
	}
}
