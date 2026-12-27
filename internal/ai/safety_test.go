package ai

import (
	"bytes"
	"context"
	"github.com/djblackett/bootdev-hackathon/internal/config"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProvidersRejectInvalidReplies(t *testing.T) {
	for _, service := range []string{"openai", "relay", "ollama"} {
		for _, body := range []string{`{}`, `{"error":"MARKER"}`, `{"choices":[]}`, `{"done":true,"response":".txt","filename":".txt","choices":[{"message":{"content":".txt"},"finish_reason":"stop"}]}`, `{"filename":"../../x"}`, `{"filename":"CON"}`, `{"response":"   ","done":true}`, `{"filename":"budget-review"} {}`} {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
			client := backend{ctx: context.Background(), service: service, endpoint: server.URL, model: "explicit"}
			name, err := client.SuggestFilenameFromEvidence("budget review")
			server.Close()
			if name != "" || err == nil || strings.Contains(err.Error(), "MARKER") {
				t.Fatal(service, name, err)
			}
		}
	}
}

func TestProviderPrivacyAndLogs(t *testing.T) {
	var captured bytes.Buffer
	old := log.Writer()
	log.SetOutput(&captured)
	defer log.SetOutput(old)
	cfg := config.Config{OpenAIKey: "SECRET", ServerURL: "https://example.org", OllaHost: "https://example.org", Token: "SECRET", Provider: "openai"}
	if _, err := NewClient(cfg, false, "selected"); err == nil {
		t.Fatal("implicit backend")
	}
	cfg.External = true
	if _, err := NewClient(cfg, true, "selected"); err == nil {
		t.Fatal("remote Ollama accepted")
	}
	if _, err := NewClient(cfg, false, "selected"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(captured.String(), "SECRET") {
		t.Fatal("credential logged")
	}
}

func TestSelectedModel(t *testing.T) {
	for _, service := range []string{"openai", "ollama", "relay"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			if !bytes.Contains(data, []byte("selected-model")) {
				t.Error("wrong model")
			}
			io.WriteString(w, `{"choices":[{"message":{"content":"ocean-study"},"finish_reason":"stop"}],"done":true,"response":"ocean-study","filename":"ocean-study"}`)
		}))
		b := backend{ctx: context.Background(), service: service, endpoint: server.URL, model: "selected-model"}
		name, err := b.SuggestFilenameFromEvidence("Ocean Study")
		server.Close()
		if err != nil || name != "ocean-study" {
			t.Fatal(service, name, err)
		}
	}
}
