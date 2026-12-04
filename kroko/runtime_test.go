package kroko

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	asr "github.com/bilo1967/dit-asrlib"
	"github.com/gorilla/websocket"
)

func TestCommunityRuntime(t *testing.T) {
	base := os.Getenv("DIT_ASRLIB_KROKO_SMOKE")
	if base == "" {
		t.Skip("set DIT_ASRLIB_KROKO_SMOKE to the portable package directory")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	model, err := ModelForID(defaultModel)
	if err != nil {
		t.Fatal(err)
	}
	if !model.Cached(base) {
		if err := DownloadModel(ctx, http.DefaultClient, model.URL(), model.Path(base), model, func(int64, int64) {}); err != nil {
			t.Fatal(err)
		}
	}
	recognizer, err := Open(ctx, Options{BaseDir: base})
	if err != nil {
		t.Fatal(err)
	}
	defer recognizer.Close()
	for session := 1; session <= 2; session++ {
		audio := make(chan []float32, 1)
		audio <- make([]float32, recognizer.SampleRate())
		close(audio)
		err := recognizer.Run(ctx, audio, func(asr.Result) {})
		if err != nil {
			t.Fatalf("session %d: %v", session, err)
		}
	}
	select {
	case <-recognizer.process.done:
		t.Fatal("the model server exited between or after sessions")
	default:
	}
}

func TestCommunityHotWordsRuntime(t *testing.T) {
	base := os.Getenv("DIT_ASRLIB_KROKO_SMOKE")
	if base == "" {
		t.Skip("set DIT_ASRLIB_KROKO_SMOKE to the portable package directory")
	}
	base, err := filepath.Abs(base)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	model, err := ModelForID(defaultModel)
	if err != nil {
		t.Fatal(err)
	}
	if !model.Cached(base) {
		if err := DownloadModel(ctx, http.DefaultClient, model.URL(), model.Path(base), model, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, method := range []string{"greedy", "dynamic"} {
		t.Run(method, func(t *testing.T) {
			words := HotWords{Text: "Giuseppe\nUnione Ciechi\nCechi\ncechi", Boost: 1.5, Tokenization: method,
				Biases: map[string]float64{"Unione Ciechi": 2, "Cechi": -0.5, "cechi": 0}}
			process, err := StartProcess(ctx, base, model, DefaultConfig(), "", words)
			if err != nil {
				t.Fatal(err)
			}
			// Close this decoder before the next method reuses the cached model.
			defer process.Close()
			status := process.HotWordsStatus()
			if status.Mode != "loaded" || status.Tokenization != method || status.VocabularySize == 0 || len(status.Entries) != 4 || status.Error != "" || status.VocabularyWarning != "" {
				t.Fatalf("runtime did not load the hotwords: %+v", status)
			}
			count := 0
			for i, score := range []float64{1.5, 2, -0.5, 0} {
				entry := status.Entries[i]
				if entry.Score != score || entry.Error != "" || entry.Disabled != (i == 3) || (len(entry.Sequences) == 0) != entry.Disabled {
					t.Fatalf("runtime did not retain the signed/inherited/disabled entry: %+v", entry)
				}
				count += len(entry.Sequences)
			}
			if status.Loaded == 0 || status.Loaded != count || status.Entries[0].Tokenization != method {
				t.Fatalf("decoder did not confirm every enabled sequence: %+v", status)
			}
			if method == "greedy" && len(status.Entries[0].Sequences) != 1 {
				t.Fatalf("greedy must load exactly one complete sequence for Giuseppe: %+v", status)
			}
			if err := exerciseRuntimeStream(ctx, process); err != nil {
				t.Fatalf("hotword decoder stream: %v", err)
			}
		})
	}

	if _, err := os.Stat(model.Path(base) + ".vocabulary.json"); err != nil {
		t.Fatalf("model vocabulary was not cached: %v", err)
	}
}

// exerciseRuntimeStream checks that a prepared decoder accepts audio and finalizes.
func exerciseRuntimeStream(ctx context.Context, process *Process) error {
	socket, err := process.connect(ctx)
	if err != nil {
		return err
	}
	defer socket.Close()
	_ = socket.SetReadDeadline(time.Now().Add(20 * time.Second))
	_ = socket.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := socket.WriteMessage(websocket.BinaryMessage, make([]byte, 16000*4)); err != nil {
		return err
	}
	if err := socket.WriteMessage(websocket.TextMessage, []byte("Done")); err != nil {
		return err
	}
	for {
		_, result, err := socket.ReadMessage()
		if err != nil {
			return err
		}
		if string(result) == "Done!" {
			return nil
		}
	}
}
