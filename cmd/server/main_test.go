package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/config"
)

func TestSuggestFilenameHandler(t *testing.T) {
	mux := testServerMux()
	body := []byte(`{"content":"Quarterly notes","model":"gpt-4o"}`)
	req := httptest.NewRequest(http.MethodPost, "/suggest-filename", bytes.NewReader(body))
	rec := httptest.NewRecorder()

	req.Header.Set("Authorization", "Bearer "+testToken)
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got FilenameResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Filename != "raw-quarterly-notes" {
		t.Fatalf("filename = %q", got.Filename)
	}
}

func TestSuggestFilenamesHandler(t *testing.T) {
	mux := testServerMux()
	body := []byte(`{"requests":[
		{"content":"Quarterly notes","model":"gpt-4o"},
		{"content":"detected_type: json","model":"gpt-4o","evidence_only":true},
		{"content":"Bad","model":"nope"}
	]}`)
	req := httptest.NewRequest(http.MethodPost, "/suggest-filenames", bytes.NewReader(body))
	rec := httptest.NewRecorder()

	req.Header.Set("Authorization", "Bearer "+testToken)
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got BatchFilenameResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Responses) != 3 {
		t.Fatalf("responses = %d, want 3", len(got.Responses))
	}
	if got.Responses[0].Filename != "raw-quarterly-notes" {
		t.Fatalf("first filename = %q", got.Responses[0].Filename)
	}
	if got.Responses[1].Filename != "evidence-detected-type-json" {
		t.Fatalf("second filename = %q", got.Responses[1].Filename)
	}
	if got.Responses[2].Error != "invalid model" {
		t.Fatalf("third error = %q", got.Responses[2].Error)
	}
}

func TestSuggestFilenamesRejectsEmptyBatch(t *testing.T) {
	mux := testServerMux()
	req := httptest.NewRequest(http.MethodPost, "/suggest-filenames", bytes.NewReader([]byte(`{"requests":[]}`)))
	rec := httptest.NewRecorder()

	req.Header.Set("Authorization", "Bearer "+testToken)
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

const testToken = "test-only-token-with-at-least-32-bytes"

func testServerMux() *http.ServeMux {
	mux := http.NewServeMux()
	registerHandlers(mux, config.Config{Token: testToken, Model: "gpt-4o"}, func(config.Config, bool, string) (ai.Client, error) {
		return fakeServerClient{}, nil
	})
	return mux
}

type fakeServerClient struct{}

func (fakeServerClient) SuggestFilename(content string) (string, error) {
	return "raw-" + slug(content), nil
}

func (fakeServerClient) SuggestFilenameFromEvidence(evidence string) (string, error) {
	return "evidence-" + slug(evidence), nil
}

func slug(value string) string {
	out := make([]rune, 0, len(value))
	lastDash := false
	for _, r := range value {
		switch {
		case r >= 'A' && r <= 'Z':
			out = append(out, r+'a'-'A')
			lastDash = false
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			out = append(out, r)
			lastDash = false
		default:
			if !lastDash && len(out) > 0 {
				out = append(out, '-')
				lastDash = true
			}
		}
	}
	if len(out) > 0 && out[len(out)-1] == '-' {
		out = out[:len(out)-1]
	}
	return string(out)
}
func TestRelayBoundary(t *testing.T) {
	mux := testServerMux()
	for _, status := range []int{401, 413, 429} {
		for i := 0; i < 12; i++ {
			body := "{}"
			if status == 413 {
				body = strings.Repeat("a", 65537)
			}
			r := httptest.NewRequest(http.MethodPost, "/suggest-filename", strings.NewReader(body))
			if status != 401 {
				r.Header.Set("Authorization", "Bearer "+testToken)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code == status {
				break
			}
			if status != 429 || i == 11 {
				t.Fatal(status, w.Code)
			}
		}
	}
}
