// Package modeltrace adapts the vendored Dubias Go SDK to account quality probes.
// SDK and detector from github.com/Ikaleio/dubias at dbd87fdc57e20a7f4409e54f24009154968ee680.
// unified_bank.json retains built_at and only the model fields read by lmfpd/data.go.
package modeltrace

import (
	_ "embed"
	"github.com/Wei-Shaw/sub2api/internal/pkg/modeltrace/lmfpd"
	"sync"
)

//go:embed unified_bank.json
var metadata []byte

//go:embed shared_detector.bin
var weights []byte
var detector = sync.OnceValues(func() (*lmfpd.Detector, error) { return lmfpd.FromBytes(metadata, weights) })

func KnownModels() []string {
	d, err := detector()
	if err != nil {
		return nil
	}
	return d.ModelIDs()
}

type Output = lmfpd.Output
type Analysis = lmfpd.Analysis

func GenerateChallenges(n int) ([]lmfpd.Challenge, error) { return lmfpd.GenerateChallenges(n) }
func ParseNumbers(s string) []int                         { return lmfpd.ParseNumbers(s) }
func MinimumNumbersFor(n int) int                         { return lmfpd.MinimumNumbersFor(n) }
func Analyze(outputs []Output) (*Analysis, error) {
	d, err := detector()
	if err != nil {
		return nil, err
	}
	return d.Analyze(outputs, false)
}
