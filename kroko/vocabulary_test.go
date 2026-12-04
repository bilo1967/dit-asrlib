package kroko

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeVocabularyFixture creates the same length-prefixed container as Community.
func writeVocabularyFixture(t *testing.T, model Model, base, tokens string) []byte {
	t.Helper()
	path := model.Path(base)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	for _, block := range []string{`{"free":true}`, "encoder", "decoder", "joiner", tokens} {
		if err := binary.Write(&archive, binary.LittleEndian, uint32(len(block))); err != nil {
			t.Fatal(err)
		}
		archive.WriteString(block)
	}
	if err := os.WriteFile(path, archive.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func TestCommunityVocabularyCache(t *testing.T) {
	base := t.TempDir()
	model := Model{ID: "test.data"}
	path := model.Path(base)
	load := func(want string) {
		t.Helper()
		tokens, err := loadModelVocabulary(context.Background(), model, base, "", "")
		if got := tokens[want]; err != nil || got != 1 || len(tokens) != 2 {
			t.Fatalf("expected %q in vocabulary, got %v, %v", want, tokens, err)
		}
	}
	data := writeVocabularyFixture(t, model, base, "<blk> 0\n▁A 1\n")
	model.checksum = fmt.Sprintf("%x", sha256.Sum256(data))
	load("▁A")
	first, err := os.Stat(path + ".vocabulary.json")
	if err != nil {
		t.Fatal(err)
	}
	load("▁A")
	again, err := os.Stat(path + ".vocabulary.json")
	if err != nil || !os.SameFile(first, again) {
		t.Fatalf("cached vocabulary was not reused: %v", err)
	}
	data = writeVocabularyFixture(t, model, base, "<blk> 0\n▁B 1\n")
	model.checksum = fmt.Sprintf("%x", sha256.Sum256(data))
	later := time.Now().Add(time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	load("▁B")
	if err := os.WriteFile(path+".vocabulary.json", []byte("broken cache"), 0600); err != nil {
		t.Fatal(err)
	}
	load("▁B")
	model.checksum = "wrong checksum"
	if _, err := loadModelVocabulary(context.Background(), model, base, "", ""); err == nil {
		t.Fatal("accepted an archive that does not match the catalog checksum")
	}
	writeVocabularyFixture(t, model, base, "<blk> 0\n▁B 0\n")
	if _, err := loadModelVocabulary(context.Background(), model, base, "", ""); err == nil {
		t.Fatal("accepted duplicate token ID")
	}
}

func TestVocabularyCancellationAndCorruptTables(t *testing.T) {
	base := t.TempDir()
	model := Model{ID: "test.data"}
	data := writeVocabularyFixture(t, model, base, "<blk> 0\n▁A 1\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := loadModelVocabulary(ctx, model, base, "", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled extraction returned %v", err)
	}
	if _, err := os.Stat(model.Path(base) + ".vocabulary.json"); !os.IsNotExist(err) {
		t.Fatalf("cancelled extraction published a cache: %v", err)
	}
	for _, raw := range []string{"", "▁A nope", "▁A -1", "▁A 1\n▁B 1", "▁A 1\n▁A 2", "▁A 1 extra", string([]byte{0xff})} {
		if _, err := parseKrokoTokens(raw); err == nil {
			t.Errorf("accepted corrupt token table %q", raw)
		}
	}
	for _, corrupt := range [][]byte{nil, {0, 0, 0, 0}, data[:len(data)-1]} {
		if _, err := readCommunityTokens(bytes.NewReader(corrupt), int64(len(corrupt))); err == nil {
			t.Errorf("accepted a truncated or invalid container of %d bytes", len(corrupt))
		}
	}
}
