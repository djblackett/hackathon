package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/config"
	"github.com/joho/godotenv"
)

type FilenameRequest struct {
	Content      string `json:"content"`
	Model        string `json:"model"`
	EvidenceOnly bool   `json:"evidence_only,omitempty"`
}

type FilenameResponse struct {
	Filename string `json:"filename"`
	Error    string `json:"error,omitempty"`
}

type BatchFilenameRequest struct {
	Requests []FilenameRequest `json:"requests"`
}

type BatchFilenameResponse struct {
	Responses []FilenameResponse `json:"responses"`
}

type clientFactory func(config.Config, bool, string) (ai.Client, error)

var newAIClient = ai.NewClient

func main() {
	log.Println("Starting AI filename server...")

	// Load environment variables (API keys stay on server)
	_ = godotenv.Load()
	log.Println("Environment variables loaded")

	cfg := config.FromEnv()
	if cfg.OpenAIKey == "" || len(cfg.Token) < 32 || cfg.Model == "" {
		log.Fatal("set OPENAI_API_KEY, AI_MODEL and AI_SERVER_TOKEN (at least 32 characters)")
	}
	cfg.Provider = "openai"
	cfg.External = true
	cfg.ServerURL = ""

	mux := http.NewServeMux()
	registerHandlers(mux, cfg, newAIClient)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	server := http.Server{Addr: ":" + port, Handler: mux, ReadTimeout: 10 * time.Second, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 100 * time.Second, IdleTimeout: 30 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func registerHandlers(mux *http.ServeMux, cfg config.Config, factory clientFactory) {
	slots := make(chan struct{}, 4)
	var mu sync.Mutex
	var window time.Time
	count := 0
	handle := func(pattern string, next http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if len(cfg.Token) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+cfg.Token)) != 1 {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			mu.Lock()
			if time.Since(window) >= time.Second {
				window = time.Now()
				count = 0
			}
			count++
			limited := count > 10
			mu.Unlock()
			if limited {
				http.Error(w, "rate limited", http.StatusTooManyRequests)
				return
			}
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			default:
				http.Error(w, "busy", http.StatusTooManyRequests)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
			next(w, r)
		})
	}
	handle("/suggest-filename", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req FilenameRequest
		if !decodeJSONRequest(w, r, &req) {
			return
		}
		if req.Model == "" || req.Model != cfg.Model {
			http.Error(w, "Invalid model", http.StatusBadRequest)
			return
		}

		resp := suggestFilename(r.Context(), cfg, factory, req)
		if resp.Error != "" {
			http.Error(w, "analysis failed", http.StatusBadGateway)
			return
		}
		writeJSON(w, resp)
	})

	handle("/suggest-filenames", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req BatchFilenameRequest
		if !decodeJSONRequest(w, r, &req) {
			return
		}
		if len(req.Requests) == 0 || len(req.Requests) > 8 {
			http.Error(w, "expected 1-8 requests", http.StatusBadRequest)
			return
		}
		responses := make([]FilenameResponse, 0, len(req.Requests))
		for _, item := range req.Requests {
			if item.Model == "" || item.Model != cfg.Model {
				responses = append(responses, FilenameResponse{Error: "invalid model"})
				continue
			}
			responses = append(responses, suggestFilename(r.Context(), cfg, factory, item))
		}
		writeJSON(w, BatchFilenameResponse{Responses: responses})
	})
}

func decodeJSONRequest(w http.ResponseWriter, r *http.Request, dest any) bool {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		return false
	}
	if json.Unmarshal(data, dest) != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return false
	}
	return true
}

func suggestFilename(ctx context.Context, cfg config.Config, factory clientFactory, req FilenameRequest) FilenameResponse {
	if len(req.Content) > 8192 || strings.TrimSpace(req.Content) == "" {
		return FilenameResponse{Error: "empty evidence"}
	}
	cfg.Context = ctx
	client, err := factory(cfg, false, req.Model)
	if err != nil {
		return FilenameResponse{Error: "backend unavailable"}
	}

	var suggested string
	if req.EvidenceOnly {
		suggested, err = client.SuggestFilenameFromEvidence(req.Content)
	} else {
		suggested, err = client.SuggestFilename(req.Content)
	}
	resp := FilenameResponse{Filename: suggested}
	if err != nil || !ai.Valid(suggested) {
		return FilenameResponse{Error: "invalid suggestion"}

	}
	return resp
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
