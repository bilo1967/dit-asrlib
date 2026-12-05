package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConfigDefaultsAndSave(t *testing.T) {
	dir := t.TempDir()
	if err := initConfig(dir); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	tuning := cfg.params.RuntimeTuning
	if tuning.MaxBatchSize == nil || *tuning.MaxBatchSize != 1 ||
		tuning.WarmUp == nil || *tuning.WarmUp != 5 ||
		tuning.NumThreads == nil || *tuning.NumThreads != 4 {
		t.Fatalf("unexpected packaged runtime tuning: %+v", tuning)
	}
	words, err := decoderWords(cfg.words.HotWords)
	if err != nil {
		t.Fatal(err)
	}
	if len(words) != 3 || words[0].Bias != nil || words[1].Bias == nil || words[2].Bias == nil ||
		*words[1].Bias != -0.75 || *words[2].Bias != -0.75 || cfg.words.Boost != 1.5 {
		t.Fatal("the shipped hotwords should contain one inherited and two negative biases")
	}

	const file = "preferences.json"
	if err := updateConfig(dir, file, []byte(`{"microphone":"test","model":"pro32"}`)); err != nil {
		t.Fatal(err)
	}
	original, err := readConfig(dir, file)
	if err != nil {
		t.Fatal(err)
	}
	if err := updateConfig(dir, file, []byte(`{"microphone":"test","model":"unknown"}`)); err == nil {
		t.Fatal("unexpected success saving an unknown model")
	}
	if err := initConfig(dir); err != nil {
		t.Fatal(err)
	}
	current, err := readConfig(dir, file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(current, original) {
		t.Fatal("startup or a failed save overwrote preferences")
	}
}

func TestLocalOnly(t *testing.T) {
	const host = "127.0.0.1:8765"
	handler := localOnly(host, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		name, method, path, host, origin string
		want                             int
	}{
		{"local read", "GET", "/api/config/parameters.json", host, "", http.StatusNoContent},
		{"local write", "PUT", "/api/config/parameters.json", host, "http://" + host, http.StatusNoContent},
		{"unexpected host", "GET", "/api/config/parameters.json", "example.com", "", http.StatusForbidden},
		{"foreign origin", "GET", "/api/config/parameters.json", host, "https://example.com", http.StatusForbidden},
		{"unidentified write", "PUT", "/api/config/parameters.json", host, "", http.StatusForbidden},
		{"unidentified stream", "GET", "/api/stream", host, "", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "http://"+tc.host+tc.path, nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d", w.Code, tc.want)
			}
		})
	}
}
