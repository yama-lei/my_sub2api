package iqbench

import (
	"regexp"
	"strings"
)

var (
	finalAnswerRe = regexp.MustCompile(`(?i)final\s+answer\s*\**\s*[:：]\s*(.+)`)
	latexWrapRe   = regexp.MustCompile(`\\(?:boxed|text|mathrm|mathbf|displaystyle|dfrac)\b\s*\{([^{}]*)\}`)
	latexFracRe   = regexp.MustCompile(`\\frac\{([^{}]*)\}\{([^{}]*)\}`)
	latexSizeRe   = regexp.MustCompile(`\\(?:left|right|displaystyle)\b`)
	latexQuadRe   = regexp.MustCompile(`\\q+uad\b`)
	mathDelimRe   = regexp.MustCompile(`^\\[(\[](.*)\\[)\]]$`)
	answerLabelRe = regexp.MustCompile(`^(?:answer|finalanswer):`)
	digitRe       = regexp.MustCompile(`\d`)
)

// FinalAnswer returns the text after the last "Final answer:" line.
func FinalAnswer(reply string) (string, bool) {
	matches := finalAnswerRe.FindAllStringSubmatch(reply, -1)
	if len(matches) == 0 {
		return "", false
	}
	return strings.TrimSpace(matches[len(matches)-1][1]), true
}

// NormalizeAnswer canonicalizes a short final answer so formatting differences
// (LaTeX wrappers, \frac, math delimiters, markdown emphasis, thousands
// separators, case, spaces) do not decide correctness.
func NormalizeAnswer(s string) string {
	s = strings.TrimSpace(s)
	for i := 0; i < 3; i++ {
		s = latexWrapRe.ReplaceAllString(s, "$1")
		s = latexFracRe.ReplaceAllString(s, "$1/$2")
	}
	s = latexSizeRe.ReplaceAllString(s, "")
	for _, r := range []string{`\!`, `\,`, `\;`, `\ `} {
		s = strings.ReplaceAll(s, r, "")
	}
	s = latexQuadRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "*_")
	s = strings.TrimSpace(mathDelimRe.ReplaceAllString(s, "$1"))
	s = strings.TrimSpace(strings.Trim(s, "$"))
	s = strings.TrimSpace(strings.Trim(s, "`"))
	s = strings.Trim(s, "*_")
	s = strings.ToLower(s)
	s = strings.NewReplacer(",", "", " ", "", `\`, "").Replace(s)
	s = strings.Trim(s, "$")
	s = strings.TrimRight(s, ".")
	s = strings.TrimLeft(s, "+")
	return answerLabelRe.ReplaceAllString(s, "")
}

// parseGrid reads digit rows: every line holding a digit is one row.
func parseGrid(text string) [][]byte {
	var rows [][]byte
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		digits := digitRe.FindAllString(line, -1)
		if len(digits) == 0 {
			continue
		}
		row := make([]byte, len(digits))
		for i, d := range digits {
			row[i] = d[0]
		}
		rows = append(rows, row)
	}
	return rows
}

// GridEqual compares an ARC grid reply (digit rows) with the expected grid,
// written as digit rows separated by newlines.
func GridEqual(reply, answer string) bool {
	got, want := parseGrid(stripCodeFence(reply)), parseGrid(answer)
	if len(got) == 0 || len(got) != len(want) {
		return false
	}
	for i := range got {
		if string(got[i]) != string(want[i]) {
			return false
		}
	}
	return true
}

func lastGridText(reply string) string {
	rows := parseGrid(stripCodeFence(reply))
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = string(r)
	}
	return strings.Join(out, "\n")
}

// stripCodeFence drops ``` fence lines so a fenced grid parses like a bare one.
func stripCodeFence(s string) string {
	if !strings.Contains(s, "```") {
		return s
	}
	lines := strings.Split(s, "\n")
	kept := lines[:0]
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			continue
		}
		kept = append(kept, l)
	}
	return strings.Join(kept, "\n")
}
