package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	asr "github.com/bilo1967/dit-asrlib"
	"github.com/bilo1967/dit-asrlib/kroko"
	"github.com/bilo1967/dit-asrlib/voicecommands"
)

//go:embed config/*.json web/*
var assets embed.FS

const maxConfigBytes = 256 << 10

type preferences struct {
	Microphone string `json:"microphone"`
	Model      string `json:"model"`
}

type parameters struct {
	APIKey string `json:"apiKey"`
	kroko.Config
	kroko.RuntimeTuning
}

type hotwordSettings struct {
	kroko.HotWords
	Language string `json:"language,omitempty"`
}

var configFiles = []string{"preferences.json", "parameters.json", "hotwords.json", "voice-commands.json"}

func initConfig(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	for _, name := range configFiles {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		raw, err := assets.ReadFile("config/" + name)
		if err != nil {
			return err
		}
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, writeErr := file.Write(raw)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			_ = os.Remove(path)
			return err
		}
	}
	return nil
}

func readConfig(dir, name string) ([]byte, error) {
	file, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if len(raw) > maxConfigBytes {
		return nil, errors.New("file JSON troppo grande")
	}
	return raw, err
}

func decodeConfig(raw []byte, target any) error {
	if !json.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return errors.New("JSON non valido")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func updateConfig(dir, name string, raw []byte) error {
	if err := validateConfig(name, raw); err != nil {
		return err
	}
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, bytes.TrimSpace(raw), "", "  "); err != nil {
		return err
	}
	formatted.WriteByte('\n')
	file, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(formatted.Bytes())
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, name))
}

func validateConfig(name string, raw []byte) error {
	switch name {
	case "preferences.json":
		var prefs preferences
		if err := decodeConfig(raw, &prefs); err != nil {
			return err
		}
		if prefs.Model == "" {
			return errors.New("indica un modello")
		}
		_, err := kroko.ModelForID(prefs.Model)
		return err
	case "parameters.json":
		var params parameters
		if err := decodeConfig(raw, &params); err != nil {
			return err
		}
		if params.Model != "" {
			return errors.New("seleziona il modello in preferences.json")
		}
		if strings.ContainsRune(params.APIKey, 0) {
			return errors.New("chiave API non valida")
		}
		if err := params.Config.Validate(); err != nil {
			return err
		}
		return params.RuntimeTuning.Validate()
	case "hotwords.json":
		var words hotwordSettings
		if err := decodeConfig(raw, &words); err != nil {
			return err
		}
		_, err := decoderWords(words.HotWords)
		return err
	case "voice-commands.json":
		var commands []voicecommands.Command
		return decodeConfig(raw, &commands)
	default:
		return errors.New("file di configurazione sconosciuto")
	}
}

func decoderWords(words kroko.HotWords) ([]asr.HotWord, error) {
	if err := words.Validate(); err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var entries []asr.HotWord
	for _, line := range strings.Split(words.Text, "\n") {
		phrase := kroko.NormalizeHotWordPhrase(line)
		if phrase == "" {
			continue
		}
		if seen[phrase] {
			return nil, fmt.Errorf("hotword duplicata: %q", phrase)
		}
		seen[phrase] = true
		entry := asr.HotWord{Phrase: phrase}
		if bias, ok := words.Biases[phrase]; ok {
			entry.Bias = &bias
		}
		entries = append(entries, entry)
	}
	for phrase := range words.Biases {
		if !seen[phrase] {
			return nil, fmt.Errorf("hotword con bias assente dalla lista: %q", phrase)
		}
	}
	return entries, nil
}

type settings struct {
	prefs    preferences
	params   parameters
	words    hotwordSettings
	commands []voicecommands.Command
}

func loadSettings(dir string) (settings, error) {
	var cfg settings
	targets := []any{&cfg.prefs, &cfg.params, &cfg.words, &cfg.commands}
	for i, name := range configFiles {
		raw, err := readConfig(dir, name)
		if err == nil {
			err = validateConfig(name, raw)
		}
		if err == nil {
			err = decodeConfig(raw, targets[i])
		}
		if err != nil {
			return settings{}, fmt.Errorf("%s: %w", name, err)
		}
	}
	return cfg, nil
}
