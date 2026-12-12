package modeltrace

import (
	"encoding/json"
	"os"
	"testing"
)

func TestDubias(t *testing.T) {
	// First three samples of the first Dubias unified_reference.jsonl record.
	b, err := os.ReadFile("testdata/haiku.json")
	if err != nil {
		t.Fatal(err)
	}
	var outputs []Output
	if err = json.Unmarshal(b, &outputs); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 3; n++ {
		a, err := Analyze(outputs[:n])
		if err != nil {
			t.Fatal(err)
		}
		if a.UsedOutputs != n || (a.Probability != nil) != (n == 3) || a.Prediction != "claude-haiku-4.5" {
			t.Fatalf("%d: %s %s %v", n, a.Decision, a.Prediction, a.Probability)
		}
	}
	ch, err := GenerateChallenges(3)
	if err != nil || len(ch) != 3 {
		t.Fatal(ch, err)
	}
}
