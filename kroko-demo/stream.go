package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	asr "github.com/bilo1967/dit-asrlib"
	"github.com/bilo1967/dit-asrlib/kroko"
	"github.com/bilo1967/dit-asrlib/voicecommands"
	"github.com/gorilla/websocket"
)

var upgrade = websocket.Upgrader{}

type packet struct {
	Type       string `json:"type"`
	Text       string `json:"text,omitempty"`
	Message    string `json:"message,omitempty"`
	Rate       int    `json:"rate,omitempty"`
	Downloaded int64  `json:"downloaded,omitempty"`
	Total      int64  `json:"total,omitempty"`
}

func (app *demo) stream(w http.ResponseWriter, r *http.Request) {
	select {
	case app.session <- struct{}{}:
		defer func() { <-app.session }()
	default:
		http.Error(w, "Una trascrizione è già attiva", http.StatusConflict)
		return
	}
	conn, err := upgrade.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(app.ctx)
	defer cancel()
	// Close the socket when the app stops, including during model loading.
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()
	conn.SetReadLimit(64 << 10)
	audio := make(chan []float32, 8)
	go readAudio(ctx, conn, audio, cancel)

	send := func(event packet) {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := conn.WriteJSON(event); err != nil {
			cancel()
		}
	}
	if err := app.recognize(ctx, audio, send); err != nil {
		if ctx.Err() == nil {
			send(packet{Type: "error", Message: err.Error()})
		}
		return
	}
	send(packet{Type: "done"})
}

func readAudio(ctx context.Context, conn *websocket.Conn, audio chan []float32, cancel context.CancelFunc) {
	input := audio
	defer cancel()
	defer func() {
		if input != nil {
			close(input)
		}
	}()
	for {
		kind, frame, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if kind == websocket.TextMessage && string(frame) == "stop" && input != nil {
			close(input)
			input = nil
			continue
		}
		if input == nil || kind != websocket.BinaryMessage || len(frame) == 0 || len(frame)%4 != 0 {
			return
		}
		samples := make([]float32, len(frame)/4)
		for i := range samples {
			sample := math.Float32frombits(binary.LittleEndian.Uint32(frame[i*4:]))
			if !(sample >= -1 && sample <= 1) {
				return
			}
			samples[i] = sample
		}
		select {
		case input <- samples:
		case <-ctx.Done():
			return
		}
	}
}

func (app *demo) recognize(ctx context.Context, audio <-chan []float32, send func(packet)) error {
	cfg, err := loadSettings(app.configDir)
	if err != nil {
		return err
	}
	model, err := kroko.ModelForID(cfg.prefs.Model)
	if err != nil {
		return err
	}
	opts := kroko.Options{
		BaseDir: app.base,
		Config:  cfg.params.Config,
		Runtime: cfg.params.RuntimeTuning,
		Key:     cfg.params.APIKey,
	}
	opts.Config.Model = model.ID
	if model.Pro && opts.Key == "" {
		return errors.New("inserisci la chiave Pro in parameters.json")
	}
	if cfg.words.Language == "" || cfg.words.Language == model.Language {
		opts.HotWords, err = decoderWords(cfg.words.HotWords)
		if err != nil {
			return err
		}
		opts.HotWordBoost = cfg.words.Boost
		opts.Tokenizer = cfg.words.Tokenization
	}

	encoded, err := json.Marshal(opts)
	if err != nil {
		return err
	}
	if app.engine == nil || app.options != string(encoded) {
		app.closeEngine()
		if !model.Cached(app.base) {
			if err := kroko.DownloadModel(ctx, http.DefaultClient, model.URL(), model.Path(app.base), model, func(received, total int64) {
				send(packet{Type: "download", Downloaded: received, Total: total})
			}); err != nil {
				return fmt.Errorf("scaricamento del modello: %w", err)
			}
		}
		send(packet{Type: "loading"})
		if err := app.openEngine(ctx, opts, string(encoded)); err != nil {
			return err
		}
	}
	send(packet{Type: "ready", Rate: app.engine.SampleRate()})
	replacer := voicecommands.New(cfg.commands)
	err = app.engine.Run(ctx, audio, func(result asr.Result) {
		event := packet{Type: "partial", Text: replacer.Replace(result.Text)}
		if result.Final {
			event.Type = "final"
		}
		send(event)
	})
	if err != nil && ctx.Err() == nil {
		app.closeEngine()
	}
	return err
}

func (app *demo) openEngine(session context.Context, opts kroko.Options, fingerprint string) error {
	// Aborting startup cancels Open. Once loaded, the model lives with the demo.
	lifetime, cancel := context.WithCancel(app.ctx)
	stop := context.AfterFunc(session, cancel)
	engine, err := kroko.Open(lifetime, opts)
	detached := stop()
	if err != nil {
		cancel()
		return err
	}
	if !detached {
		engine.Close()
		cancel()
		return session.Err()
	}
	app.engine = engine
	app.options = fingerprint
	app.cancelEngine = cancel
	return nil
}

func (app *demo) closeEngine() {
	if app.engine != nil {
		app.cancelEngine()
		app.engine.Close()
		app.engine = nil
		app.options = ""
	}
}
