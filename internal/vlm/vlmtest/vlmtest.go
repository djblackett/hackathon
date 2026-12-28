// Package vlmtest stands in for llama-server in tests.
package vlmtest

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const flag = "--test-vlm"

// Command makes the test binary behave like a model server. dir remembers how
// far the script got, since the server may be restarted. Each word of the
// script decides one request, and later requests are answered:
//
//	ok, crash, hang, memory (out of graphics memory), cut (answer too long),
//	long (request too long), nogpu (at any place: no graphics card is listed)
//
// The test binary has to call Main first.
func Command(exe, dir, answer, script string) []string {
	return []string{exe, flag, dir, answer, script}
}

// Requests returns what the server was asked so far.
func Requests(dir string) []string {
	files, _ := filepath.Glob(filepath.Join(dir, "request-*"))
	var out []string
	for _, f := range files {
		b, _ := os.ReadFile(f)
		out = append(out, string(b))
	}
	return out
}

// Arguments returns the command line of the last start.
func Arguments(dir string) string {
	b, _ := os.ReadFile(filepath.Join(dir, "arguments"))
	return string(b)
}

// Main turns the test binary into the server when asked to.
func Main() {
	if len(os.Args) < 5 || os.Args[1] != flag {
		return
	}
	dir, answer, script, args := os.Args[2], os.Args[3], strings.Fields(os.Args[4]), os.Args[5:]
	switch {
	case slices.Contains(args, "--version"):
		fmt.Fprintln(os.Stderr, "version: 1.2.3-test (build 7)")
		os.Exit(0)
	case slices.Contains(args, "--list-devices"):
		fmt.Println("Available devices:")
		if !slices.Contains(script, "nogpu") {
			fmt.Println("  TEST0: Test Card (8000 MiB, 7000 MiB free)")
		}
		os.Exit(0)
	}
	_ = os.WriteFile(filepath.Join(dir, "arguments"), []byte(strings.Join(args, " ")), 0o600)
	value := func(name string) string {
		if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	network, address := "unix", value("--host")
	if port := value("--port"); port != "" {
		network, address = "tcp", net.JoinHostPort(address, port)
	}
	l, err := net.Listen(network, address)
	if err != nil {
		os.Exit(1)
	}
	_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key := os.Getenv("LLAMA_API_KEY"); key == "" || r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/health" {
			return
		}
		body, _ := io.ReadAll(r.Body)
		n := len(Requests(dir))
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("request-%04d", n)), body, 0o600)
		finish, do := "stop", "ok"
		if n < len(script) {
			do = script[n]
		}
		switch do {
		case "crash":
			os.Exit(134)
		case "memory":
			fmt.Fprintln(os.Stderr, "ggml_backend_cuda_buffer_type_alloc_buffer: failed to allocate CUDA0 buffer")
			os.Exit(1)
		case "hang":
			time.Sleep(time.Hour)
		case "cut":
			finish = "length"
		case "long":
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"finish_reason": finish, "message": map[string]any{"content": answer}}},
			"timings": map[string]any{"prompt_n": 300, "prompt_ms": 12.5, "predicted_n": 9, "predicted_ms": 4.5},
		})
	}))
}
