package ai

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func ollama(t *testing.T, show, chat string, seen *string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/api/show" {
			io.WriteString(w, show)
			return
		}
		if seen != nil {
			*seen = string(b)
		}
		io.WriteString(w, chat)
	}))
	t.Cleanup(s.Close)
	return s.URL + "/api/generate" // the form OLLAMA_HOST already has
}

func TestLocalAsksForAStructuredAnswer(t *testing.T) {
	var sent string
	host := ollama(t, `{"details":{}}`, `{"message":{"content":"{\"choice\":\"c1\"}"},"done":true,"done_reason":"stop","prompt_eval_count":90,"eval_count":7,"load_duration":5000000,"prompt_eval_duration":20000000,"eval_duration":30000000,"total_duration":60000000}`, &sent)
	l, err := NewLocal(t.Context(), host, "small:1b")
	if err != nil {
		t.Fatal(err)
	}
	r, err := l.Ask(t.Context(), Prompt{System: "rules", User: "data", Schema: json.RawMessage(`{"type":"object"}`), MaxTokens: 50})
	if err != nil || r.Text != `{"choice":"c1"}` || r.In != 90 || r.Out != 7 || r.Load.Milliseconds() != 5 || r.Read.Milliseconds() != 20 || r.Write.Milliseconds() != 30 {
		t.Fatalf("%+v, %v", r, err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(sent), &body); err != nil {
		t.Fatal(err)
	}
	if body["think"] != false || body["stream"] != false || body["format"] == nil || body["tools"] != nil {
		t.Errorf("%s", sent)
	}
	if o := body["options"].(map[string]any); o["temperature"] != 0.0 || o["num_predict"] != 50.0 || o["presence_penalty"] != 0.0 || o["repeat_penalty"] != 1.0 {
		t.Errorf("%v", o)
	}
}

func TestLocalRefusesModelsThatLeaveTheComputer(t *testing.T) {
	plain := `{"details":{}}`
	for name, c := range map[string]struct{ host, model string }{
		"alias of a cloud model": {ollama(t, `{"remote_model":"big","remote_host":"https://ollama.com"}`, `{}`, nil), "harmless"},
		"cloud tag":              {ollama(t, plain, `{}`, nil), "gemma4:cloud"},
		"other computer":         {"http://192.0.2.7:11434/api/generate", "small:1b"},
		"public host":            {"https://example.org/api/generate", "small:1b"},
		"no model":               {ollama(t, plain, `{}`, nil), ""},
		"other path":             {ollama(t, plain, `{}`, nil) + "/x", "small:1b"},
		"not installed":          {ollama(t, `{"error":"model 'small' not found"}`, `{}`, nil), "small"},
	} {
		if _, err := NewLocal(t.Context(), c.host, c.model); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestLocalReportsIncompleteAnswersWithoutTheirText(t *testing.T) {
	for _, chat := range []string{
		`{"error":"SECRET"}`, `{"message":{"content":"SECRET"},"done":false}`, `SECRET`,
		`{"message":{"content":"SECRET"},"done":true,"done_reason":"length"}`,
		`{"message":{"content":"SECRET"},"done":true,"done_reason":"stop","remote_host":"https://ollama.com"}`,
		`{"message":{"content":"SECRET","tool_calls":[{"function":{"name":"x"}}]},"done":true,"done_reason":"stop"}`,
	} {
		l, err := NewLocal(t.Context(), ollama(t, `{}`, chat, nil), "small:1b")
		if err != nil {
			t.Fatal(err)
		}
		if r, err := l.Ask(t.Context(), Prompt{User: "x"}); err == nil || r.Text != "" || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %+v, %v", chat, r, err)
		}
	}
}
