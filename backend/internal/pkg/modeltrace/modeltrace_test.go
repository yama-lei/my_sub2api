package modeltrace

import (
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// testdata/parity.json holds ParseNumbers cases produced by the original
// ModelTrace static/fingerprint-core.js parseNumbers under node.
type parityFixture struct {
	ParseNumbers []struct {
		Text    string `json:"text"`
		Numbers []int  `json:"numbers"`
	} `json:"parse_numbers"`
}

func loadFixture(t *testing.T) parityFixture {
	t.Helper()
	raw, err := os.ReadFile("testdata/parity.json")
	if err != nil {
		t.Fatal(err)
	}
	var f parityFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// testdata/v6_parity.json is produced by running analyzeGlobalOutputs of
// ModelTrace static/fingerprint-core.js (commit 09a0ae5) under node on real
// reference answers from data/*_reference.jsonl plus synthetic cases.
type v6Case struct {
	Name    string `json:"name"`
	Source  string `json:"source"`
	Outputs []struct {
		Text          string `json:"text"`
		ExpectedCount int    `json:"expected_count"`
	} `json:"outputs"`
	Expected struct {
		Prediction            string               `json:"prediction"`
		Probability           float64              `json:"probability"`
		InLibraryProbability  float64              `json:"in_library_probability"`
		Decision              string               `json:"decision"`
		AcceptedModel         *string              `json:"accepted_model"`
		RejectReason          *string              `json:"reject_reason"`
		RejectReasonZh        *string              `json:"reject_reason_zh"`
		UnknownProbability    float64              `json:"unknown_probability"`
		RunnerUp              string               `json:"runner_up_candidate"`
		RivalDominanceRatio   float64              `json:"rival_dominance_ratio"`
		UnknownDominanceRatio float64              `json:"unknown_dominance_ratio"`
		FamilyPrediction      string               `json:"family_prediction"`
		FamilyProbability     float64              `json:"family_probability"`
		UsedOutputs           int                  `json:"used_outputs"`
		Results               map[string][]float64 `json:"results"`
	} `json:"expected"`
}

func loadV6Cases(t *testing.T) []v6Case {
	t.Helper()
	raw, err := os.ReadFile("testdata/v6_parity.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []v6Case `json:"cases"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) == 0 {
		t.Fatal("empty v6 fixture")
	}
	return f.Cases
}

func (c v6Case) outputs() []Output {
	out := make([]Output, len(c.Outputs))
	for i, o := range c.Outputs {
		out[i] = Output{Text: o.Text, ExpectedCount: o.ExpectedCount}
	}
	return out
}

// Float32-packed bank tensors and long reductions leave the Go and JS paths
// a few ULPs apart; probabilities agree far below any decision threshold.
const tolerance = 1e-7

func near(a, b float64) bool {
	return math.Abs(a-b) <= tolerance*math.Max(1, math.Abs(b))
}

func strOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func TestAnalyzeParityWithJS(t *testing.T) {
	for _, tc := range loadV6Cases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := Analyze(tc.outputs())
			if err != nil {
				t.Fatal(err)
			}
			want := tc.Expected
			if got.Prediction != want.Prediction {
				t.Fatalf("prediction = %s, want %s", got.Prediction, want.Prediction)
			}
			if got.Accepted != (want.Decision == "accept") || got.AcceptedModel != strOrEmpty(want.AcceptedModel) ||
				got.RejectReason != strOrEmpty(want.RejectReason) || got.RejectReasonZh != strOrEmpty(want.RejectReasonZh) {
				t.Errorf("decision = %v %q %q %q, want %s %q %q %q", got.Accepted, got.AcceptedModel, got.RejectReason, got.RejectReasonZh,
					want.Decision, strOrEmpty(want.AcceptedModel), strOrEmpty(want.RejectReason), strOrEmpty(want.RejectReasonZh))
			}
			if got.RunnerUp != want.RunnerUp || got.UsedOutputs != want.UsedOutputs || got.FamilyPrediction != want.FamilyPrediction {
				t.Errorf("runner/used/family = %s/%d/%s, want %s/%d/%s", got.RunnerUp, got.UsedOutputs, got.FamilyPrediction,
					want.RunnerUp, want.UsedOutputs, want.FamilyPrediction)
			}
			for _, pair := range [][3]any{
				{"probability", got.Probability, want.Probability},
				{"in_library", got.InLibraryProbability, want.InLibraryProbability},
				{"unknown", got.UnknownProbability, want.UnknownProbability},
				{"rival_ratio", got.RivalDominanceRatio, want.RivalDominanceRatio},
				{"unknown_ratio", got.UnknownDominanceRatio, want.UnknownDominanceRatio},
				{"family_probability", got.FamilyProbability, want.FamilyProbability},
			} {
				if !near(pair[1].(float64), pair[2].(float64)) {
					t.Errorf("%s = %.17g, want %.17g", pair[0], pair[1], pair[2])
				}
			}
			if len(got.Results) != len(want.Results) {
				t.Fatalf("results len = %d, want %d", len(got.Results), len(want.Results))
			}
			for _, r := range got.Results {
				w, ok := want.Results[r.Model]
				if !ok {
					t.Fatalf("unexpected model %s", r.Model)
				}
				g := []float64{r.Probability, r.InLibraryProbability, r.Score, r.ProfileSimilarity, r.ConditionalProbability}
				for i := range g {
					if !near(g[i], w[i]) {
						t.Errorf("%s field %d = %.17g, want %.17g", r.Model, i, g[i], w[i])
					}
				}
			}
		})
	}
}

