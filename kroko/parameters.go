package kroko

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// RuntimeTuning optionally overrides the decoder's performance parameters.
// A nil field uses the file override or the package default.
type RuntimeTuning struct {
	MaxBatchSize *int `json:"maxBatchSize,omitempty"`
	WarmUp       *int `json:"warmUp,omitempty"`
	NumThreads   *int `json:"numThreads,omitempty"`
}

// Validate checks the supported ranges for explicitly supplied values.
func (t RuntimeTuning) Validate() error {
	_, err := t.arguments()
	return err
}

func (t RuntimeTuning) arguments() (map[string]string, error) {
	values := make(map[string]string)
	for name, value := range map[string]*int{
		"--max-batch-size": t.MaxBatchSize,
		"--warm-up":        t.WarmUp,
		"--num-threads":    t.NumThreads,
	} {
		if value == nil {
			continue
		}
		argument, err := validateRuntimeArgument(name, strconv.Itoa(*value))
		if err != nil {
			return nil, err
		}
		values[name] = argument
	}
	return values, nil
}

func validateRuntimeArgument(name, argument string) (string, error) {
	if strings.ContainsRune(argument, 0) {
		return "", fmt.Errorf("parameters.json: %s contains NUL", name)
	}
	switch name {
	case "--warm-up", "--max-batch-size", "--num-threads":
		n, err := strconv.ParseInt(argument, 10, 32)
		if err != nil || (name == "--warm-up" && (n < 0 || n > 99)) || (name != "--warm-up" && n < 1) {
			return "", fmt.Errorf("parameters.json: invalid value for %s", name)
		}
		return strconv.FormatInt(n, 10), nil
	default:
		return argument, nil
	}
}

// Runtime parameters are read anew for every recognition process, not saved by Setup.
// Names must use the canonical CLI spelling so aliases cannot override reserved flags.
var runtimeParameterName = regexp.MustCompile(`^--[a-z][a-z0-9-]*$`)

func reservedRuntimeParameter(name string) bool {
	switch name {
	case "--config", "--help", "--print-args", "--port", "--host", "--address", "--bind", "--listen", "--model", "--model-type", "--key", "--tokens", "--bpe-vocab", "--modeling-unit", "--export-tokens", "--decoding-method", "--sample-rate", "--feature-dim", "--enable-endpoint", "--rule1-min-trailing-silence", "--rule2-min-trailing-silence", "--rule3-min-utterance-length", "--encoder", "--decoder", "--joiner":
		return true
	}
	return strings.HasPrefix(name, "--hotwords-") || strings.HasPrefix(name, "--export-") || strings.HasPrefix(name, "--bind-") || strings.HasPrefix(name, "--listen-")
}

// runtimeParameterArgs merges the defaults, the JSON file and explicit options.
// Each option is a single argv entry; no shell or command-line splitting is used.
func runtimeParameterArgs(base string, tuning RuntimeTuning) ([]string, error) {
	values := map[string]string{"--max-batch-size": "1", "--warm-up": "5", "--num-threads": "4"}
	data, err := os.ReadFile(filepath.Join(base, "config", "parameters.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("parameters.json: %w", err)
	}
	if err == nil {
		var overrides map[string]json.RawMessage
		if err := json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &overrides); err != nil {
			return nil, fmt.Errorf("parameters.json: %w", err)
		}
		if overrides == nil {
			return nil, errors.New("parameters.json: expected a JSON object")
		}
		for name, raw := range overrides {
			if !runtimeParameterName.MatchString(name) || reservedRuntimeParameter(name) {
				return nil, fmt.Errorf("parameters.json: invalid or reserved option %q", name)
			}
			var value any
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.UseNumber()
			if err := decoder.Decode(&value); err != nil {
				return nil, fmt.Errorf("parameters.json: %s: %w", name, err)
			}
			var argument string
			switch v := value.(type) {
			case string:
				argument = v
			case json.Number:
				argument = v.String()
			case bool:
				argument = strconv.FormatBool(v)
			default:
				return nil, fmt.Errorf("parameters.json: %s requires a string, number or boolean", name)
			}
			argument, err := validateRuntimeArgument(name, argument)
			if err != nil {
				return nil, err
			}
			values[name] = argument
		}
	}
	explicit, err := tuning.arguments()
	if err != nil {
		return nil, err
	}
	for name, value := range explicit {
		values[name] = value
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	args := make([]string, 0, len(names))
	for _, name := range names {
		args = append(args, name+"="+values[name])
	}
	return args, nil
}
