package kroko

import (
	"errors"
	"math"
	"strconv"
)

// SampleRate is the mono PCM rate expected by the local recognition server.
const SampleRate = 16000

// Config selects the model and the endpoint detection thresholds, in seconds.
type Config struct {
	Model                   string  `json:"model"`
	Rule1MinTrailingSilence float32 `json:"rule1MinTrailingSilence"`
	Rule2MinTrailingSilence float32 `json:"rule2MinTrailingSilence"`
	Rule3MinUtteranceLength float32 `json:"rule3MinUtteranceLength"`
}

// DefaultConfig supplies the portable application's initial Italian model.
func DefaultConfig() Config {
	return Config{
		Model:                   "64",
		Rule1MinTrailingSilence: 0.25,
		Rule2MinTrailingSilence: 0.125,
		Rule3MinUtteranceLength: 10,
	}
}

// Validate rejects unsupported models and non-finite or out-of-range timings.
func (cfg Config) Validate() error {
	for _, value := range []float32{cfg.Rule1MinTrailingSilence, cfg.Rule2MinTrailingSilence, cfg.Rule3MinUtteranceLength} {
		if value <= 0 || value > 120 || math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return errors.New("kroko.json: endpoint timing must be within (0, 120] seconds")
		}
	}
	_, err := ModelForID(cfg.Model)
	return err
}

// endpointArgs gives Community and Pro the same endpoint detection behavior.
func endpointArgs(cfg Config) []string {
	number := func(value float32) string { return strconv.FormatFloat(float64(value), 'f', -1, 32) }
	return []string{
		"--enable-endpoint=true",
		"--rule1-min-trailing-silence=" + number(cfg.Rule1MinTrailingSilence),
		"--rule2-min-trailing-silence=" + number(cfg.Rule2MinTrailingSilence),
		"--rule3-min-utterance-length=" + number(cfg.Rule3MinUtteranceLength),
	}
}
