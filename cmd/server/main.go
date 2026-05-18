package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"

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

var validOpenAIModels = map[string]bool{
	"gpt-3.5-turbo-0125": true,
	"gpt-3.5-turbo":      true, // alias for gpt-3.5-turbo-0125
	"gpt-4":              true,
	"gpt-4o":             true,
	"gpt-4-1106-preview": true, // new model
}

var newAIClient = ai.NewClient

func main() {
	log.Println("Starting AI filename server...")

	// Load environment variables (API keys stay on server)
	_ = godotenv.Load()
	log.Println("Environment variables loaded")

	cfg := config.FromEnv()
	log.Printf("Configuration loaded: %+v", cfg)

	mux := http.NewServeMux()
	registerHandlers(mux, cfg, newAIClient)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("Using port: %s", port)

	log.Printf("AI filename server starting on port %s", port)
	log.Printf("Server binary: relay-server (from cmd/server/main.go)")
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

func registerHandlers(mux *http.ServeMux, cfg config.Config, factory clientFactory) {
	mux.HandleFunc("/suggest-filename", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			log.Printf("Method not allowed: %s", r.Method)
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req FilenameRequest
		if !decodeJSONRequest(w, r, &req) {
			return
		}
		if !validModel(req.Model) {
			http.Error(w, "Invalid model", http.StatusBadRequest)
			return
		}

		resp := suggestFilename(cfg, factory, req)
		writeJSON(w, resp)
	})

	mux.HandleFunc("/suggest-filenames", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			log.Printf("Method not allowed: %s", r.Method)
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req BatchFilenameRequest
		if !decodeJSONRequest(w, r, &req) {
			return
		}
		if len(req.Requests) == 0 {
			http.Error(w, "requests must not be empty", http.StatusBadRequest)
			return
		}
		responses := make([]FilenameResponse, 0, len(req.Requests))
		for _, item := range req.Requests {
			if !validModel(item.Model) {
				responses = append(responses, FilenameResponse{Error: "invalid model"})
				continue
			}
			responses = append(responses, suggestFilename(cfg, factory, item))
		}
		writeJSON(w, BatchFilenameResponse{Responses: responses})
	})
}

func decodeJSONRequest(w http.ResponseWriter, r *http.Request, dest any) bool {
	if err := json.NewDecoder(r.Body).Decode(dest); err != nil {
		log.Printf("Failed to decode JSON request: %v", err)
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return false
	}
	return true
}

func validModel(model string) bool {
	return validOpenAIModels[model]
}

func suggestFilename(cfg config.Config, factory clientFactory, req FilenameRequest) FilenameResponse {
	client, err := factory(cfg, false, req.Model)
	if err != nil {
		log.Printf("Failed to create AI client: %v", err)
		return FilenameResponse{Error: err.Error()}
	}

	var suggested string
	if req.EvidenceOnly {
		suggested, err = client.SuggestFilenameFromEvidence(req.Content)
	} else {
		suggested, err = client.SuggestFilename(req.Content)
	}
	resp := FilenameResponse{Filename: suggested}
	if err != nil {
		log.Printf("AI suggestion failed: %v", err)
		resp.Error = err.Error()
	}
	return resp
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("Failed to write JSON response: %v", err)
	}
}
