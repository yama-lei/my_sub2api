package iqbench

import (
	"fmt"
	"math/rand"
	"strings"
)

// zebraAttribute is one dimension of a logic-grid puzzle.
type zebraAttribute struct {
	name   string
	values []string
	// phrase describes the person holding a value, e.g. "the person who drinks %s".
	phrase string
}

// Values are single lowercase words, unique across attributes, so a reply can
// be graded by which words appear on each house line.
var zebraAttributes = []zebraAttribute{
	{"name", []string{"alice", "bob", "carol", "dave", "erin", "frank"}, "%s"},
	{"color", []string{"red", "green", "blue", "yellow", "white", "purple"}, "the person in the %s house"},
	{"pet", []string{"dog", "cat", "parrot", "fish", "horse", "rabbit"}, "the person who keeps a %s"},
	{"drink", []string{"tea", "coffee", "milk", "juice", "water", "cocoa"}, "the person who drinks %s"},
	{"job", []string{"doctor", "teacher", "pilot", "chef", "lawyer", "painter"}, "the %s"},
	{"sport", []string{"tennis", "soccer", "chess", "golf", "rugby", "hockey"}, "the person who plays %s"},
}

type zebraEntity struct{ attr, val int }

type zebraClueKind int

const (
	clueAt zebraClueKind = iota
	clueNotAt
	clueSame
	clueNotSame
	clueLeftOf // a directly left of b
	clueNextTo
	clueBefore // a somewhere left of b
)

type zebraClue struct {
	kind  zebraClueKind
	a, b  zebraEntity
	house int // 0-based, for clueAt / clueNotAt
}

// holds checks a clue against pos[attr][val] = house.
func (c zebraClue) holds(pos [][]int) bool {
	ha := pos[c.a.attr][c.a.val]
	switch c.kind {
	case clueAt:
		return ha == c.house
	case clueNotAt:
		return ha != c.house
	}
	hb := pos[c.b.attr][c.b.val]
	switch c.kind {
	case clueSame:
		return ha == hb
	case clueNotSame:
		return ha != hb
	case clueLeftOf:
		return ha+1 == hb
	case clueNextTo:
		return ha-hb == 1 || hb-ha == 1
	case clueBefore:
		return ha < hb
	}
	return false
}

// lastAttr is the highest attribute index the clue reads; the solver checks a
// clue once every attribute it reads is assigned.
func (c zebraClue) lastAttr() int {
	if c.kind == clueAt || c.kind == clueNotAt {
		return c.a.attr
	}
	return max(c.a.attr, c.b.attr)
}

type zebraPuzzle struct {
	attrs    []zebraAttribute // chosen attributes with their chosen values
	solution [][]int          // solution[attr][val] = house
	clues    []zebraClue
}

func (p *zebraPuzzle) describe(e zebraEntity) string {
	a := p.attrs[e.attr]
	return fmt.Sprintf(a.phrase, a.values[e.val])
}

func (p *zebraPuzzle) clueText(c zebraClue) string {
	a := p.describe(c.a)
	switch c.kind {
	case clueAt:
		return fmt.Sprintf("%s lives in house %d.", a, c.house+1)
	case clueNotAt:
		return fmt.Sprintf("%s does not live in house %d.", a, c.house+1)
	}
	b := p.describe(c.b)
	switch c.kind {
	case clueSame:
		return fmt.Sprintf("%s is %s.", a, b)
	case clueNotSame:
		return fmt.Sprintf("%s is not %s.", a, b)
	case clueLeftOf:
		return fmt.Sprintf("%s lives directly left of %s.", a, b)
	case clueNextTo:
		return fmt.Sprintf("%s and %s live next to each other.", a, b)
	case clueBefore:
		return fmt.Sprintf("%s lives somewhere to the left of %s.", a, b)
	}
	return ""
}

// permutations of 0..n-1.
func permutations(n int) [][]int {
	var out [][]int
	cur := make([]int, n)
	used := make([]bool, n)
	var rec func(int)
	rec = func(k int) {
		if k == n {
			out = append(out, append([]int(nil), cur...))
			return
		}
		for v := 0; v < n; v++ {
			if !used[v] {
				used[v], cur[k] = true, v
				rec(k + 1)
				used[v] = false
			}
		}
	}
	rec(0)
	return out
}

// countSolutions counts assignments satisfying the clues, stopping at limit.
func countSolutions(nAttrs int, perms [][]int, clues []zebraClue, limit int) int {
	byAttr := make([][]zebraClue, nAttrs)
	for _, c := range clues {
		byAttr[c.lastAttr()] = append(byAttr[c.lastAttr()], c)
	}
	pos := make([][]int, nAttrs)
	count := 0
	var rec func(int)
	rec = func(attr int) {
		if count >= limit {
			return
		}
		if attr == nAttrs {
			count++
			return
		}
	next:
		for _, perm := range perms {
			pos[attr] = perm
			for _, c := range byAttr[attr] {
				if !c.holds(pos) {
					continue next
				}
			}
			rec(attr + 1)
			if count >= limit {
				return
			}
		}
	}
	rec(0)
	return count
}

