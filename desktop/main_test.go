//go:build !server

package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// What ui/measure.ts and measure.go add must not be in a release: it opens
// folders without asking and writes a file.
func TestNoMeasurementsInside(t *testing.T) {
	for _, name := range []string{"out/app.js", "ui/index.html"} {
		b, err := files.ReadFile(name)
		if err != nil || strings.Contains(string(b), "Probe") || strings.Contains(string(b), "measure.js") {
			t.Fatal(name, err)
		}
	}
	if _, name := script(); name != "out/app.js" {
		t.Fatal(name)
	}
}

func TestEmbeddedFiles(t *testing.T) {
	for _, path := range []string{"/", "/style.css", "/app.js", "/names.json", "/ui/index.html", "/job.json", "/app.js/other", "/../go.mod", "/out/app.js", "/private"} {
		w := httptest.NewRecorder()
		serveAsset(w, httptest.NewRequest("GET", path, nil))
		switch path {
		case "/", "/style.css", "/app.js":
			if w.Code != 200 || w.Body.Len() == 0 {
				t.Fatal(path, w.Code)
			}
		default:
			if w.Code != 404 {
				t.Fatal(path, w.Code)
			}
		}
		if path == "/" {
			if w.Header().Get("Content-Security-Policy") != "frame-ancestors 'none'" {
				t.Fatal("framing")
			}
			for _, directive := range []string{"default-src 'none'", "frame-src 'none'", "script-src 'self'", "connect-src 'self'"} {
				if !strings.Contains(w.Body.String(), directive) {
					t.Fatal(directive)
				}
			}
		}
	}
}

// The page starts in the chosen appearance. Nothing but the three words gets in.
func TestThePageStartsInItsAppearance(t *testing.T) {
	defer appearance.Store("system")
	for choice, want := range map[string]string{"system": `<html lang="en">`, "dark": `<html lang="en" data-theme="dark">`, "light": `<html lang="en" data-theme="light">`, `"><script>`: `<html lang="en">`} {
		appearance.Store(choice)
		w := httptest.NewRecorder()
		serveAsset(w, httptest.NewRequest("GET", "/", nil))
		if !strings.Contains(w.Body.String(), want) || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Error(choice, w.Body.String()[:60])
		}
	}
}
