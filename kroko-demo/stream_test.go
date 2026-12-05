package main

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bilo1967/dit-asrlib/kroko"
	"github.com/gorilla/websocket"
)

func TestPackagedDemoStream(t *testing.T) {
	base := os.Getenv("DIT_ASRLIB_KROKO_SMOKE")
	if base == "" {
		t.Skip("set DIT_ASRLIB_KROKO_SMOKE to an extracted test package")
	}
	demo, err := startDemo(base, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer demo.close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	url := "ws" + strings.TrimPrefix(demo.url, "http") + "/api/stream"
	headers := http.Header{"Origin": []string{demo.url}}
	conn, response, err := websocket.DefaultDialer.DialContext(ctx, url, headers)
	if err != nil {
		if response != nil {
			response.Body.Close()
		}
		t.Fatal(err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetReadDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	for {
		var event packet
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatal(err)
		}
		if event.Type == "error" {
			t.Fatal(event.Message)
		}
		if event.Type == "ready" {
			if event.Rate != kroko.SampleRate {
				t.Fatalf("sample rate = %d, want %d", event.Rate, kroko.SampleRate)
			}
			break
		}
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, make([]byte, kroko.SampleRate*4)); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("stop")); err != nil {
		t.Fatal(err)
	}
	for {
		var event packet
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatal(err)
		}
		switch event.Type {
		case "done":
			return
		case "error":
			t.Fatal(event.Message)
		}
	}
}
