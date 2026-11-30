// Package modeltrace identifies which LLM produced a set of "pick random
// integers" answers by comparing the answers against a bank of per-model
// fingerprints, and abstains (rejects) when no bank model clearly dominates.
//
// This is a Go port of the ModelTrace "Absolute-Dominance v6" scorer
// (static/fingerprint-core.js) and prompt generator (fingerprint.py
// generate_challenges) from https://github.com/xqy2006/ModelTrace
// (commit 09a0ae5), Copyright (c) 2026 xqy2006, released under the MIT
// License. The fingerprint bank (unified_bank.json) is copied verbatim from
// that project; see LICENSE.modeltrace for the full license text.
package modeltrace

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"sync"
)

const (
	valueMin           = 1
	valueMax           = 355
	dimension          = valueMax - valueMin + 1
	alpha              = 0.5
	minimumNumbers     = 80
	minimumCountFactor = 0.55
)

// DefaultOperatingPoint is the acceptance preset Analyze uses.
const DefaultOperatingPoint = "default"

// ErrNoAcceptedOutput is returned by Analyze when no output contains enough
// parsable numbers (refusals or heavily truncated answers).
var ErrNoAcceptedOutput = errors.New("modeltrace: no usable output (refused or truncated answers are not counted)")

//go:embed unified_bank.json
var bankJSON []byte

type bankModel struct {
	ID          string    `json:"id"`
	DisplayName string    `json:"display_name"`
	Family      string    `json:"family"`
	FamilyName  string    `json:"family_name"`
	Counts      []float64 `json:"counts"`
}

type calibrationEntry struct {
	Beta       float64 `json:"beta"`
	CVAccuracy float64 `json:"cv_accuracy"`
}

type bank struct {
	Models      []bankModel                 `json:"models"`
	V6          portableBank                `json:"v6_portable"`
	Calibration map[string]calibrationEntry `json:"calibration"`
	sourceIndex map[string]int
}

var (
	bankOnce   sync.Once
	loadedBank *bank
	bankErr    error
	stat       *staticTables
)

func getBank() (*bank, error) {
	bankOnce.Do(func() {
		stat = buildStaticTables()
		var b bank
		if err := json.Unmarshal(bankJSON, &b); err != nil {
			bankErr = fmt.Errorf("modeltrace: parse embedded bank: %w", err)
			return
		}
		if len(b.Models) == 0 {
			bankErr = errors.New("modeltrace: embedded bank has no models")
			return
		}
		if err := b.V6.finalize(); err != nil {
			bankErr = err
			return
		}
		b.sourceIndex = make(map[string]int, len(b.V6.PresentSources))
		for i, s := range b.V6.PresentSources {
			b.sourceIndex[s] = i
		}
		for _, m := range b.Models {
			if _, ok := b.sourceIndex[m.ID]; !ok {
				bankErr = fmt.Errorf("modeltrace: bank model %q missing from v6 sources", m.ID)
				return
			}
		}
		loadedBank = &b
	})
	return loadedBank, bankErr
}

// Output is one model answer to a challenge prompt.
type Output struct {
	Text          string
	ExpectedCount int
}

// ModelResult is the score of one bank model.
type ModelResult struct {
	Model                  string
	DisplayName            string
	Family                 string
	FamilyName             string
	Probability            float64 // joint posterior P(model), the remainder goes to "unknown"
	InLibraryProbability   float64 // posterior conditioned on the source being in the bank
	ConditionalProbability float64 // probability within the model's family
	ProfileSimilarity      float64 // 1 - normalized Jensen-Shannon distance to the model's pooled counts
	Score                  float64
}

// Diagnostic describes whether an individual output was accepted.
type Diagnostic struct {
	Index          int
	ParsedNumbers  int
	MinimumNumbers int
	Accepted       bool
}

