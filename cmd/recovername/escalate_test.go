package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

func savedReport(t *testing.T) string {
	t.Helper()
	r := &evidence.Reading{Outcome: evidence.ReadText, Words: 20, Trusted: 20}
	for _, h := range []string{"Exact location of amendment", "Harbour dredging survey"} {
		r.Layout = append(r.Layout, evidence.Item{Fact: evidence.Fact{Producer: "ocr:test", Role: evidence.RoleHeading, Origin: evidence.OriginInferred, Text: h, Reliability: .95}, Channel: evidence.ChannelRecognised, Strength: evidence.Fair, Method: "test"})
	}
	b, err := json.Marshal(app.SuggestReport{Files: []app.Suggestion{{FileEvidence: evidence.FileEvidence{Path: "scan.png", DetectedMIME: "image/png", Reading: r, Visual: &evidence.Visual{Outcome: evidence.ReadText}}}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "report.json")
	mustWriteFile(t, path, string(b))
	return path
}

func capture(t *testing.T, args ...string) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old }()
	err = runApp(append([]string{"recovername"}, args...))
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b), err
}

func TestEscalateCommand(t *testing.T) {
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path == "/api/show" {
			io.WriteString(w, `{}`)
			return
		}
		io.WriteString(w, `{"message":{"content":"{\"choice\":\"c2\"}"},"done":true,"done_reason":"stop"}`)
	}))
	defer s.Close()
	t.Setenv("OLLAMA_HOST", s.URL+"/api/generate")
	path := savedReport(t)

	out, err := capture(t, "escalate", path)
	if err != nil || calls != 0 || !strings.Contains(out, "competing-names") || !strings.Contains(out, "no model was used") {
		t.Fatalf("calls=%d %v\n%s", calls, err, out)
	}
	out, err = capture(t, "escalate", "--model", "small:1b", path)
	if err != nil || calls != 2 || !strings.Contains(out, `model=harbour-dredging-survey`) || !strings.Contains(out, "exact-location-of-amendment") {
		t.Fatalf("calls=%d %v\n%s", calls, err, out)
	}
	for _, bad := range [][]string{{}, {"--policy", "x", path}, {"--task", "x", path}, {"--detail", "9", path}, {"--task", "refine", path}, {path + ".missing"}, {"--model", "big:cloud", path}} {
		if _, err := capture(t, append([]string{"escalate"}, bad...)...); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}
