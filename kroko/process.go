package kroko

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Process owns one local Kroko server. The desktop starts a process for each
// recognition session and closes it when that session ends.
type Process struct {
	command          *exec.Cmd
	address          string
	done             chan struct{}
	closeOnce        sync.Once
	hotWords         HotWordsStatus
	supportsHotWords bool
}

// Close terminates the child and reaps it. Concurrent or repeated calls are safe.
func (p *Process) Close() {
	p.closeOnce.Do(func() { _ = p.command.Process.Kill() })
	<-p.done
}

// connect opens a recognition stream to the process's loopback endpoint.
func (p *Process) connect(ctx context.Context) (*websocket.Conn, error) {
	dialer := websocket.Dialer{HandshakeTimeout: time.Second}
	socket, _, err := dialer.DialContext(ctx, p.address, nil)
	return socket, err
}

// krokoCapabilities identifies the features supplied by the pinned hotword runtime.
type krokoCapabilities struct {
	exportTokens   bool
	hotWordsReport bool
}

// readKrokoCapabilities also diagnoses an old runtime left in a portable folder.
func readKrokoCapabilities(ctx context.Context, runtime string) krokoCapabilities {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, runtime, "--help")
	command.Dir = filepath.Dir(runtime)
	hideConsole(command)
	output, _ := command.CombinedOutput()
	return krokoCapabilities{
		exportTokens:   strings.Contains(string(output), "--export-tokens"),
		hotWordsReport: strings.Contains(string(output), "--hotwords-report-file"),
	}
}

// StartProcess launches the shared server and waits until its model is ready.
// The process is also stopped when ctx is cancelled. Community models never
// receive a key, even if a key was supplied by the caller.
func StartProcess(ctx context.Context, base string, model Model, cfg Config, key string, hotWords ...HotWords) (*Process, error) {
	return startProcess(ctx, base, model, cfg, key, RuntimeTuning{}, hotWords...)
}

func startProcess(ctx context.Context, base string, model Model, cfg Config, key string, tuning RuntimeTuning, hotWords ...HotWords) (*Process, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	parameters, err := runtimeParameterArgs(base, tuning)
	if err != nil {
		return nil, err
	}
	words := DefaultHotWords()
	if len(hotWords) > 1 {
		return nil, errors.New("expected one hotword configuration")
	}
	if len(hotWords) == 1 {
		words = hotWords[0]
	}
	if err := words.Validate(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	binaryPath := filepath.Join(base, "kroko-pro", "kroko-onnx-online-websocket-server.exe")
	if _, err := os.Stat(binaryPath); err != nil {
		return nil, fmt.Errorf("local Kroko runtime: %w", err)
	}
	if model.Pro && key == "" {
		return nil, errors.New("enter the Kroko Pro key in Settings")
	}
	if !model.Pro {
		key = ""
	}
	capabilities := readKrokoCapabilities(ctx, binaryPath)
	exporter := ""
	if capabilities.exportTokens {
		exporter = binaryPath
	}
	vocabulary, vocabularyErr := loadModelVocabulary(ctx, model, base, exporter, key)
	status := HotWordsStatus{Model: model.ID, Mode: "off", VocabularySize: len(vocabulary)}
	if vocabularyErr != nil {
		status.VocabularyWarning = vocabularyErr.Error()
	}
	extra, report, expected, cleanup := prepareHotWords(filepath.Dir(model.Path(base)), words, vocabulary, capabilities.hotWordsReport, &status)
	cleanupOnReturn := true
	defer func() {
		if cleanupOnReturn {
			cleanup()
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	args := []string{fmt.Sprintf("--port=%d", port), "--model=" + model.Path(base)}
	args = append(args, endpointArgs(cfg)...)
	args = append(args, parameters...)
	if model.Pro {
		args = append(args, "--key="+key, "--print-args=false")
	}
	args = append(args, extra...)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, binaryPath, args...)
	command.Dir = filepath.Dir(binaryPath)
	hideConsole(command)
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("starting local Kroko: %w", err)
	}
	process := &Process{command: command, address: fmt.Sprintf("ws://127.0.0.1:%d", port), done: make(chan struct{})}
	cleanupOnReturn = false
	go func() {
		_ = command.Wait()
		cleanup()
		close(process.done)
	}()
	waitCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	tick := time.NewTicker(120 * time.Millisecond)
	defer tick.Stop()
	for {
		socket, err := process.connect(waitCtx)
		if err == nil {
			_ = socket.WriteControl(websocket.CloseMessage, nil, time.Now().Add(time.Second))
			_ = socket.Close()
			if err := ctx.Err(); err != nil {
				process.Close()
				return nil, err
			}
			if report != "" {
				confirmHotWords(report, expected, &status)
			}
			process.hotWords = status
			process.supportsHotWords = capabilities.exportTokens && capabilities.hotWordsReport
			return process, nil
		}
		select {
		case <-tick.C:
		case <-process.done:
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, errors.New("Kroko exited while loading the model. Check the model, runtime, parameters.json and Pro key.")
		case <-waitCtx.Done():
			process.Close()
			return nil, fmt.Errorf("waiting for Kroko: %w", waitCtx.Err())
		}
	}
}