// Analysis is the aggregated verdict over all accepted outputs.
type Analysis struct {
	Prediction           string // top-1 candidate (reported even when rejected)
	PredictionName       string
	Probability          float64
	InLibraryProbability float64

	// Selective decision: Accepted is true only when the top candidate passes
	// the absolute-probability and dominance thresholds; AcceptedModel is then
	// equal to Prediction, otherwise empty.
	Accepted              bool
	AcceptedModel         string
	RejectReason          string
	RejectReasonZh        string
	UnknownProbability    float64
	RunnerUp              string
	RunnerUpProbability   float64
	RivalDominanceRatio   float64
	UnknownDominanceRatio float64
	OperatingPoint        string
	Thresholds            OperatingPoint

	UsedOutputs        int
	Results            []ModelResult // sorted by Probability, descending
	FamilyPrediction   string
	FamilyProbability  float64
	CalibrationQueries string
	CVAccuracy         float64
	Diagnostics        []Diagnostic
}

var (
	digitRun     = regexp.MustCompile(`[0-9]+`)
	letterInText = regexp.MustCompile(`\p{L}`)
)

// ParseNumbers extracts the longest run of integers in [1, 355] from text.
// Any Unicode letter between two numbers splits runs; out-of-range numbers are
// dropped without splitting. Ties keep the earliest run.
func ParseNumbers(text string) []int {
	var runs [][]int
	var current []int
	previousEnd := 0
	for _, loc := range digitRun.FindAllStringIndex(text, -1) {
		separator := text[previousEnd:loc[0]]
		value := digitValue(text[loc[0]:loc[1]])
		if len(current) > 0 && letterInText.MatchString(separator) {
			runs = append(runs, current)
			current = nil
		}
		if value >= valueMin && value <= valueMax {
			current = append(current, value)
		}
		previousEnd = loc[1]
	}
	if len(current) > 0 {
		runs = append(runs, current)
	}
	best := []int{}
	for _, run := range runs {
		if len(run) > len(best) {
			best = run
		}
	}
	return best
}

// digitValue parses an ASCII digit string, returning -1 for values that cannot
// fall in range (avoids overflow on very long runs).
func digitValue(digits string) int {
	i := 0
	for i < len(digits)-1 && digits[i] == '0' {
		i++
	}
	digits = digits[i:]
	if len(digits) > 4 {
		return -1
	}
	v, err := strconv.Atoi(digits)
	if err != nil {
		return -1
	}
	return v
}

// KnownModels returns the bank model IDs in bank order.
func KnownModels() []string {
	b, err := getBank()
	if err != nil {
		return nil
	}
	ids := make([]string, len(b.Models))
	for i, m := range b.Models {
		ids[i] = m.ID
	}
	return ids
}

// ProbabilityOf returns the probability assigned to model in a.
func ProbabilityOf(a *Analysis, model string) (float64, bool) {
	if a == nil {
		return 0, false
	}
	for _, r := range a.Results {
		if r.Model == model {
			return r.Probability, true
		}
	}
	return 0, false
}

// MinimumNumbersFor returns how many parsed numbers an output needs to be
// accepted, given the count requested in the prompt (0 = unknown).
func MinimumNumbersFor(expected int) int {
	if expected == 0 {
		return minimumNumbers
	}
	return int(math.Max(minimumNumbers, math.Ceil(float64(expected)*minimumCountFactor)))
}

// Analyze scores outputs against the fingerprint bank with the default
// operating point. It returns ErrNoAcceptedOutput when no output has enough
// parsable numbers.
func Analyze(outputs []Output) (*Analysis, error) {
	return AnalyzeWithOperatingPoint(outputs, DefaultOperatingPoint)
}

