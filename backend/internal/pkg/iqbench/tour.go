package iqbench

import (
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"strings"
)

// tourZeroCreditGap is the excess over the optimal tour length at which a
// valid tour earns no credit (0.25 = 25% longer than optimal).
const tourZeroCreditGap = 0.25

type city struct {
	label string
	x, y  int
}

func cityLabel(i int) string { return string(rune('A' + i)) }

func tourDist(a, b city) float64 {
	return math.Hypot(float64(a.x-b.x), float64(a.y-b.y))
}

// optimalTourLength solves the closed tour exactly (Held-Karp, O(2^n · n^2)).
func optimalTourLength(cities []city) float64 {
	n := len(cities)
	if n < 2 {
		return 0
	}
	full := 1 << (n - 1) // subsets of cities 1..n-1; city 0 is the start
	dp := make([]float64, full*(n-1))
	for i := range dp {
		dp[i] = math.Inf(1)
	}
	idx := func(mask, last int) int { return mask*(n-1) + last }
	for j := 1; j < n; j++ {
		dp[idx(1<<(j-1), j-1)] = tourDist(cities[0], cities[j])
	}
	for mask := 1; mask < full; mask++ {
		for last := 0; last < n-1; last++ {
			cur := dp[idx(mask, last)]
			if mask&(1<<last) == 0 || math.IsInf(cur, 1) {
				continue
			}
			for nxt := 0; nxt < n-1; nxt++ {
				if mask&(1<<nxt) != 0 {
					continue
				}
				m2 := mask | 1<<nxt
				if d := cur + tourDist(cities[last+1], cities[nxt+1]); d < dp[idx(m2, nxt)] {
					dp[idx(m2, nxt)] = d
				}
			}
		}
	}
	best := math.Inf(1)
	for last := 0; last < n-1; last++ {
		if d := dp[idx(full-1, last)] + tourDist(cities[last+1], cities[0]); d < best {
			best = d
		}
	}
	return best
}

// tourTask asks for a short closed tour through n cities on a 0-99 grid.
func tourTask(rng *rand.Rand, n int) Question {
	seen := map[[2]int]bool{}
	cities := make([]city, 0, n)
	for len(cities) < n {
		x, y := rng.Intn(100), rng.Intn(100)
		if seen[[2]int{x, y}] {
			continue
		}
		seen[[2]int{x, y}] = true
		cities = append(cities, city{cityLabel(len(cities)), x, y})
	}
	opt := optimalTourLength(cities)

	var lines, enc []string
	for _, c := range cities {
		lines = append(lines, fmt.Sprintf("%s (%d, %d)", c.label, c.x, c.y))
		enc = append(enc, fmt.Sprintf("%s:%d,%d", c.label, c.x, c.y))
	}
	prompt := fmt.Sprintf("Cities on a plane, with coordinates:\n%s\n\n"+
		"Find the shortest closed route that starts at A, visits every city exactly once and returns to A. "+
		"Distance is straight-line (Euclidean). A shorter route scores higher.\n\n"+
		"End your response with a line of the form 'Final answer: A, <city>, <city>, ...' listing all %d cities once each in visiting order, starting with A.",
		strings.Join(lines, "\n"), n)
	return Question{
		ID:       "rs_tour",
		Source:   "generated",
		Category: "optimization",
		Weight:   1,
		Turns: []Turn{{
			Prompt:  prompt,
			Answer:  "opt=" + strconv.FormatFloat(opt, 'f', 6, 64) + "|" + strings.Join(enc, "|"),
			Scoring: ScoringTour,
		}},
	}
}

// parseTourAnswer decodes the Answer written by tourTask.
func parseTourAnswer(answer string) (opt float64, cities map[string]city, order []string, ok bool) {
	parts := strings.Split(answer, "|")
	if len(parts) < 3 || !strings.HasPrefix(parts[0], "opt=") {
		return 0, nil, nil, false
	}
	opt, err := strconv.ParseFloat(strings.TrimPrefix(parts[0], "opt="), 64)
	if err != nil || opt <= 0 {
		return 0, nil, nil, false
	}
	cities = map[string]city{}
	for _, p := range parts[1:] {
		label, xy, found := strings.Cut(p, ":")
		xs, ys, found2 := strings.Cut(xy, ",")
		x, err1 := strconv.Atoi(xs)
		y, err2 := strconv.Atoi(ys)
		if !found || !found2 || err1 != nil || err2 != nil {
			return 0, nil, nil, false
		}
		cities[label] = city{label, x, y}
		order = append(order, label)
	}
	return opt, cities, order, true
}

// gradeTour scores a proposed route: 1 at the optimum, falling to 0 at
// tourZeroCreditGap longer; 0 when the route is not a permutation starting at A.
func gradeTour(answer, reply string) (float64, string) {
	opt, cities, labels, ok := parseTourAnswer(answer)
	if !ok {
		return 0, ""
	}
	fa, found := FinalAnswer(reply)
	if !found {
		return 0, ""
	}
	var route []string
	for _, f := range strings.FieldsFunc(strings.ToUpper(fa), func(r rune) bool { return r < 'A' || r > 'Z' }) {
		if _, known := cities[f]; known {
			route = append(route, f)
		}
	}
	if len(route) == len(labels)+1 && route[len(route)-1] == route[0] {
		route = route[:len(route)-1] // "A, ..., A"
	}
	extracted := strings.Join(route, ",")
	if len(route) != len(labels) || route[0] != labels[0] {
		return 0, extracted
	}
	seen := map[string]bool{}
	length := 0.0
	for i, l := range route {
		if seen[l] {
			return 0, extracted
		}
		seen[l] = true
		length += tourDist(cities[l], cities[route[(i+1)%len(route)]])
	}
	gap := length/opt - 1
	if gap < 1e-6 {
		gap = 0 // the stored optimum is rounded
	}
	extracted += fmt.Sprintf(" (+%.1f%%)", 100*gap)
	return math.Max(0, math.Min(1, 1-gap/tourZeroCreditGap)), extracted
}
