package privacy

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

type auditKey struct{}

func Audit(ctx context.Context, record func(string)) context.Context {
	return context.WithValue(ctx, auditKey{}, record)
}

func Endpoint(raw string, allow bool) (bool, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false, errors.New("invalid analysis endpoint")
	}
	ip, _ := netip.ParseAddr(u.Hostname())
	local := ip.IsLoopback() || strings.EqualFold(u.Hostname(), "localhost")
	if !local && (!allow || u.Scheme != "https") {
		return false, errors.New("external processing requires --allow-external and HTTPS")
	}
	return !local, nil
}

type policy struct {
	service   string
	allow     bool
	transport http.RoundTripper
}

func (p policy) RoundTrip(req *http.Request) (*http.Response, error) {
	external, err := Endpoint(req.URL.String(), p.allow)
	if err != nil {
		return nil, err
	}
	if !external && strings.EqualFold(req.URL.Hostname(), "localhost") {
		req = req.Clone(req.Context())
		port := req.URL.Port()
		req.URL.Host = "127.0.0.1"
		if port != "" {
			req.URL.Host += ":" + port
		}
	}
	if external && req.Body != nil {
		if record, ok := req.Context().Value(auditKey{}).(func(string)); ok {
			record(p.service + "@" + req.URL.Host)
		}
	}
	return p.transport.RoundTrip(req)
}

var direct = &http.Transport{MaxIdleConnsPerHost: 8, IdleConnTimeout: 30 * time.Second}

func Client(service string, allow bool, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return Protect(&http.Client{Timeout: timeout}, service, allow)
}

// Protect also wraps injected test transports. A custom dialer cannot bypass URL checks.
func Protect(client *http.Client, service string, allow bool) *http.Client {
	transport := client.Transport
	if transport == nil {
		transport = direct
	}
	timeout := client.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &http.Client{Timeout: timeout, Transport: policy{service, allow, transport}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
