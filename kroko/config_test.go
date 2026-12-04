package kroko

import (
	"math"
	"reflect"
	"testing"
)

func TestEndpointArgsDefaults(t *testing.T) {
	args := endpointArgs(DefaultConfig())
	expected := []string{
		"--enable-endpoint=true",
		"--rule1-min-trailing-silence=0.25",
		"--rule2-min-trailing-silence=0.125",
		"--rule3-min-utterance-length=10",
	}
	if !reflect.DeepEqual(args, expected) {
		t.Fatalf("got %v; want %v", args, expected)
	}
}

func TestEndpointArgsCustom(t *testing.T) {
	cfg := Config{Rule1MinTrailingSilence: 0.4, Rule2MinTrailingSilence: 0.2, Rule3MinUtteranceLength: 15}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	args := endpointArgs(cfg)
	expected := []string{
		"--enable-endpoint=true",
		"--rule1-min-trailing-silence=0.4",
		"--rule2-min-trailing-silence=0.2",
		"--rule3-min-utterance-length=15",
	}
	if !reflect.DeepEqual(args, expected) {
		t.Fatalf("got %v; want %v", args, expected)
	}
}

func TestConfigRejectsInvalidTimingsAndModels(t *testing.T) {
	for _, value := range []float32{0, -1, 121, float32(math.NaN()), float32(math.Inf(1))} {
		for field := 0; field < 3; field++ {
			cfg := DefaultConfig()
			values := []*float32{&cfg.Rule1MinTrailingSilence, &cfg.Rule2MinTrailingSilence, &cfg.Rule3MinUtteranceLength}
			*values[field] = value
			if err := cfg.Validate(); err == nil {
				t.Fatalf("accepted timing %v in field %d", value, field)
			}
		}
	}
	cfg := DefaultConfig()
	cfg.Model = "unknown"
	if err := cfg.Validate(); err == nil {
		t.Fatal("accepted unknown model")
	}
	if err := DefaultConfig().Validate(); err != nil {
		t.Fatalf("invalid defaults: %v", err)
	}
}
