package kroko

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	asr "github.com/bilo1967/dit-asrlib"
	"github.com/gorilla/websocket"
)

func TestRecognizerRunFlushAndReuse(t *testing.T) {
	process, serverResult := protocolServer(t, func(socket *websocket.Conn) error {
		kind, data, err := socket.ReadMessage()
		if err != nil {
			return err
		}
		if kind != websocket.BinaryMessage || len(data) != 4 ||
			math.Float32frombits(binary.LittleEndian.Uint32(data)) != -0.5 {
			return fmt.Errorf("unexpected audio frame %d %v", kind, data)
		}
		if err := socket.WriteMessage(websocket.TextMessage, []byte(`{"text":" Cia"}`)); err != nil {
			return err
		}
		kind, data, err = socket.ReadMessage()
		if err != nil {
			return err
		}
		if kind != websocket.TextMessage || string(data) != "Done" {
			return fmt.Errorf("unexpected end frame %d %q", kind, data)
		}
		if err := socket.WriteMessage(websocket.TextMessage, []byte(`{"text":" Ciao","is_final":true}`)); err != nil {
			return err
		}
		return socket.WriteMessage(websocket.TextMessage, []byte("Done!"))
	})
	r := &Recognizer{process: process}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for range 2 {
		audio := make(chan []float32, 1)
		audio <- []float32{-0.5}
		close(audio)
		var got []asr.Result
		if err := r.Run(ctx, audio, func(result asr.Result) { got = append(got, result) }); err != nil {
			t.Fatal(err)
		}
		want := []asr.Result{{Text: " Cia"}, {Text: " Ciao", Final: true}}
		if !slices.Equal(got, want) {
			t.Fatalf("got %+v; want %+v", got, want)
		}
		if err := awaitRun(t, serverResult); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRecognizerCancelWhileAudioIdle(t *testing.T) {
	connected := make(chan struct{})
	process, serverResult := protocolServer(t, func(socket *websocket.Conn) error {
		close(connected)
		_, _, err := socket.ReadMessage()
		if err == nil {
			return errors.New("expected client to close the connection")
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := &Recognizer{process: process}
	finished := make(chan error, 1)
	go func() { finished <- r.Run(ctx, nil, nil) }()
	select {
	case <-connected:
	case <-ctx.Done():
		t.Fatal("recognizer did not connect")
	}
	cancel()
	if err := awaitRun(t, finished); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if err := awaitRun(t, serverResult); err != nil {
		t.Fatal(err)
	}
}

func TestDecoderHotWords(t *testing.T) {
	negative := -0.5
	words, err := decoderHotWords(Options{
		HotWords: []asr.HotWord{
			{Phrase: "Unione Ciechi"},
			{Phrase: "Cechi", Bias: &negative},
		},
		Tokenizer: "greedy",
	})
	if err != nil {
		t.Fatal(err)
	}
	if words.Text != "Unione Ciechi\nCechi" || words.Boost != 1.5 ||
		words.Biases["Cechi"] != negative || words.EffectiveTokenization() != "greedy" {
		t.Fatalf("unexpected Kroko options: %+v", words)
	}
}
