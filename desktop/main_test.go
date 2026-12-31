//go:build !server

package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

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
