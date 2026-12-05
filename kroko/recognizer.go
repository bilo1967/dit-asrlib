package kroko

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	asr "github.com/bilo1967/dit-asrlib"
	"github.com/gorilla/websocket"
)

// Options configures a local runtime and a model already present in its cache.
// Use DefaultConfig for the Italian Community model and standard endpointing.
type Options struct {
	BaseDir      string
	Config       Config
	Runtime      RuntimeTuning
	Key          string
	HotWords     []asr.HotWord
	HotWordBoost float64 // Zero selects the Kroko default.
	Tokenizer    string  // Empty selects the Kroko default.
}

// Recognizer keeps one local server available for successive streams.
type Recognizer struct {
	process *Process
	runMu   sync.Mutex
}

var _ asr.Recognizer = (*Recognizer)(nil)

// Open loads the selected cached model. ctx controls the recognizer's lifetime.
func Open(ctx context.Context, opts Options) (*Recognizer, error) {
	base, err := filepath.Abs(opts.BaseDir)
	if err != nil {
		return nil, err
	}
	cfg := opts.Config
	if cfg == (Config{}) {
		cfg = DefaultConfig()
	}
	model, err := ModelForID(cfg.Model)
	if err != nil {
		return nil, err
	}
	words, err := decoderHotWords(opts)
	if err != nil {
		return nil, err
	}
	process, err := startProcess(ctx, base, model, cfg, opts.Key, opts.Runtime, words)
	if err != nil {
		return nil, err
	}
	if len(opts.HotWords) != 0 && !process.supportsHotWords {
		process.Close()
		return nil, fmt.Errorf("Kroko hotwords: %w", asr.ErrUnsupportedFeature)
	}
	status := process.HotWordsStatus()
	if status.Error != "" {
		process.Close()
		return nil, errors.New(status.Error)
	}
	for _, entry := range status.Entries {
		if entry.Error != "" {
			process.Close()
			return nil, fmt.Errorf("Kroko hotword %q: %s", entry.Phrase, entry.Error)
		}
	}
	return &Recognizer{process: process}, nil
}

func decoderHotWords(opts Options) (HotWords, error) {
	words := DefaultHotWords()
	if opts.HotWordBoost != 0 {
		words.Boost = opts.HotWordBoost
	}
	words.Tokenization = opts.Tokenizer
	phrases := make([]string, 0, len(opts.HotWords))
	words.Biases = make(map[string]float64)
	seen := make(map[string]bool)
	for _, entry := range opts.HotWords {
		if strings.ContainsAny(entry.Phrase, "\r\n") || !utf8.ValidString(entry.Phrase) {
			return HotWords{}, fmt.Errorf("invalid Kroko hotword %q", entry.Phrase)
		}
		phrase := NormalizeHotWordPhrase(entry.Phrase)
		if phrase == "" || seen[phrase] {
			return HotWords{}, fmt.Errorf("empty or duplicate Kroko hotword %q", entry.Phrase)
		}
		seen[phrase] = true
		phrases = append(phrases, phrase)
		if entry.Bias != nil {
			words.Biases[phrase] = *entry.Bias
		}
	}
	words.Text = strings.Join(phrases, "\n")
	if err := words.Validate(); err != nil {
		return HotWords{}, err
	}
	return words, nil
}

// SampleRate reports the 16 kHz rate expected by Kroko.
func (*Recognizer) SampleRate() int { return SampleRate }

// Capabilities reports features of the installed runtime.
func (r *Recognizer) Capabilities() asr.Capabilities {
	supported := r.process.supportsHotWords
	return asr.Capabilities{HotWords: supported, PerPhraseBias: supported}
}

// HotWordsStatus returns the Kroko-specific tokenization and decoder report.
func (r *Recognizer) HotWordsStatus() HotWordsStatus { return r.process.HotWordsStatus() }

// Close terminates the local model server.
func (r *Recognizer) Close() { r.process.Close() }

// Run starts a fresh WebSocket stream on the loaded server.
func (r *Recognizer) Run(ctx context.Context, audio <-chan []float32, onResult func(asr.Result)) (runErr error) {
	if !r.runMu.TryLock() {
		return errors.New("Kroko already has an active stream")
	}
	defer r.runMu.Unlock()
	socket, err := r.process.connect(ctx)
	if err != nil {
		return fmt.Errorf("connecting to local Kroko: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	stopClose := context.AfterFunc(ctx, func() { _ = socket.Close() })
	updates := make(chan asr.Result)
	done := make(chan struct{})
	var readErr error
	go func() {
		defer close(done)
		readErr = readNativeResults(socket, func(result asr.Result) error {
			select {
			case updates <- result:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	defer func() {
		if ctx.Err() != nil {
			runErr = ctx.Err()
		}
		cancel()
		stopClose()
		_ = socket.Close()
		<-done
	}()

	var samples []byte
	var flushTimer *time.Timer
	var flushDeadline <-chan time.Time
	defer func() {
		if flushTimer != nil {
			flushTimer.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case result := <-updates:
			if onResult != nil {
				onResult(result)
			}
		case <-done:
			if readErr != nil {
				return fmt.Errorf("reading Kroko results: %w", readErr)
			}
			if flushTimer == nil {
				return errors.New("Kroko ended the stream before the stop request")
			}
			return nil
		case <-flushDeadline:
			return errors.New("Kroko did not finish the current stream")
		case chunk, ok := <-audio:
			if !ok {
				audio = nil
				if err := writeNativeFrame(socket, websocket.TextMessage, []byte("Done")); err != nil {
					return err
				}
				flushTimer = time.NewTimer(6 * time.Second)
				flushDeadline = flushTimer.C
				continue
			}
			if len(chunk) == 0 {
				continue
			}
			samples = float32Frame(samples, chunk)
			if err := writeNativeFrame(socket, websocket.BinaryMessage, samples); err != nil {
				return err
			}
		}
	}
}

func float32Frame(dst []byte, samples []float32) []byte {
	size := len(samples) * 4
	if cap(dst) < size {
		dst = make([]byte, size)
	} else {
		dst = dst[:size]
	}
	for i, sample := range samples {
		binary.LittleEndian.PutUint32(dst[i*4:], math.Float32bits(sample))
	}
	return dst
}
