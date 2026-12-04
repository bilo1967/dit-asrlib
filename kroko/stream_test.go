package kroko

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// memoryStream provides the same cancellation behavior as the desktop stream.
type memoryStream struct {
	ctx       context.Context
	cancel    context.CancelFunc
	frames    chan []byte
	ready     chan struct{}
	readyOnce sync.Once
	mu        sync.Mutex
	packets   []map[string]any
}

func newMemoryStream(t *testing.T) *memoryStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &memoryStream{ctx: ctx, cancel: cancel, frames: make(chan []byte, 4), ready: make(chan struct{})}
}

func (s *memoryStream) Context() context.Context { return s.ctx }
func (s *memoryStream) Close() error             { s.cancel(); return nil }
func (s *memoryStream) Receive() ([]byte, error) {
	select {
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	case frame := <-s.frames:
		return frame, nil
	}
}
func (s *memoryStream) SendJSON(value any) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var packet map[string]any
	if err := json.Unmarshal(data, &packet); err != nil {
		return err
	}
	s.mu.Lock()
	s.packets = append(s.packets, packet)
	s.mu.Unlock()
	if packet["type"] == "ready" {
		s.readyOnce.Do(func() { close(s.ready) })
	}
	return nil
}

// readyFailureStream makes cancellation or a transport failure during startup deterministic.
type readyFailureStream struct {
	*memoryStream
	failure       error
	cancelAtReady bool
}

func (s *readyFailureStream) SendJSON(value any) error {
	if packet, ok := value.(map[string]any); ok && packet["type"] == "ready" {
		if s.cancelAtReady {
			s.cancel()
		}
		return s.failure
	}
	return s.memoryStream.SendJSON(value)
}

// protocolServer runs only the local WebSocket protocol, without model weights.
func protocolServer(t *testing.T, handler func(*websocket.Conn) error) (*Process, <-chan error) {
	t.Helper()
	result := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		socket, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			result <- err
			return
		}
		defer socket.Close()
		_ = socket.SetReadDeadline(time.Now().Add(5 * time.Second))
		_ = socket.SetWriteDeadline(time.Now().Add(5 * time.Second))
		result <- handler(socket)
	}))
	t.Cleanup(server.Close)
	return &Process{address: "ws" + strings.TrimPrefix(server.URL, "http")}, result
}

// awaitRun makes a blocked reader a deterministic regression failure.
func awaitRun(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("recognizer stream did not stop")
		return nil
	}
}

func TestRunAudioReportsServerFailureWhileMicrophoneIsIdle(t *testing.T) {
	process, serverResult := protocolServer(t, func(*websocket.Conn) error { return nil })
	stream := newMemoryStream(t)
	model, _ := ModelForID("64")
	result := make(chan error, 1)
	go func() { result <- RunAudio(stream, process, model, 0, Diagnostics{}) }()
	if err := awaitRun(t, result); err == nil {
		t.Fatal("server disconnect was silently ignored")
	}
	if err := awaitRun(t, serverResult); err != nil {
		t.Fatal(err)
	}
	if stream.Context().Err() == nil {
		t.Fatal("desktop input was not closed")
	}
	errorsSeen := 0
	for _, packet := range stream.packets {
		if packet["type"] == "error" {
			errorsSeen++
		}
	}
	if errorsSeen != 1 {
		t.Fatalf("got %d error packets; want one", errorsSeen)
	}
}

