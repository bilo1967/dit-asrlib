package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"github.com/bilo1967/dit-asrlib/kroko"
)

type demo struct {
	ctx       context.Context
	base      string
	configDir string

	// The single session slot also protects the cached recognizer.
	session      chan struct{}
	engine       *kroko.Recognizer
	options      string
	cancelEngine context.CancelFunc
}

type demoServer struct {
	url    string
	server *http.Server
	app    *demo
	cancel context.CancelFunc
	done   chan error
}

func startDemo(base string, port int) (*demoServer, error) {
	base, err := filepath.Abs(base)
	if err != nil {
		return nil, err
	}
	configDir := filepath.Join(base, "demo-config")
	if err := initConfig(configDir); err != nil {
		return nil, err
	}
	web, err := fs.Sub(assets, "web")
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	app := &demo{ctx: ctx, base: base, configDir: configDir, session: make(chan struct{}, 1)}
	host := listener.Addr().String()
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServer(http.FS(web)))
	mux.HandleFunc("GET /api/models", app.models)
	mux.HandleFunc("GET /api/config/{name}", app.config)
	mux.HandleFunc("PUT /api/config/{name}", app.config)
	mux.HandleFunc("GET /api/stream", app.stream)
	server := &http.Server{
		Handler:           localOnly(host, mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	demo := &demoServer{url: "http://" + host, server: server, app: app, cancel: cancel, done: make(chan error, 1)}
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		demo.done <- err
	}()
	return demo, nil
}

func (demo *demoServer) close() {
	demo.cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = demo.server.Shutdown(ctx)
	// HTTP shutdown does not wait for WebSockets. The app context cancels them.
	demo.app.session <- struct{}{}
	demo.app.closeEngine()
}

func localOnly(host string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		fromLocalPage := origin == "http://"+host
		if r.Host != host || (origin != "" && !fromLocalPage) ||
			((r.Method == http.MethodPut || r.URL.Path == "/api/stream") && !fromLocalPage) {
			http.Error(w, "Richiesta consentita solo dalla demo locale", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' ws://"+host+"; frame-ancestors 'none'; base-uri 'none'")
		next.ServeHTTP(w, r)
	})
}

func (app *demo) models(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(kroko.Models())
}

func (app *demo) config(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !slices.Contains(configFiles, name) {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPut {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxConfigBytes))
		if err != nil {
			http.Error(w, "Impossibile leggere il JSON", http.StatusBadRequest)
			return
		}
		if err := updateConfig(app.configDir, name, raw); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	raw, err := readConfig(app.configDir, name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// Plain text also lets the editor open a JSON file with a manual syntax error.
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(raw)
}
