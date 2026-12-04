package kroko

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	asr "github.com/bilo1967/dit-asrlib"
	"github.com/gorilla/websocket"
)

// Stream is the desktop transport used for PCM16 audio and recognizer packets.
// Close must cancel Context and unblock Receive and SendJSON.
type Stream interface {
	Context() context.Context
	Receive() ([]byte, error)
	SendJSON(any) error
	Close() error
}

// Diagnostics optionally records exact recognizer output. The callbacks run on
// the result reader; recording failures do not interrupt live subtitling.
type Diagnostics struct {
	Record       func(kind string, payload any) error
	FinalSegment func(raw string) error
}

// audioFrame carries a receive result to the bidirectional stream coordinator.
type audioFrame struct {
	data []byte
	err  error
}

// RunAudio bridges mono PCM16 to Kroko's float32 WebSocket protocol. It owns
// conn until return, emits any error once before closing both transports, and
// waits for its readers to exit. The caller must not send a second error packet.
// A one-byte {1} frame requests a final result followed by the "done" packet.
func RunAudio(conn Stream, process *Process, model Model, loadMs int64, diagnostics Diagnostics) (runErr error) {
	ctx, cancel := context.WithCancel(conn.Context())
	var socket *websocket.Conn
	var readers sync.WaitGroup
	defer func() {
		// Receive can observe the parent's cancellation before it reaches ctx.
		// Check before our own Close, which also cancels a still-active stream.
		if conn.Context().Err() != nil {
			runErr = nil
		} else if runErr != nil {
			_ = conn.SendJSON(map[string]string{"type": "error", "message": runErr.Error()})
		}
		cancel()
		_ = conn.Close()
		if socket != nil {
			_ = socket.Close()
		}
		readers.Wait()
	}()
	var err error
	socket, err = process.connect(ctx)
	if err != nil {
		return fmt.Errorf("connecting to local Kroko: %w", err)
	}
	if err := conn.SendJSON(map[string]any{"type": "ready", "model": model.Label, "language": model.Language, "loadMs": loadMs}); err != nil {
		return err
	}

	frames := make(chan audioFrame)
	results := make(chan error, 1)
	readers.Add(2)
	go func() {
		defer readers.Done()
		for {
			data, err := conn.Receive()
			select {
			case frames <- audioFrame{data: data, err: err}:
			case <-ctx.Done():
				return
			}
			if err != nil || isStopFrame(data) {
				return
			}
		}
	}()
	go func() {
		defer readers.Done()
		results <- readResults(socket, conn, diagnostics)
	}()

	var audio []byte
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-results:
			if ctx.Err() != nil {
				return nil
			}
			if err == nil {
				return errors.New("Kroko ended the stream before the stop request")
			}
			return fmt.Errorf("reading Kroko results: %w", err)
		case frame := <-frames:
			if frame.err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return frame.err
			}
			if isStopFrame(frame.data) {
				return finishStream(ctx, socket, conn, results)
			}
			if len(frame.data) == 0 || len(frame.data)%2 != 0 {
				continue
			}
			audio = pcm16ToFloat32(audio, frame.data)
			if err := writeNativeFrame(socket, websocket.BinaryMessage, audio); err != nil {
				return err
			}
		}
	}
}

// isStopFrame distinguishes the control marker from even-sized PCM16 frames.
func isStopFrame(frame []byte) bool { return len(frame) == 1 && frame[0] == 1 }

// pcm16ToFloat32 reuses the output buffer after each synchronous socket write.
func pcm16ToFloat32(audio, frame []byte) []byte {
	size := len(frame) * 2
	if cap(audio) < size {
		audio = make([]byte, size)
	} else {
		audio = audio[:size]
	}
	for index := 0; index < len(frame)/2; index++ {
		sample := float32(int16(binary.LittleEndian.Uint16(frame[index*2:]))) / 32768
		binary.LittleEndian.PutUint32(audio[index*4:], math.Float32bits(sample))
	}
	return audio
}

// readResults adapts native results to the existing desktop transport.
func readResults(socket *websocket.Conn, conn Stream, diagnostics Diagnostics) error {
	return readNativeResults(socket, func(result asr.Result) error {
		packet := map[string]string{"type": "interim", "text": result.Text}
		if result.Final {
			packet["type"] = "final"
			// Leading whitespace distinguishes word boundaries from split words.
			packet["tokenText"] = result.Text
			if diagnostics.FinalSegment != nil {
				_ = diagnostics.FinalSegment(result.Text)
			}
		}
		if diagnostics.Record != nil && result.Text != "" {
			_ = diagnostics.Record("asr-"+packet["type"], map[string]any{"raw": result.Text})
		}
		return conn.SendJSON(packet)
	})
}

// readNativeResults preserves significant whitespace in Kroko token text.
func readNativeResults(socket *websocket.Conn, emit func(asr.Result) error) error {
	for {
		_, message, err := socket.ReadMessage()
		if err != nil {
			return err
		}
		if string(message) == "Done!" {
			return nil
		}
		var native struct {
			Text    string `json:"text"`
			Type    string `json:"type"`
			IsFinal bool   `json:"is_final"`
		}
		if json.Unmarshal(message, &native) != nil {
			continue
		}
		result := asr.Result{Text: native.Text, Final: native.IsFinal || native.Type == "final"}
		if result.Final && result.Text == "" {
			continue
		}
		if err := emit(result); err != nil {
			return err
		}
	}
}

func writeNativeFrame(socket *websocket.Conn, kind int, frame []byte) error {
	_ = socket.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return socket.WriteMessage(kind, frame)
}

// finishStream asks Kroko to flush pending recognition and bounds the wait.
func finishStream(ctx context.Context, socket *websocket.Conn, conn Stream, results <-chan error) error {
	if err := writeNativeFrame(socket, websocket.TextMessage, []byte("Done")); err != nil {
		return err
	}
	timer := time.NewTimer(6 * time.Second)
	defer timer.Stop()
	select {
	case err := <-results:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		return nil
	case <-timer.C:
		return errors.New("Kroko did not finish the current stream")
	}
	return conn.SendJSON(map[string]string{"type": "done"})
}
