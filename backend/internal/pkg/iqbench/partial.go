package iqbench

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	finalAnswerMarkRe = regexp.MustCompile(`(?i)final\s+answer\s*\**\s*[:：]`)
	houseLineRe       = regexp.MustCompile(`(?i)house\s*(\d+)\s*\**\s*[:：\-–—]\s*(.*)`)
	wordRe            = regexp.MustCompile(`[a-z]+`)
	signedIntRe       = regexp.MustCompile(`-?\d+`)
	listFallbackSepRe = regexp.MustCompile(`[,\s]+`)
)

// finalAnswerBlock returns everything after the last "Final answer:" marker,
// so answers that start on the next line are still found.
func finalAnswerBlock(reply string) (string, bool) {
	locs := finalAnswerMarkRe.FindAllStringIndex(reply, -1)
	if len(locs) == 0 {
		return "", false
	}
	return reply[locs[len(locs)-1][1]:], true
}

// gradeListPartial compares a semicolon-separated list position by position.
func gradeListPartial(answer, reply string) (float64, string) {
	want := strings.Split(answer, ";")
	block, ok := finalAnswerBlock(stripCodeFence(reply))
	if !ok || len(want) == 0 {
		return 0, ""
	}
	line := ""
	for _, l := range strings.Split(block, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			line = l
			break
		}
	}
	parts := strings.Split(line, ";")
	if len(parts) < 2 && len(want) > 1 {
		parts = listFallbackSepRe.Split(strings.TrimSpace(line), -1)
	}
	got := make([]string, len(parts))
	for i, p := range parts {
		p = strings.NewReplacer(",", "", " ", "", "_", "", "\\", "", "−", "-").Replace(p)
		nums := signedIntRe.FindAllString(p, -1)
		if len(nums) > 0 {
			got[i] = nums[len(nums)-1]
		}
	}
	correct := 0
	for i, w := range want {
		if i < len(got) && got[i] == strings.TrimSpace(w) {
			correct++
		}
	}
	return float64(correct) / float64(len(want)), fmt.Sprintf("%s (%d/%d)", strings.Join(got, ";"), correct, len(want))
}

// parseHouseLines maps house number to the text of its last "House k:" line.
func parseHouseLines(text string) map[int]string {
	out := map[int]string{}
	for _, line := range strings.Split(text, "\n") {
		m := houseLineRe.FindStringSubmatch(strings.TrimLeft(line, " -*#|>"))
		if m == nil {
			continue
		}
		if h, err := strconv.Atoi(m[1]); err == nil {
			out[h] = m[2]
		}
	}
	return out
}

// gradeZebraCells credits each (house, attribute) cell filled correctly. A
// cell counts when exactly one value of that attribute appears on the house's
// line and it is the right one, so column order in the reply does not matter.
func gradeZebraCells(answer, reply string) (float64, string) {
	want := parseHouseLines(answer)
	if len(want) == 0 {
		return 0, ""
	}
	// Column a's value set comes from the a-th cell of every expected line.
	var columns []map[string]bool
	expected := map[int][]string{}
	for h, line := range want {
		cells := strings.Split(line, ",")
		for a, cell := range cells {
			cell = strings.ToLower(strings.TrimSpace(cell))
			for len(columns) <= a {
				columns = append(columns, map[string]bool{})
			}
			columns[a][cell] = true
			expected[h] = append(expected[h], cell)
		}
	}
	block, ok := finalAnswerBlock(stripCodeFence(reply))
	if !ok {
		block = reply
	}
	got := parseHouseLines(block)
	total, correct := 0, 0
	for h, cells := range expected {
		words := wordRe.FindAllString(strings.ToLower(got[h]), -1)
		for a, cell := range cells {
			total++
			var found []string
			for _, w := range words {
				if columns[a][w] {
					found = append(found, w)
				}
			}
			if len(found) == 1 && found[0] == cell {
				correct++
			}
		}
	}
	if total == 0 {
		return 0, ""
	}
	return float64(correct) / float64(total), fmt.Sprintf("%d/%d cells", correct, total)
}
