package kroko

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestHotWordsValidation(t *testing.T) {
	if got := DefaultHotWords(); got.Text != "" || got.Boost != 1.5 || got.Tokenization != "dynamic" || got.Validate() != nil {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	for _, method := range []string{"", "greedy", "dynamic"} {
		words := HotWords{Boost: 1.5, Tokenization: method}
		want := method
		if want == "" {
			want = "dynamic"
		}
		if words.Validate() != nil || words.EffectiveTokenization() != want {
			t.Errorf("unexpected tokenization for %q: %q", method, words.EffectiveTokenization())
		}
	}
	for _, method := range []string{"Greedy", " dynamic ", "dp", "dynamic-fallback"} {
		if err := (HotWords{Boost: 1.5, Tokenization: method}).Validate(); err == nil {
			t.Errorf("accepted invalid method %q", method)
		}
	}
	for _, value := range []float64{0, -1, math.NaN(), math.Inf(1), math.MaxFloat64, math.SmallestNonzeroFloat64} {
		if err := (HotWords{Boost: value}).Validate(); err == nil {
			t.Errorf("accepted bias %v", value)
		}
	}
	for _, text := range []string{"bad\x00word", string([]byte{0xff})} {
		if err := (HotWords{Text: text, Boost: 1.5}).Validate(); err == nil {
			t.Errorf("accepted invalid list %q", text)
		}
	}
}

func TestHotWordBiasOverridesValidation(t *testing.T) {
	for _, score := range []float64{-5, -0.5, 0, 0.1, 5} {
		words := HotWords{Text: "Cechi", Boost: 1.5, Biases: map[string]float64{"Cechi": score}}
		if err := words.Validate(); err != nil {
			t.Errorf("valid per-phrase score %v was rejected: %v", score, err)
		}
	}
	for _, score := range []float64{-5.1, 5.1, math.NaN(), math.Inf(-1), math.Inf(1), math.SmallestNonzeroFloat64, -math.SmallestNonzeroFloat64} {
		words := HotWords{Boost: 1.5, Biases: map[string]float64{"Cechi": score}}
		if err := words.Validate(); err == nil {
			t.Errorf("accepted invalid per-phrase score %v", score)
		}
	}
	for _, phrase := range []string{"", " ", " Unione Ciechi", "Unione  Ciechi", "Caffe\u0300", "bad\x00word", string([]byte{0xff})} {
		words := HotWords{Boost: 1.5, Biases: map[string]float64{phrase: -0.5}}
		if err := words.Validate(); err == nil {
			t.Errorf("accepted invalid or non-normalized bias key %q", phrase)
		}
	}
	if got := NormalizeHotWordPhrase(" \tCaffe\u0300   DIT\n"); got != "Caffè DIT" {
		t.Fatalf("phrase normalization changed case or left spacing/Unicode variants: %q", got)
	}
}

func TestCompileHotWordsMixesInheritedSignedAndDisabledBiases(t *testing.T) {
	tokens := map[string]int{"▁Unione": 1, "▁Ciechi": 2, "▁Cechi": 3, "▁cechi": 4, "▁Caffè": 5, "▁DIT": 6}
	for _, method := range []string{"greedy", "dynamic"} {
		t.Run(method, func(t *testing.T) {
			words := HotWords{Text: " Unione  Ciechi\nCechi\ncechi\nCaffe\u0300\nDIT", Boost: 1.5, Tokenization: method,
				Biases: map[string]float64{"Unione Ciechi": 2.5, "Cechi": -0.5, "cechi": 0, "Caffè": -0.1}}
			rows, generated, count := compileHotWords(words, tokens)
			want := "▁Unione ▁Ciechi :2.5\n▁Cechi :-0.5\n▁Caffè :-0.1\n▁DIT\n"
			if generated != want || count != 4 || len(rows) != 5 {
				t.Fatalf("biases changed the token text, case or sequence count: %+v, %q, %d", rows, generated, count)
			}
			for i, score := range []float64{2.5, -0.5, 0, -0.1, 1.5} {
				row := rows[i]
				if row.Score != score || row.Error != "" || row.Tokenization != method || row.Disabled != (i == 2) {
					t.Errorf("incorrect per-phrase report at %d: %+v", i, row)
				}
			}
			if len(rows[2].Sequences) != 0 || !reflect.DeepEqual(rows[1].Sequences, []string{"▁Cechi"}) || rows[3].Phrase != "Caffè" {
				t.Fatalf("status included a disabled sequence or lost the normalized phrase: %+v", rows)
			}
		})
	}
}

func TestCompileHotWordsAppliesOverrideToAllDynamicAlternatives(t *testing.T) {
	tokens := map[string]int{"▁abc": 1, "▁ab": 2, "cd": 3, "▁a": 4, "bcd": 5, "▁": 6, "abcd": 7}
	for _, method := range []string{"greedy", "dynamic"} {
		t.Run(method, func(t *testing.T) {
			words := HotWords{Text: "abcd", Boost: 1.5, Tokenization: method, Biases: map[string]float64{"abcd": -0.2}}
			rows, generated, count := compileHotWords(words, tokens)
			want := "▁ab cd :-0.2\n▁a bcd :-0.2\n▁ abcd :-0.2\n"
			if len(rows) != 1 || rows[0].Score != -0.2 || count != 3 || generated != want {
				t.Fatalf("not every alternative received the override: %+v, %q, %d", rows, generated, count)
			}
			if method == "greedy" && rows[0].Tokenization != "dynamic-fallback" {
				t.Fatalf("bias selection bypassed the complete-phrase fallback: %+v", rows[0])
			}
		})
	}
}

func TestPrepareHotWordsZeroOverridesDisableWithoutHidingOtherErrors(t *testing.T) {
	for _, text := range []string{"Cechi", "Cechi\nmissing"} {
		t.Run(text, func(t *testing.T) {
			base := t.TempDir()
			status := HotWordsStatus{Mode: "off"}
			words := HotWords{Text: text, Boost: 1.5, Biases: map[string]float64{"Cechi": 0}}
			// An all-disabled list must not need a vocabulary or hotword-capable runtime.
			var tokens map[string]int
			if text != "Cechi" {
				tokens = map[string]int{"▁DIT": 1}
			}
			args, report, count, cleanup := prepareHotWords(base, words, tokens, false, &status)
			defer cleanup()
			entries, err := os.ReadDir(base)
			if len(args) != 0 || report != "" || count != 0 || len(entries) != 0 || err != nil || len(status.Entries) == 0 || !status.Entries[0].Disabled {
				t.Fatalf("disabled entries generated runtime work or lost their report: %v %q %d %+v %v", args, report, count, status, err)
			}
			if text == "Cechi" {
				if status.Mode != "off" || status.Error != "" {
					t.Fatalf("a disabled list is not an error: %+v", status)
				}
			} else if status.Mode != "error" || len(status.Entries) != 2 || status.Entries[1].Error == "" {
				t.Fatalf("a disabled entry hid an unrepresentable enabled phrase: %+v", status)
			}
		})
	}
}

func TestHotWordsStatusIsAnIndependentSnapshot(t *testing.T) {
	process := &Process{hotWords: HotWordsStatus{
		Mode:    "loaded",
		Loaded:  1,
		Entries: []HotWordStatus{{Phrase: "DIT", Sequences: []string{"▁DIT"}}},
	}}
	status := process.HotWordsStatus()
	status.Entries[0].Phrase = "changed"
	status.Entries[0].Sequences[0] = "changed"
	again := process.HotWordsStatus()
	if again.Entries[0].Phrase != "DIT" || again.Entries[0].Sequences[0] != "▁DIT" {
		t.Fatalf("caller modified the running session's report: %+v", again)
	}
}

func TestHotWordsGlobalSegmentationAndUnicode(t *testing.T) {
	// Taking the longest prefix first would leave an unrepresentable trailing d.
	tokens := map[string]int{"▁abc": 1, "▁ab": 2, "cd": 3}
	paths := segmentHotWord("abcd", tokens, true)
	if len(paths) != 1 || paths[0].text != "▁ab cd" {
		t.Fatalf("did not find the globally valid segmentation: %+v", paths)
	}
	tokens = map[string]int{"▁Caffè": 1, "▁Caff": 2, "è": 3, "▁": 4, "Caffè": 5, "C": 6, "affè": 7}
	paths = segmentHotWord("Caffe\u0300", tokens, true)
	want := []string{"▁Caffè", "▁Caff è", "▁ Caffè"}
	var got []string
	for _, path := range paths {
		got = append(got, path.text)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NFC or ordered alternatives changed: %v", got)
	}
	// Equal-length, equal-rank paths are sorted lexically, not by map iteration.
	tokens = map[string]int{"▁a": 1, "bc": 4, "▁ab": 2, "c": 3}
	for range 10 {
		paths = segmentHotWord("abc", tokens, true)
		if len(paths) != 2 || paths[0].text != "▁a bc" || paths[1].text != "▁ab c" {
			t.Fatalf("unstable tie order: %+v", paths)
		}
	}
}

func TestCompileHotWordsPreservesCaseAndReportsRejectedEntries(t *testing.T) {
	tokens, err := parseKrokoTokens("<blk> 0\n▁ 1\nDIT 2\nD 3\nIT 4\n▁DIT 5\n")
	if err != nil {
		t.Fatal(err)
	}
	rows, generated, count := compileHotWords(HotWords{Text: "DIT\n\ndit", Boost: 2, Tokenization: "dynamic"}, tokens)
	if count != 3 || len(rows) != 2 || rows[0].Score != 2 || rows[0].Sequences[0] != "▁DIT" || strings.Contains(generated, ":") {
		t.Fatalf("unexpected compiled phrases: %v, %q, %d", rows, generated, count)
	}
	if rows[1].Line != 3 || rows[1].Error == "" || strings.Contains(generated, "dit") {
		t.Fatalf("unexpected rejected line or output: %v, %q", rows[1], generated)
	}
}

func TestCompileHotWordsGreedyAndDynamicChooseDifferentPaths(t *testing.T) {
	tokens := map[string]int{"▁abcde": 1, "f": 2, "g": 3, "h": 4, "▁abcd": 5, "efgh": 6, "▁abc": 7, "defgh": 8, "▁ab": 9, "cdefgh": 10}
	for _, method := range []string{"", "greedy", "dynamic"} {
		name := method
		if name == "" {
			name = "default"
		}
		t.Run(name, func(t *testing.T) {
			words := HotWords{Text: "abcdefgh", Boost: 2.5, Tokenization: method}
			rows, generated, count := compileHotWords(words, tokens)
			want := []string{"▁abcde f g h"}
			if method != "greedy" {
				want = []string{"▁abcd efgh", "▁abc defgh", "▁ab cdefgh"}
			}
			if len(rows) != 1 || count != len(want) || generated != strings.Join(want, "\n")+"\n" {
				t.Fatalf("unexpected paths: %+v, %q, %d", rows, generated, count)
			}
			if !reflect.DeepEqual(rows[0].Sequences, want) || rows[0].Tokenization != words.EffectiveTokenization() || rows[0].Score != words.Boost || rows[0].Error != "" {
				t.Fatalf("method or bias changed: %+v", rows[0])
			}
		})
	}
}

func TestCompileHotWordsGreedyRestartsDynamicFallbackFromBeginning(t *testing.T) {
	tokens := map[string]int{"▁abc": 1, "▁ab": 2, "cd": 3, "▁a": 4, "bcd": 5, "▁": 6, "abcd": 7}
	if path, ok := segmentHotWordGreedy("abcd", tokens, true); ok || path != (tokenPath{}) {
		t.Fatalf("greedy returned an incomplete path: %+v, %v", path, ok)
	}
	rows, generated, count := compileHotWords(HotWords{Text: "abcd\nabce", Boost: 1.5, Tokenization: "greedy"}, tokens)
	want := []string{"▁ab cd", "▁a bcd", "▁ abcd"}
	if len(rows) != 2 || count != len(want) || generated != strings.Join(want, "\n")+"\n" {
		t.Fatalf("unexpected fallback output: %+v, %q, %d", rows, generated, count)
	}
	if rows[0].Tokenization != "dynamic-fallback" || rows[0].Error != "" || !reflect.DeepEqual(rows[0].Sequences, want) {
		t.Fatalf("fallback did not retry the whole phrase: %+v", rows[0])
	}
	if rows[1].Tokenization != "dynamic-fallback" || rows[1].Error == "" || len(rows[1].Sequences) != 0 {
		t.Fatalf("unrepresentable phrase produced a partial sequence: %+v", rows[1])
	}
}

func TestGreedyHotWordsUnicodeAndWordBoundaries(t *testing.T) {
	for _, test := range []struct {
		name   string
		tokens map[string]int
		want   string
	}{
		{"BPE", map[string]int{"▁Caffè": 1, "▁Caff": 2, "è": 3, "▁New▁York": 4, "▁New": 5, "▁York": 6}, "▁Caffè ▁New▁York"},
		{"without boundary marker", map[string]int{"Caffè": 1, "Caff": 2, "è": 3, "NewYork": 4, "New": 5, "York": 6}, "Caffè NewYork"},
	} {
		t.Run(test.name, func(t *testing.T) {
			words := HotWords{Text: " \tCaffe\u0300  New\tYork \n", Boost: 1.5, Tokenization: "greedy"}
			for range 10 {
				rows, generated, count := compileHotWords(words, test.tokens)
				if count != 1 || len(rows) != 1 || rows[0].Tokenization != "greedy" || rows[0].Error != "" || generated != test.want+"\n" {
					t.Fatalf("NFC, case, boundaries or stable longest match changed: %+v, %q", rows, generated)
				}
			}
		})
	}
	rows, generated, count := compileHotWords(HotWords{Text: "DIT\ndit", Boost: 1.5, Tokenization: "greedy"}, map[string]int{"▁DIT": 1})
	if len(rows) != 2 || count != 1 || generated != "▁DIT\n" || rows[1].Error == "" || rows[1].Tokenization != "dynamic-fallback" {
		t.Fatalf("greedy changed the phrase case: %+v, %q", rows, generated)
	}
	for _, phrase := range []string{"<unk>", ":4.0"} {
		if path, ok := segmentHotWordGreedy(phrase, map[string]int{"": 0, phrase: 1}, false); ok || path != (tokenPath{}) {
			t.Fatalf("reserved token was accepted: %q, %+v", phrase, path)
		}
	}
}

func TestPrepareHotWordsAndDecoderConfirmation(t *testing.T) {
	base := t.TempDir()
	list := "Gabriele Carioli\nDIT\n"
	tokens := map[string]int{"▁Gabriele": 1, "▁Carioli": 2, "▁DIT": 3}
	status := HotWordsStatus{Mode: "off"}
	args, report, count, cleanup := prepareHotWords(base, HotWords{Text: list, Boost: 2.5}, tokens, true, &status)
	defer cleanup()
	if status.Error != "" || status.Tokenization != "dynamic" || count != 2 || len(status.Entries) != 2 {
		t.Fatalf("hotwords were not prepared: %+v, %d", status, count)
	}
	for _, want := range []string{"--hotwords-score=2.5", "--decoding-method=modified_beam_search", "--modeling-unit=tokens"} {
		if !slices.Contains(args, want) {
			t.Fatalf("missing %s in %v", want, args)
		}
	}
	var generated string
	for _, arg := range args {
		if path, ok := strings.CutPrefix(arg, "--hotwords-file="); ok {
			generated = path
		}
	}
	data, err := os.ReadFile(generated)
	if err != nil || string(data) != "▁Gabriele ▁Carioli\n▁DIT\n" {
		t.Fatalf("decoder file must contain only token symbols: %q, %v", data, err)
	}
	if filepath.Dir(generated) != filepath.Dir(report) {
		t.Fatalf("report and tokens do not share the session directory: %q, %q", generated, report)
	}
	for _, test := range []struct{ report, mode string }{
		{`{"encoded":true,"loaded":2}`, "loaded"},
		{`{"encoded":true,"loaded":1}`, "error"},
		{`{"encoded":false,"loaded":2}`, "error"},
		{`incomplete`, "unconfirmed"},
	} {
		if err := os.WriteFile(report, []byte(test.report), 0600); err != nil {
			t.Fatal(err)
		}
		actual := status
		confirmHotWords(report, count, &actual)
		if actual.Mode != test.mode || actual.Mode == "loaded" && actual.Loaded != 2 {
			t.Fatalf("unexpected decoder confirmation: %+v", actual)
		}
	}
	cleanup()
	if _, err := os.Stat(filepath.Dir(generated)); !os.IsNotExist(err) {
		t.Fatalf("temporary decoder files remain: %v", err)
	}
}

func TestPrepareHotWordsEmptyListAndUnsupportedRuntime(t *testing.T) {
	for _, test := range []struct {
		name, text, method, mode string
		report                   bool
	}{
		{"empty default", "\n \n", "", "off", true},
		{"empty dynamic", "\n \n", "dynamic", "off", true},
		{"unrepresentable", "missing", "greedy", "error", true},
		{"old runtime", "DIT", "dynamic", "error", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			base := t.TempDir()
			status := HotWordsStatus{Mode: "off"}
			words := HotWords{Text: test.text, Boost: 1.5, Tokenization: test.method}
			args, report, count, cleanup := prepareHotWords(base, words, map[string]int{"▁DIT": 1}, test.report, &status)
			defer cleanup()
			entries, err := os.ReadDir(base)
			if len(args) != 0 || report != "" || count != 0 || status.Mode != test.mode || status.Tokenization != words.EffectiveTokenization() || len(entries) != 0 || err != nil {
				t.Fatalf("unexpected disabled configuration: %v %q %d %+v %v", args, report, count, status, err)
			}
		})
	}
}

func TestCompileHotWordsDoesNotInterpretLiteralTextAsBias(t *testing.T) {
	for _, method := range []string{"greedy", "dynamic"} {
		t.Run(method, func(t *testing.T) {
			tokens := map[string]int{"▁A": 1, "▁": 2, ":": 3, ":4.0": 4, "4": 5, ".": 6, "0": 7}
			words := HotWords{Text: "A :4.0\nA", Boost: 2.5, Tokenization: method}
			rows, generated, count := compileHotWords(words, tokens)
			if count != 1 || len(rows) != 2 || rows[0].Phrase != "A :4.0" || rows[0].Error == "" {
				t.Fatalf("literal text was interpreted as a bias: %+v, %q, %d", rows, generated, count)
			}
			if generated != "▁A\n" || rows[1].Score != 2.5 {
				t.Fatalf("invalid tokens changed another entry: %+v, %q", rows, generated)
			}
			tokens["▁:"] = 8
			words.Text = "A :4.0"
			_, generated, count = compileHotWords(words, tokens)
			if count != 1 || generated != "▁A ▁: 4 . 0\n" {
				t.Fatalf("a safe punctuation token was rejected: %q, %d", generated, count)
			}
		})
	}
}