// newZebraPuzzle builds a puzzle with a unique solution: it adds random true
// clues until one solution remains, then drops every clue that is not needed.
// Clues fixing a position outright are rare, so most deductions are indirect.
func newZebraPuzzle(rng *rand.Rand, houses, nAttrs int) *zebraPuzzle {
	p := &zebraPuzzle{}
	for _, i := range rng.Perm(len(zebraAttributes))[:nAttrs] {
		a := zebraAttributes[i]
		vals := make([]string, houses)
		for j, k := range rng.Perm(len(a.values))[:houses] {
			vals[j] = a.values[k]
		}
		p.attrs = append(p.attrs, zebraAttribute{name: a.name, values: vals, phrase: a.phrase})
	}
	p.solution = make([][]int, nAttrs)
	for a := range p.solution {
		p.solution[a] = rng.Perm(houses)
	}
	perms := permutations(houses)

	randomEntity := func() zebraEntity { return zebraEntity{rng.Intn(nAttrs), rng.Intn(houses)} }
	randomClue := func() zebraClue {
		for {
			c := zebraClue{a: randomEntity(), b: randomEntity()}
			switch r := rng.Intn(20); {
			case r < 1:
				c.kind = clueAt
			case r < 3:
				c.kind = clueNotAt
			case r < 8:
				c.kind = clueSame
			case r < 10:
				c.kind = clueNotSame
			case r < 14:
				c.kind = clueLeftOf
			case r < 17:
				c.kind = clueNextTo
			default:
				c.kind = clueBefore
			}
			if c.kind == clueAt || c.kind == clueNotAt {
				if c.kind == clueNotAt {
					c.house = (p.solution[c.a.attr][c.a.val] + 1 + rng.Intn(houses-1)) % houses
				} else {
					c.house = p.solution[c.a.attr][c.a.val]
				}
				return c
			}
			if c.a.attr == c.b.attr && (c.kind == clueSame || c.kind == clueNotSame) {
				continue
			}
			if c.a == c.b {
				continue
			}
			if c.kind == clueSame {
				// Make it true: pick b's value as the one sharing a's house.
				h := p.solution[c.a.attr][c.a.val]
				for v, hv := range p.solution[c.b.attr] {
					if hv == h {
						c.b.val = v
					}
				}
			}
			if c.holds(p.solution) {
				return c
			}
		}
	}

	for len(p.clues) < 200 {
		p.clues = append(p.clues, randomClue())
		if countSolutions(nAttrs, perms, p.clues, 2) == 1 {
			break
		}
	}
	// Drop redundant clues, trying them in random order.
	for idx := len(p.clues) - 1; idx >= 0; idx-- {
		j := rng.Intn(idx + 1)
		p.clues[idx], p.clues[j] = p.clues[j], p.clues[idx]
	}
	kept := append([]zebraClue(nil), p.clues...)
	for i := 0; i < len(kept); {
		trial := append(append([]zebraClue(nil), kept[:i]...), kept[i+1:]...)
		if countSolutions(nAttrs, perms, trial, 2) == 1 {
			kept = trial
			continue
		}
		i++
	}
	p.clues = kept
	return p
}

// zebraTask asks for the full arrangement of a houses × attrs logic grid.
func zebraTask(rng *rand.Rand, houses, attrs int) Question {
	p := newZebraPuzzle(rng, houses, attrs)
	var sb strings.Builder
	fmt.Fprintf(&sb, "There are %d houses in a row, numbered 1 to %d from left to right. One person lives in each house. Each person has exactly one value of every attribute below, and no two people share a value.\n\n", houses, houses)
	for _, a := range p.attrs {
		fmt.Fprintf(&sb, "- %s: %s\n", a.name, strings.Join(a.values, ", "))
	}
	sb.WriteString("\nClues:\n")
	for i, c := range p.clues {
		text := p.clueText(c)
		fmt.Fprintf(&sb, "%d. %s\n", i+1, strings.ToUpper(text[:1])+text[1:])
	}
	header := make([]string, len(p.attrs))
	for i, a := range p.attrs {
		header[i] = "<" + a.name + ">"
	}
	fmt.Fprintf(&sb, "\nWork out who lives where. End your response with a line 'Final answer:' followed by exactly %d lines, one per house, in the form:\nHouse 1: %s\n", houses, strings.Join(header, ", "))

	answer := make([]string, houses)
	for h := 0; h < houses; h++ {
		cells := make([]string, len(p.attrs))
		for a := range p.attrs {
			for v, hv := range p.solution[a] {
				if hv == h {
					cells[a] = p.attrs[a].values[v]
				}
			}
		}
		answer[h] = fmt.Sprintf("House %d: %s", h+1, strings.Join(cells, ", "))
	}
	return Question{
		ID:       "rs_zebra",
		Source:   "generated",
		Category: "logic_grid",
		Weight:   1,
		Turns:    []Turn{{Prompt: sb.String(), Answer: strings.Join(answer, "\n"), Scoring: ScoringZebraCells}},
	}
}
