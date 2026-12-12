package service

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/binary"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
)

const AstraAudioExtraKey = "gpt_63_astra_audio_input"
const astraModel = "gpt-6.3-astra"
const audioRoutePrefix = "astra_audio:"

// English digits generated offline with ffmpeg flite, mono signed PCM16 at 16 kHz.
//
//go:embed astra_audio/*.pcm
var spokenDigits embed.FS

func astraChallenge() (string, string) {
	var answer strings.Builder
	wav := make([]byte, 44)
	for _, n := range rand.Perm(9)[:5] {
		digit := string(rune('1' + n))
		answer.WriteString(digit)
		pcm, err := spokenDigits.ReadFile("astra_audio/" + digit + ".pcm")
		if err != nil {
			return "", ""
		}
		wav = append(wav, pcm...)
	}
	copy(wav, "RIFF")
	copy(wav[8:], "WAVEfmt ")
	copy(wav[36:], "data")
	for offset, value := range map[int]int{4: len(wav) - 8, 16: 16, 20: 1 | (1 << 16), 24: 16000, 28: 32000, 32: 2 | (16 << 16), 40: len(wav) - 44} {
		binary.LittleEndian.PutUint32(wav[offset:], uint32(value))
	}
	return answer.String(), "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(wav)
}

func (s *AccountQualityService) probeAstraAudio(ctx context.Context, id int64, model string) string {
	expected, url := astraChallenge()
	if expected == "" {
		return "unknown"
	}
	sample, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	run := s.accountTestSvc.RunProbeRequest(sample, id, model, AccountProbeRequest{Prompt: "Transcribe the audio", RawInput: []map[string]any{{"role": "user", "content": []map[string]any{
		{"type": "input_text", "text": "Transcribe the five spoken digits. Reply with digits only, or NONE if you cannot hear audio."},
		{"type": "input_audio", "audio_url": url},
	}}}})
	if run.ErrorMessage != "" || strings.TrimSpace(run.Text) == "" {
		return "unknown"
	}
	ok := strings.Join(strings.Fields(run.Text), "") == expected
	if !ok && !strings.EqualFold(strings.TrimSpace(run.Text), "NONE") {
		return "inconclusive"
	}
	if ctx.Value(qualityEventSinkKey{}) == nil && id > 0 && s.accountRepo != nil {
		if err := s.accountRepo.UpdateExtra(ctx, id, map[string]any{AstraAudioExtraKey: ok}); err != nil {
			return "save_failed"
		}
	}
	if ok {
		return "supported"
	}
	return "unsupported"
}

func isAstra63(model string) bool { return openai.GPT63ModelID(model) == astraModel }

// AstraAudioRoute uses the mapped model again during account selection.
func AstraAudioRoute(body []byte, model string, fallback OpenAIEndpointCapability) OpenAIEndpointCapability {
	if !isAstra63(model) {
		return fallback
	}
	found := false
	gjson.GetBytes(body, "input").ForEach(func(_, item gjson.Result) bool {
		found = item.Get("type").Str == "input_audio" || item.Get(`content.#(type=="input_audio")`).Exists() || item.Get(`output.#(type=="input_audio")`).Exists()
		return !found
	})
	if found {
		return OpenAIEndpointCapability(audioRoutePrefix + model)
	}
	return fallback
}
