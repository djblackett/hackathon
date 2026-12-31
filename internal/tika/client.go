package tika

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/djblackett/bootdev-hackathon/internal/privacy"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const defaultTimeout = 15 * time.Second

type Client struct {
	baseURL    string
	httpClient *http.Client
}

type Extraction struct {
	Text     string
	Metadata map[string]string
	Warnings []string
}

func NewClient(baseURL string) (*Client, error) {
	return WithPolicy(baseURL, false, defaultTimeout)
}

func WithPolicy(baseURL string, allow bool, timeout time.Duration) (*Client, error) {
	if _, err := privacy.Endpoint(baseURL, allow); err != nil {
		return nil, err
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), httpClient: privacy.Client("tika", allow, timeout)}, nil
}

func NewClientWithHTTPClient(baseURL string, httpClient *http.Client) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("empty tika url")
	}
	if httpClient == nil || httpClient.Transport == nil {
		return WithPolicy(baseURL, false, defaultTimeout)
	}
	return &Client{
		baseURL:    baseURL,
		httpClient: privacy.Protect(httpClient, "tika", false),
	}, nil
}

func (c *Client) ExtractFile(ctx context.Context, path string) (Extraction, error) {
	if err := utils.CheckPath(path); err != nil {
		return Extraction{}, err
	}
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 64<<20 {
		return Extraction{}, fmt.Errorf("a file for Tika must be a regular one of up to 64 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return Extraction{}, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(st, actual) {
		return Extraction{}, fmt.Errorf("the file changed before it was sent to Tika")
	}
	data, err := io.ReadAll(io.LimitReader(f, (64<<20)+1))
	if len(data) > 64<<20 {
		return Extraction{}, fmt.Errorf("more than 64 MiB for Tika")
	}
	if err != nil {
		return Extraction{}, err
	}

	text, textErr := c.put(ctx, "/tika", data, "text/plain")
	metadata, metaErr := c.extractMetadata(ctx, data)
	if textErr != nil && metaErr != nil {
		return Extraction{}, fmt.Errorf("tika text extraction failed: %v; metadata extraction failed: %w", textErr, metaErr)
	}
	if textErr != nil {
		return Extraction{
			Metadata: metadata,
			Warnings: []string{
				"tika text extraction failed: " + textErr.Error(),
			},
		}, nil
	}
	if metaErr != nil {
		return Extraction{
			Text: text,
			Warnings: []string{
				"tika metadata extraction failed: " + metaErr.Error(),
			},
		}, nil
	}
	return Extraction{Text: text, Metadata: metadata}, nil
}

func (c *Client) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/tika", nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("tika health returned %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) extractMetadata(ctx context.Context, data []byte) (map[string]string, error) {
	body, err := c.put(ctx, "/meta", data, "application/json")
	if err != nil {
		return nil, err
	}

	var object map[string]any
	if err := json.Unmarshal([]byte(body), &object); err == nil {
		return flattenMetadata(object), nil
	}

	var list []map[string]any
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return map[string]string{}, nil
	}
	return flattenMetadata(list[0]), nil
}

func (c *Client) put(ctx context.Context, endpoint string, data []byte, accept string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.baseURL+endpoint, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", accept)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("tika failed with HTTP %d", resp.StatusCode)
	}

	limited, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if len(limited) > 1<<20 {
		return "", fmt.Errorf("the answer of Tika is too large")
	}
	if err != nil {
		return "", err
	}
	return string(limited), nil
}

func flattenMetadata(values map[string]any) map[string]string {
	out := map[string]string{}
	for key, value := range values {
		switch v := value.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				out[key] = strings.TrimSpace(v)
			}
		case []any:
			parts := make([]string, 0, len(v))
			for _, item := range v {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					parts = append(parts, strings.TrimSpace(s))
				}
			}
			if len(parts) > 0 {
				out[key] = strings.Join(parts, ", ")
			}
		default:
			if value != nil {
				out[key] = strings.TrimSpace(fmt.Sprint(value))
			}
		}
	}
	return out
}
