// Package asr defines the audio and result contract shared by speech recognizers.
package asr

import (
	"context"
	"errors"
)

// ErrUnsupportedFeature indicates that a recognizer cannot apply an option.
var ErrUnsupportedFeature = errors.New("ASR feature is unsupported")

// Result is an update for the current segment. A partial replaces the previous
// partial. A final ends the segment. Text preserves the engine's whitespace.
type Result struct {
	Text  string
	Final bool
}

// HotWord supplies a phrase to the decoder. A nil Bias selects the backend's
// default. Explicit scores, including zero and negative values, are optional
// capabilities with backend-specific units.
type HotWord struct {
	Phrase string
	Bias   *float64
}

// Capabilities describes optional decoder features.
type Capabilities struct {
	HotWords      bool
	PerPhraseBias bool
}

// Recognizer is a loaded model. Reuse it for successive streams of audio.
type Recognizer interface {
	// SampleRate is the required input rate in Hz.
	SampleRate() int
	Capabilities() Capabilities

	// Run receives mono float32 PCM in [-1, 1]. Sending a chunk transfers
	// ownership of its samples. Closing audio flushes the remaining results.
	// Cancel ctx to abandon the stream. An audio producer should stop sending
	// when Run returns or ctx is canceled.
	// Results are delivered serially before Run returns. The callback may be
	// nil and should return promptly. Only one Run may be active at a time.
	Run(ctx context.Context, audio <-chan []float32, onResult func(Result)) error

	// Close releases the model and interrupts active recognition.
	Close()
}
