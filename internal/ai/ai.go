package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/djblackett/bootdev-hackathon/internal/config"
	"github.com/djblackett/bootdev-hackathon/internal/privacy"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Client interface {
	SuggestFilename(string) (string, error)
	SuggestFilenameFromEvidence(string) (string, error)
}

type backend struct {
	ctx                           context.Context
	service, endpoint, model, key string
}

func NewClient(cfg config.Config, local bool, model string) (Client, error) {
	if cfg.Context == nil {
		cfg.Context = context.Background()
	}
	b := backend{ctx: cfg.Context, service: cfg.Provider, model: model}
	if strings.TrimSpace(model) == "" || len(model) > 128 || strings.ContainsAny(model, "\r\n\x00") {
		return nil, errors.New("explicit AI model required")
	}
	if local && cfg.Provider != "" {
		return nil, errors.New("conflicting AI providers")
	}
	if local {
		b.service = "ollama"
		b.endpoint = cfg.OllaHost
		if b.endpoint == "" {
			b.endpoint = "http://127.0.0.1:11434/api/generate"
		}
		if strings.ContainsAny(model, "/\\\\") || strings.Contains(strings.ToLower(model), "cloud") {
			return nil, errors.New("cloud model forbidden")
		}
	} else if cfg.External {
		switch cfg.Provider {
		case "openai":
			b.endpoint = "https://api.openai.com/v1/chat/completions"
			b.key = cfg.OpenAIKey
		case "relay":
			if cfg.ServerURL == "" {
				return nil, errors.New("relay URL required")
			}
			b.endpoint = strings.TrimRight(cfg.ServerURL, "/") + "/suggest-filename"
			b.key = cfg.Token
		}
		if b.key == "" || strings.ContainsAny(b.key, "\r\n") {
			return nil, errors.New("explicit provider and credential required")
		}
	}
	if local {
		u, err := url.Parse(b.endpoint)
		if err != nil || u.Path != "/api/generate" {
			return nil, errors.New("OLLAMA_HOST must point to the local /api/generate endpoint")
		}
	}
	if _, err := privacy.Endpoint(b.endpoint, !local && cfg.External); err != nil {
		return nil, err
	}
	return b, nil
}

func (b backend) SuggestFilename(content string) (string, error) {
	return b.SuggestFilenameFromEvidence(content)
}

var valid = regexp.MustCompile("^[a-zA-Z0-9]+([ _-][a-zA-Z0-9]+)*$")

func Valid(s string) bool {
	return len(s) <= 128 && valid.MatchString(s) && utils.ValidName(s) && utils.Sanitize(s) != ""
}

func (b backend) SuggestFilenameFromEvidence(content string) (string, error) {
	prompt := buildEvidencePrompt(content)
	payload := map[string]any{"model": b.model}
	switch b.service {
	case "ollama":
		payload["prompt"] = prompt
		payload["stream"] = false
		payload["options"] = map[string]int{"num_predict": 64}
	case "relay":
		payload["content"] = content
		payload["evidence_only"] = true
	case "openai":
		payload["messages"] = []map[string]string{{"role": "user", "content": prompt}}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(b.ctx, "POST", b.endpoint, bytes.NewReader(data))
	if err != nil {
		return "", errors.New("invalid request")
	}
	req.Header.Set("Content-Type", "application/json")
	if b.key != "" {
		req.Header.Set("Authorization", "Bearer "+b.key)
	}
	resp, err := privacy.Client(b.service, b.service != "ollama", 60*time.Second).Do(req)
	if err != nil {
		return "", errors.New("analysis request failed")
	}
	defer resp.Body.Close()
	invalid := errors.New("invalid analysis response")
	if resp.StatusCode != 200 {
		return "", invalid
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	var out struct {
		Error    json.RawMessage
		Filename string
		Response string
		Done     bool
		Choices  []struct {
			Message struct{ Content string }
			Finish  string `json:"finish_reason"`
		}
	}
	if err != nil || len(body) > 65536 || json.Unmarshal(body, &out) != nil || len(out.Error) > 0 {
		return "", invalid
	}
	name := ""
	switch b.service {
	case "ollama":
		if out.Done {
			name = out.Response
		}
	case "relay":
		name = out.Filename
	case "openai":
		if len(out.Choices) == 1 && out.Choices[0].Finish == "stop" {
			name = out.Choices[0].Message.Content
		}
	}
	name = strings.TrimSpace(name)
	if !Valid(name) {
		return "", invalid
	}
	return name, nil
}
