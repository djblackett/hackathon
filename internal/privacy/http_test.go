package privacy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBlock(t *testing.T) {
	for _, raw := range []string{"https://example.org", "http://127.0.0.1.example.org", "http://user@localhost", "http://localhost.example.org", "http://10.0.0.2", "http://[::ffff:192.0.2.1]", "http://localhost?secret=x"} {
		if _, err := Endpoint(raw, false); err == nil {
			t.Fatal(raw)
		}
	}
	var called atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/private" {
			called.Store(true)
		}
		http.Redirect(w, r, "/private", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	res, err := Client("test", false, time.Second).Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if called.Load() {
		t.Fatal("followed redirect")
	}
}

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestExternalAudit(t *testing.T) {
	attempts := []string{}
	ctx := Audit(context.Background(), func(name string) { attempts = append(attempts, name) })
	count := 0
	client := &http.Client{Transport: fakeTransport(func(*http.Request) (*http.Response, error) { count++; return nil, errors.New("offline") })}
	for _, allow := range []bool{false, true} {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://tika.example.org/meta", strings.NewReader("marker"))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = Protect(client, "tika", allow).Do(req)
	}
	if count != 1 || len(attempts) != 1 || attempts[0] != "tika@tika.example.org" {
		t.Fatal(attempts, count)
	}
}