func TestParseNumbersParityWithJS(t *testing.T) {
	for _, tc := range loadFixture(t).ParseNumbers {
		got := ParseNumbers(tc.Text)
		if !reflect.DeepEqual(got, tc.Numbers) {
			t.Errorf("ParseNumbers(%q) = %v, want %v", tc.Text, got, tc.Numbers)
		}
	}
}

func TestParseNumbersEdgeCases(t *testing.T) {
	cases := []struct {
		in   string
		want []int
	}{
		{"", []int{}},
		{"no digits", []int{}},
		{"1, 2, 3", []int{1, 2, 3}},
		{"0 356 5 355", []int{5, 355}},                   // out of range dropped, run not split
		{"007 0 000355", []int{7, 355}},                  // leading zeros
		{"1 2 x 3 4 5", []int{3, 4, 5}},                  // letter splits runs; longest wins
		{"1 2 x 3 4", []int{1, 2}},                       // tie keeps the earliest run
		{"1 2 é 3", []int{1, 2}},                         // non-ASCII letters split too
		{"1、2，3。4\n5;6 - 7", []int{1, 2, 3, 4, 5, 6, 7}}, // punctuation does not split
		{"1 2 中 3 4 5", []int{3, 4, 5}},                  // CJK is \p{L}
		{"１２ 3", []int{3}},                               // full-width digits are not \d
		{"123456789012345678901234567890 7", []int{7}},   // no overflow
		{"x 1 2", []int{1, 2}},                           // leading letters with empty run do not split
		{"-3 4.5", []int{3, 4, 5}},
	}
	for _, tc := range cases {
		got := ParseNumbers(tc.in)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ParseNumbers(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestMinimumNumbersFor(t *testing.T) {
	for expected, want := range map[int]int{0: 80, 100: 80, 145: 80, 146: 81, 292: 161, 332: 183} {
		if got := MinimumNumbersFor(expected); got != want {
			t.Errorf("MinimumNumbersFor(%d) = %d, want %d", expected, got, want)
		}
	}
}

func TestAnalyzeNoAcceptedOutput(t *testing.T) {
	_, err := Analyze([]Output{{Text: "1 2 3", ExpectedCount: 300}})
	if !errors.Is(err, ErrNoAcceptedOutput) {
		t.Fatalf("err = %v, want ErrNoAcceptedOutput", err)
	}
	if _, err := Analyze(nil); !errors.Is(err, ErrNoAcceptedOutput) {
		t.Fatalf("nil outputs: err = %v", err)
	}
}

func TestKnownModelsAndProbabilityOf(t *testing.T) {
	models := KnownModels()
	if len(models) != 22 || models[0] != "gpt-5.4" {
		t.Fatalf("KnownModels = %v", models)
	}
	a, err := Analyze(loadV6Cases(t)[0].outputs())
	if err != nil {
		t.Fatal(err)
	}
	total := a.UnknownProbability
	for _, m := range models {
		p, ok := ProbabilityOf(a, m)
		if !ok {
			t.Fatalf("ProbabilityOf(%s) missing", m)
		}
		total += p
	}
	if math.Abs(total-1) > 1e-9 {
		t.Errorf("known + unknown probabilities sum to %g", total)
	}
	if _, ok := ProbabilityOf(a, "nope"); ok {
		t.Error("unknown model reported")
	}
	if _, ok := ProbabilityOf(nil, models[0]); ok {
		t.Error("nil analysis reported")
	}
}

func TestAnalyzeOperatingPoints(t *testing.T) {
	outputs := loadV6Cases(t)[0].outputs()
	strict, err := AnalyzeWithOperatingPoint(outputs, "strict")
	if err != nil {
		t.Fatal(err)
	}
	if strict.OperatingPoint != "strict" || strict.Thresholds != OperatingPoints["strict"] {
		t.Errorf("strict preset not applied: %s %+v", strict.OperatingPoint, strict.Thresholds)
	}
	fallback, err := AnalyzeWithOperatingPoint(outputs, "bogus")
	if err != nil {
		t.Fatal(err)
	}
	if fallback.OperatingPoint != DefaultOperatingPoint {
		t.Errorf("unknown preset should fall back to default, got %s", fallback.OperatingPoint)
	}
}

func TestGenerateChallenges(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	cs := GenerateChallengesWithRand(MaxChallenges+10, rng)
	if len(cs) != MaxChallenges {
		t.Fatalf("len = %d, want %d", len(cs), MaxChallenges)
	}
	seen := map[int]bool{}
	ids := map[string]bool{}
	for i, c := range cs {
		if c.ExpectedCount < 308 || c.ExpectedCount > 342 || seen[c.ExpectedCount] {
			t.Fatalf("bad/duplicate length %d", c.ExpectedCount)
		}
		seen[c.ExpectedCount] = true
		prefix := "probe-" + strconv.Itoa(i+1) + "-"
		if !strings.HasPrefix(c.ID, prefix) || len(c.ID) != len(prefix)+14 || ids[c.ID] {
			t.Fatalf("bad id %q", c.ID)
		}
		ids[c.ID] = true
		if !strings.Contains(c.Prompt, " "+strconv.Itoa(c.ExpectedCount)+" 个") || !strings.Contains(c.Prompt, "355") ||
			!strings.HasSuffix(c.Prompt, challengeTail) || !strings.Contains(c.Prompt, "禁止调用或借助任何工具") {
			t.Fatalf("unexpected prompt %q", c.Prompt)
		}
	}

	a := GenerateChallengesWithRand(3, rand.New(rand.NewPCG(7, 7)))
	b := GenerateChallengesWithRand(3, rand.New(rand.NewPCG(7, 7)))
	if !reflect.DeepEqual(a, b) {
		t.Error("same seed should give identical challenges")
	}
	if got := GenerateChallenges(0); got != nil {
		t.Errorf("GenerateChallenges(0) = %v", got)
	}
	if got := GenerateChallenges(3); len(got) != 3 {
		t.Errorf("GenerateChallenges(3) len = %d", len(got))
	}
}