func TestRunAudioPreservesSamplesAndFinalWhitespace(t *testing.T) {
	process, serverResult := protocolServer(t, func(socket *websocket.Conn) error {
		kind, audio, err := socket.ReadMessage()
		if err != nil {
			return err
		}
		if kind != websocket.BinaryMessage || len(audio) != 20 {
			return fmt.Errorf("unexpected audio frame: kind=%d bytes=%d", kind, len(audio))
		}
		for i, want := range []float32{-1, -0.5, 0, 0.5, 32767.0 / 32768} {
			got := math.Float32frombits(binary.LittleEndian.Uint32(audio[i*4:]))
			if got != want {
				return fmt.Errorf("sample %d: got %v; want %v", i, got, want)
			}
		}
		if err := socket.WriteJSON(map[string]any{"text": " una parola ", "is_final": true}); err != nil {
			return err
		}
		kind, command, err := socket.ReadMessage()
		if err != nil {
			return err
		}
		if kind != websocket.TextMessage || string(command) != "Done" {
			return errors.New("missing graceful stop command")
		}
		return socket.WriteMessage(websocket.TextMessage, []byte("Done!"))
	})
	stream := newMemoryStream(t)
	pcm := make([]byte, 10)
	for i, value := range []int16{-32768, -16384, 0, 16384, 32767} {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(value))
	}
	stream.frames <- pcm
	stream.frames <- []byte{1}
	model, _ := ModelForID("64")
	var recorded string
	var rawEvent string
	diagnostics := Diagnostics{
		FinalSegment: func(raw string) error { recorded = raw; return nil },
		Record:       func(kind string, payload any) error { rawEvent = kind; return nil },
	}
	result := make(chan error, 1)
	go func() { result <- RunAudio(stream, process, model, 42, diagnostics) }()
	if err := awaitRun(t, result); err != nil {
		t.Fatal(err)
	}
	if err := awaitRun(t, serverResult); err != nil {
		t.Fatal(err)
	}
	if len(stream.packets) != 3 {
		t.Fatalf("unexpected packets: %#v", stream.packets)
	}
	if stream.packets[0]["type"] != "ready" || stream.packets[2]["type"] != "done" {
		t.Fatalf("unexpected packet order: %#v", stream.packets)
	}
	final := stream.packets[1]
	if final["type"] != "final" || final["text"] != " una parola " || final["tokenText"] != " una parola " {
		t.Fatalf("final boundaries were changed: %#v", final)
	}
	if recorded != " una parola " || rawEvent != "asr-final" {
		t.Fatalf("diagnostics changed: %q, %q", recorded, rawEvent)
	}
	if stream.Context().Err() == nil {
		t.Fatal("completed stream was not closed")
	}
}

func TestRunAudioCancellationClosesBothReaders(t *testing.T) {
	process, serverResult := protocolServer(t, func(socket *websocket.Conn) error {
		_, _, err := socket.ReadMessage()
		if err == nil {
			return errors.New("cancelled session unexpectedly sent audio")
		}
		return nil
	})
	stream := newMemoryStream(t)
	model, _ := ModelForID("64")
	result := make(chan error, 1)
	go func() { result <- RunAudio(stream, process, model, 0, Diagnostics{}) }()
	select {
	case <-stream.ready:
	case <-time.After(3 * time.Second):
		t.Fatal("stream never became ready")
	}
	_ = stream.Close()
	if err := awaitRun(t, result); err != nil {
		t.Fatalf("normal cancellation returned an error: %v", err)
	}
	if err := awaitRun(t, serverResult); err != nil {
		t.Fatal(err)
	}
	for _, packet := range stream.packets {
		if packet["type"] == "error" {
			t.Fatalf("cancellation emitted an error: %#v", packet)
		}
	}
}

func TestRunAudioReadyFailureDistinguishesCancellation(t *testing.T) {
	for _, test := range []struct {
		name    string
		cancel  bool
		failure error
	}{
		{"cancelled", true, context.Canceled},
		{"transport failure", false, errors.New("desktop transport unavailable")},
	} {
		t.Run(test.name, func(t *testing.T) {
			process, serverResult := protocolServer(t, func(socket *websocket.Conn) error {
				if _, _, err := socket.ReadMessage(); err == nil {
					return errors.New("failed startup unexpectedly sent audio")
				}
				return nil
			})
			stream := &readyFailureStream{memoryStream: newMemoryStream(t), failure: test.failure, cancelAtReady: test.cancel}
			model, _ := ModelForID("64")
			result := make(chan error, 1)
			go func() { result <- RunAudio(stream, process, model, 0, Diagnostics{}) }()
			err := awaitRun(t, result)
			if test.cancel && err != nil {
				t.Fatalf("normal cancellation returned an error: %v", err)
			}
			if !test.cancel && !errors.Is(err, test.failure) {
				t.Fatalf("transport failure was lost: got %v; want %v", err, test.failure)
			}
			if err := awaitRun(t, serverResult); err != nil {
				t.Fatal(err)
			}
			if stream.Context().Err() == nil {
				t.Fatal("desktop input was not closed")
			}
			wantErrors := 1
			if test.cancel {
				wantErrors = 0
			}
			if len(stream.packets) != wantErrors {
				t.Fatalf("unexpected error packets: %#v", stream.packets)
			}
			if wantErrors == 1 && (stream.packets[0]["type"] != "error" || stream.packets[0]["message"] != test.failure.Error()) {
				t.Fatalf("transport failure was not reported exactly once: %#v", stream.packets)
			}
		})
	}
}
