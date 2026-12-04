package kroko

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const maxKrokoTokenTableBytes = 16 << 20

type modelVocabulary struct {
	Size   int64  `json:"size"`
	MTime  int64  `json:"mtime"`
	SHA256 string `json:"sha256"`
	Tokens string `json:"tokens"`
}

// loadModelVocabulary reuses a model-specific cache or extracts its token table.
func loadModelVocabulary(ctx context.Context, model Model, base, runtime, key string) (map[string]int, error) {
	modelPath := model.Path(base)
	file, err := os.Open(modelPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	cachePath := modelPath + ".vocabulary.json"
	if raw, err := os.ReadFile(cachePath); err == nil && len(raw) <= 2*maxKrokoTokenTableBytes {
		var cache modelVocabulary
		if json.Unmarshal(raw, &cache) == nil && cache.Size == info.Size() &&
			cache.MTime == info.ModTime().UnixNano() && len(cache.SHA256) == sha256.Size*2 &&
			(model.checksum == "" || cache.SHA256 == model.checksum) {
			if tokens, err := parseKrokoTokens(cache.Tokens); err == nil {
				return tokens, nil
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var raw []byte
	if model.Pro {
		if runtime == "" {
			return nil, errors.New("Il runtime Kroko installato non può esportare il vocabolario Pro.")
		}
		raw, err = exportLicensedTokens(ctx, runtime, modelPath, key)
	} else {
		raw, err = readCommunityTokens(file, info.Size())
	}
	if err != nil {
		return nil, err
	}
	tokens, err := parseKrokoTokens(string(raw))
	if err != nil {
		return nil, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	hash := sha256.New()
	buffer := make([]byte, 256<<10)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := file.Read(buffer)
		hash.Write(buffer[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	current, err := os.Stat(modelPath)
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, current) || current.Size() != info.Size() || !current.ModTime().Equal(info.ModTime()) {
		return nil, errors.New("Il modello Kroko è cambiato durante l'estrazione del vocabolario")
	}
	cache := modelVocabulary{Size: info.Size(), MTime: info.ModTime().UnixNano(),
		SHA256: hex.EncodeToString(hash.Sum(nil)), Tokens: string(raw)}
	if model.checksum != "" && cache.SHA256 != model.checksum {
		return nil, errors.New("SHA-256 del modello Kroko non valido durante l'estrazione del vocabolario")
	}
	data, err := json.Marshal(cache)
	if err != nil {
		return nil, err
	}
	if err := writeVocabularyCache(cachePath, data); err != nil {
		return tokens, fmt.Errorf("Salvataggio del vocabolario Kroko: %w", err)
	}
	return tokens, nil
}

// readCommunityTokens skips the model payloads and reads the unencrypted token block.
func readCommunityTokens(file io.ReadSeeker, fileSize int64) ([]byte, error) {
	var header uint32
	if err := binary.Read(file, binary.LittleEndian, &header); err != nil {
		return nil, err
	}
	if header == 0 || header > 1<<20 || int64(header) > fileSize-4 {
		return nil, errors.New("Dimensione dell'intestazione Kroko non valida")
	}
	if _, err := file.Seek(int64(header), io.SeekCurrent); err != nil {
		return nil, err
	}
	position := int64(header) + 4
	for _, block := range []string{"encoder", "decoder", "joiner", "tokens"} {
		var length uint32
		if err := binary.Read(file, binary.LittleEndian, &length); err != nil {
			return nil, err
		}
		position += 4
		if length == 0 || int64(length) > fileSize-position {
			return nil, fmt.Errorf("Blocco Kroko %s non valido", block)
		}
		if block == "tokens" {
			if length > maxKrokoTokenTableBytes {
				return nil, errors.New("Il vocabolario Kroko supera il limite di dimensione")
			}
			tokens := make([]byte, length)
			_, err := io.ReadFull(file, tokens)
			return tokens, err
		}
		position += int64(length)
		if _, err := file.Seek(int64(length), io.SeekCurrent); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("Vocabolario Kroko mancante")
}

// exportLicensedTokens uses the licensed runtime loader without exposing the Pro key.
func exportLicensedTokens(ctx context.Context, runtime, model, key string) ([]byte, error) {
	file, err := os.CreateTemp(filepath.Dir(model), ".kroko-tokens-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	if err := file.Close(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, runtime, "--model="+model,
		"--print-args=false", "--key="+key, "--export-tokens="+file.Name())
	command.Dir = filepath.Dir(runtime)
	hideConsole(command)
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("Kroko non ha esportato il vocabolario Pro. Verifica il runtime e la chiave Pro.")
	}
	info, err := os.Stat(file.Name())
	if err != nil {
		return nil, err
	}
	if info.Size() == 0 || info.Size() > maxKrokoTokenTableBytes {
		return nil, errors.New("Kroko ha restituito un vocabolario di dimensione non valida")
	}
	return os.ReadFile(file.Name())
}

// parseKrokoTokens rejects malformed tables and ambiguous symbol/ID mappings.
func parseKrokoTokens(raw string) (map[string]int, error) {
	if len(raw) == 0 || len(raw) > maxKrokoTokenTableBytes || !utf8.ValidString(raw) {
		return nil, errors.New("Vocabolario Kroko non valido")
	}
	tokens := make(map[string]int)
	ids := make(map[int]bool)
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.Fields(line)
		if len(parts) == 0 {
			continue
		}
		if len(parts) != 2 {
			return nil, errors.New("Riga non valida nel vocabolario Kroko")
		}
		id, err := strconv.Atoi(parts[1])
		_, duplicate := tokens[parts[0]]
		if err != nil || id < 0 || duplicate || ids[id] {
			return nil, errors.New("ID token Kroko non valido o duplicato")
		}
		tokens[parts[0]] = id
		ids[id] = true
	}
	if len(tokens) == 0 {
		return nil, errors.New("Vocabolario Kroko vuoto")
	}
	return tokens, nil
}

// writeVocabularyCache publishes only a completely written cache file.
func writeVocabularyCache(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".kroko-vocabulary-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
