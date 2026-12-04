package kroko

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestKrokoCatalog(t *testing.T) {
	for id, expected := range map[string]string{
		"64":    defaultModel,
		"128":   "Kroko-IT-Community-128-L-Streaming-001.data",
		"pro32": "Kroko-IT-Pro-32-L-Streaming-001.data",
	} {
		model, err := ModelForID(id)
		if err != nil || model.ID != expected {
			t.Fatalf("%s: got %q, %v", id, model.ID, err)
		}
	}
	if len(catalog) != 25 {
		t.Fatalf("unexpected model count: %d", len(catalog))
	}
	if _, err := ModelForID("Kroko-JP-Community-64-L-Streaming-001.data"); err == nil {
		t.Fatal("listed an unpublished model")
	}
}

func TestKrokoDownloadAndCancel(t *testing.T) {
	base := t.TempDir()
	model, _ := ModelForID("64")
	var data bytes.Buffer
	header := []byte(`{"free":true}`)
	if err := binary.Write(&data, binary.LittleEndian, uint32(len(header))); err != nil {
		t.Fatal(err)
	}
	data.Write(header)
	data.WriteString("model payload")
	model.checksum = fmt.Sprintf("%x", sha256.Sum256(data.Bytes()))
	path := model.Path(base)
	downloaded := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(data.Bytes())
	}))
	defer downloaded.Close()
	if err := DownloadModel(context.Background(), downloaded.Client(), downloaded.URL, path, model, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if !model.Cached(base) {
		t.Fatal("a completed model was not cached")
	}

	cancelPath := filepath.Join(base, "cancel.data")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	waiting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}))
	defer waiting.Close()
	go func() { <-started; cancel() }()
	if err := DownloadModel(ctx, waiting.Client(), waiting.URL, cancelPath, model, func(int64, int64) {}); err == nil {
		t.Fatal("cancelled download succeeded")
	}
	if _, err := os.Stat(cancelPath); !os.IsNotExist(err) {
		t.Fatalf("partial model published: %v", err)
	}
}

func TestRejectedDownloadPreservesCachedArchive(t *testing.T) {
	model, _ := ModelForID("64")
	base := t.TempDir()
	path := model.Path(base)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte("previous verified archive")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	header := []byte(`{"free":true}`)
	if err := binary.Write(&data, binary.LittleEndian, uint32(len(header))); err != nil {
		t.Fatal(err)
	}
	data.Write(header)
	data.WriteString("incorrect model payload")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(data.Bytes()) }))
	defer server.Close()
	if err := DownloadModel(context.Background(), server.Client(), server.URL, path, model, nil); err == nil {
		t.Fatal("accepted an archive with the wrong SHA-256")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("replaced the existing archive: %q, %v", got, err)
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".kroko-*.download"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("left unfinished downloads: %v, %v", matches, err)
	}
}
