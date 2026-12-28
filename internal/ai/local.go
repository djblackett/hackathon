package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/privacy"
)

// Local asks a model on this computer for structured answers. Unlike Client it
// has no other provider to fall back to, and it refuses an installed name that
// stands for a cloud model.
type Local struct {
	base, model string
	http        *http.Client
}

// Prompt is one request. Schema limits the answer where the runtime can.
type Prompt struct {
	System, User string
	Schema       json.RawMessage
	Images       [][]byte
	MaxTokens    int
	Context      int // tokens; 0 means 4096
}

// Reply is the raw answer with the runtime's own measurements.
type Reply struct {
	Text    string
	In, Out int           // tokens
	Load    time.Duration // loading the model
	Read    time.Duration // processing the prompt
	Write   time.Duration // generating
	Total   time.Duration
}

const generatePath = "/api/generate"

var (
	errRemote     = errors.New("this model runs on another computer")
	errIncomplete = errors.New("the local model gave no complete answer")
)

// NewLocal checks that host is this computer and that the model is installed
// here. host is an OLLAMA_HOST value as elsewhere, or empty.
func NewLocal(ctx context.Context, host, model string) (*Local, error) {
	if host == "" {
		host = "http://127.0.0.1:11434" + generatePath
	}
	base, ok := strings.CutSuffix(host, generatePath)
	if !ok {
		return nil, errors.New("OLLAMA_HOST must point to the local /api/generate endpoint")
	}
	if _, err := privacy.Endpoint(host, false); err != nil {
		return nil, err
	}
	if strings.TrimSpace(model) == "" || len(model) > 128 || strings.ContainsAny(model, "\r\n\x00\\") {
		return nil, errors.New("explicit local model required")
	}
	if strings.Contains(strings.ToLower(model), "cloud") {
		return nil, errRemote
	}
	l := &Local{base: base, model: model, http: privacy.Client("ollama", false, 5*time.Minute)}
	var info struct {
		Error       json.RawMessage
		RemoteModel string `json:"remote_model"`
		RemoteHost  string `json:"remote_host"`
	}
	if err := l.post(ctx, "/api/show", map[string]any{"model": model}, 8<<20, &info); err != nil || len(info.Error) > 0 {
		return nil, errors.New("the local model is not installed or its service is not running")
	}
	if info.RemoteModel != "" || info.RemoteHost != "" {
		return nil, errRemote
	}
	return l, nil
}

// Ask sends one request. Answers are deterministic as far as the runtime
// allows. Errors never repeat what the model wrote.
func (l *Local) Ask(ctx context.Context, p Prompt) (Reply, error) {
	user := map[string]any{"role": "user", "content": p.User}
	if len(p.Images) > 0 {
		user["images"] = p.Images // encoded as base64
	}
	messages := []map[string]any{user}
	if p.System != "" {
		messages = append([]map[string]any{{"role": "system", "content": p.System}}, messages...)
	}
	if p.Context == 0 {
		p.Context = 4096
	}
	if p.MaxTokens == 0 {
		p.MaxTokens = 128
	}
	// Some models ship with penalties for repeating words, which would steer
	// answers away from the words in the evidence.
	options := map[string]any{"temperature": 0, "seed": 1, "num_predict": p.MaxTokens, "num_ctx": p.Context, "repeat_penalty": 1, "presence_penalty": 0, "frequency_penalty": 0}
	body := map[string]any{"model": l.model, "messages": messages, "stream": false, "think": false, "options": options}
	if p.Schema != nil {
		body["format"] = p.Schema
	}
	var out struct {
		Error   json.RawMessage
		Message struct {
			Content   string
			ToolCalls json.RawMessage `json:"tool_calls"`
		}
		Done        bool
		Reason      string        `json:"done_reason"`
		RemoteModel string        `json:"remote_model"`
		RemoteHost  string        `json:"remote_host"`
		In          int           `json:"prompt_eval_count"`
		Out         int           `json:"eval_count"`
		Load        time.Duration `json:"load_duration"`
		Read        time.Duration `json:"prompt_eval_duration"`
		Write       time.Duration `json:"eval_duration"`
		Total       time.Duration `json:"total_duration"`
	}
	if err := l.post(ctx, "/api/chat", body, 64<<10, &out); err != nil {
		return Reply{}, err
	}
	if out.RemoteModel != "" || out.RemoteHost != "" {
		return Reply{}, errRemote
	}
	r := Reply{In: out.In, Out: out.Out, Load: out.Load, Read: out.Read, Write: out.Write, Total: out.Total}
	if len(out.Error) > 0 || !out.Done || out.Reason != "" && out.Reason != "stop" || len(out.Message.ToolCalls) > 0 {
		return r, errIncomplete
	}
	r.Text = out.Message.Content
	return r, nil
}

func (l *Local) post(ctx context.Context, path string, body any, limit int64, into any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.base+path, bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := l.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("the local model service did not answer")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || resp.StatusCode != http.StatusOK || int64(len(raw)) > limit || json.Unmarshal(raw, into) != nil {
		return errIncomplete
	}
	return nil
}
