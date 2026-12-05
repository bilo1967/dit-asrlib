package kroko

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRuntimeParameterDefaultsAndOverrides(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "config")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	check := func(want []string) {
		t.Helper()
		got, err := runtimeParameterArgs(base, RuntimeTuning{})
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, %v; want %v", got, err, want)
		}
	}
	check([]string{"--max-batch-size=1", "--num-threads=4", "--warm-up=5"})
	for _, example := range []struct {
		input string
		want  []string
	}{
		{`{}`, []string{"--max-batch-size=1", "--num-threads=4", "--warm-up=5"}},
		{`{"--warm-up":0}`, []string{"--max-batch-size=1", "--num-threads=4", "--warm-up=0"}},
		{`{"--max-batch-size":2,"--warm-up":9,"--num-threads":4,"--debug":false,"--provider":"cpu"}`, []string{"--debug=false", "--max-batch-size=2", "--num-threads=4", "--provider=cpu", "--warm-up=9"}},
		{`{"--log-file":"folder with spaces/log.txt"}`, []string{"--log-file=folder with spaces/log.txt", "--max-batch-size=1", "--num-threads=4", "--warm-up=5"}},
	} {
		if err := os.WriteFile(filepath.Join(dir, "parameters.json"), []byte(example.input), 0600); err != nil {
			t.Fatal(err)
		}
		check(example.want)
	}
}

func TestRuntimeParametersRejectInvalidOrReservedOptions(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "config")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{
		`null`, `[]`, `{"--warm-up":`, `{"--warm-up":100}`,
		`{"--warm-up":-1}`, `{"--num-threads":0}`, `{"--max-batch-size":0}`, `{"--warm-up":1.5}`,
		`{"--provider":null}`, `{"--provider":[]}`, `{"--provider":{}}`,
		`{"--port":1234}`, `{"--PORT":1234}`, `{"--model_type":"x"}`,
		`{"--config":"other.conf"}`, `{"--key":"x"}`, `{"--print-args":true}`,
		`{"--hotwords-file":"other.txt"}`, `{"--export-tokens":"other.txt"}`,
		`{"--rule1-min-trailing-silence":1}`, `{"--sample-rate":8000}`,
		`{"--warm-up=0":5}`, `{"--provider":"\u0000"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, "parameters.json"), []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if args, err := runtimeParameterArgs(base, RuntimeTuning{}); err == nil {
			t.Errorf("accepted %s: %v", input, args)
		}
	}
}

func TestRuntimeTuningOverridesFile(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "config")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "parameters.json"), []byte(`{"--num-threads":2,"--warm-up":8,"--max-batch-size":3}`), 0600); err != nil {
		t.Fatal(err)
	}
	warmUp, threads := 0, 6
	got, err := runtimeParameterArgs(base, RuntimeTuning{WarmUp: &warmUp, NumThreads: &threads})
	want := []string{"--max-batch-size=3", "--num-threads=6", "--warm-up=0"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}
	threads = -1
	if err := (RuntimeTuning{NumThreads: &threads}).Validate(); err == nil {
		t.Fatal("negative thread count accepted")
	}
}