// AnalyzeWithOperatingPoint is Analyze with an explicit acceptance preset
// ("relaxed", "default" or "strict"; unknown names fall back to default).
func AnalyzeWithOperatingPoint(outputs []Output, operatingPoint string) (*Analysis, error) {
	b, err := getBank()
	if err != nil {
		return nil, err
	}
	diagnostics := make([]Diagnostic, 0, len(outputs))
	var sequences [][]int32
	pooled := make([]float64, dimension)
	for index, item := range outputs {
		numbers := ParseNumbers(item.Text)
		minimum := MinimumNumbersFor(item.ExpectedCount)
		accepted := len(numbers) >= minimum
		diagnostics = append(diagnostics, Diagnostic{Index: index, ParsedNumbers: len(numbers), MinimumNumbers: minimum, Accepted: accepted})
		if !accepted {
			continue
		}
		seq := make([]int32, len(numbers))
		for i, n := range numbers {
			seq[i] = int32(n)
			pooled[n-valueMin]++
		}
		sequences = append(sequences, seq)
	}
	if len(sequences) == 0 {
		return nil, ErrNoAcceptedOutput
	}
	calibrationKey := strconv.Itoa(min(len(sequences), 3))
	calibration := b.Calibration[calibrationKey]

	v6 := scoreV6PortablePacket(sequences, &b.V6, operatingPoint)

	familyOf := func(m bankModel) string {
		if m.Family == "" {
			return "models"
		}
		return m.Family
	}
	var familyOrder []string
	familyNames := map[string]string{}
	for _, m := range b.Models {
		f := familyOf(m)
		if _, seen := familyNames[f]; seen {
			continue
		}
		familyOrder = append(familyOrder, f)
		name := m.FamilyName
		if name == "" {
			name = f
		}
		familyNames[f] = name
	}

	results := make([]ModelResult, len(b.Models))
	displayNames := map[string]string{}
	for i, m := range b.Models {
		idx := b.sourceIndex[m.ID]
		f := familyOf(m)
		displayNames[m.ID] = m.DisplayName
		results[i] = ModelResult{
			Model:                m.ID,
			DisplayName:          m.DisplayName,
			Family:               f,
			FamilyName:           familyNames[f],
			Probability:          v6.knownProbs[idx],
			InLibraryProbability: v6.condProbs[idx],
			ProfileSimilarity:    jsSimilarity(pooled, m.Counts),
			Score:                v6.rawScores[idx],
		}
	}
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Probability != results[j].Probability {
			return results[i].Probability > results[j].Probability
		}
		return results[i].InLibraryProbability > results[j].InLibraryProbability
	})

	familyProbabilities := map[string]float64{}
	for _, r := range results {
		familyProbabilities[r.Family] += r.Probability
	}
	for i := range results {
		if fp := familyProbabilities[results[i].Family]; fp > 0 {
			results[i].ConditionalProbability = results[i].Probability / fp
		}
	}
	winning := familyOrder[0]
	for _, f := range familyOrder {
		if familyProbabilities[f] > familyProbabilities[winning] {
			winning = f
		}
	}

	dec := v6.decision
	return &Analysis{
		Prediction:            results[0].Model,
		PredictionName:        results[0].DisplayName,
		Probability:           results[0].Probability,
		InLibraryProbability:  results[0].InLibraryProbability,
		Accepted:              dec.accepted,
		AcceptedModel:         dec.predicted,
		RejectReason:          dec.rejectReason,
		RejectReasonZh:        dec.rejectReasonZh,
		UnknownProbability:    dec.unknownProbability,
		RunnerUp:              dec.runnerUp,
		RunnerUpProbability:   dec.runnerUpProbability,
		RivalDominanceRatio:   dec.rivalRatio,
		UnknownDominanceRatio: dec.unknownRatio,
		OperatingPoint:        dec.operatingPoint,
		Thresholds:            dec.thresholds,
		UsedOutputs:           len(sequences),
		Results:               results,
		FamilyPrediction:      winning,
		FamilyProbability:     familyProbabilities[winning],
		CalibrationQueries:    calibrationKey,
		CVAccuracy:            calibration.CVAccuracy,
		Diagnostics:           diagnostics,
	}, nil
}

func sum(values []float64) float64 {
	total := 0.0
	for _, v := range values {
		total += v
	}
	return total
}

func jsSimilarity(left, right []float64) float64 {
	leftTotal := sum(left)
	rightTotal := sum(right) + alpha*dimension
	p := make([]float64, len(left))
	q := make([]float64, len(left))
	midpoint := make([]float64, len(left))
	for i := range left {
		p[i] = left[i] / leftTotal
		q[i] = (right[i] + alpha) / rightTotal
		midpoint[i] = (p[i] + q[i]) / 2
	}
	divergence := func(values []float64) float64 {
		total := 0.0
		for i, v := range values {
			if v != 0 {
				total += v * math.Log(v/midpoint[i])
			}
		}
		return total
	}
	js := (divergence(p) + divergence(q)) / 2
	return 1 - math.Sqrt(js/math.Ln2)
}
