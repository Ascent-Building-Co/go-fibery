// Package fibery is a client for the Fibery.io HTTP API.
//
// It covers the documented core — Schema read (schema.go) and mutation
// (schema_write.go: creating databases/fields), Entities (entities.go), Views
// (views.go), Webhooks (webhooks.go), and History (history.go) — plus
// undocumented-but-observable endpoints for managing automation Buttons and Rules
// (automations.go) and triggering External Integration syncs (sync.go). Endpoints
// that are not part of Fibery's public API are marked as such in their doc
// comments and may change without notice.
//
// A single Client talks to one workspace. The multiplexed /api/commands endpoint
// (Schema, Entities) is driven through a typed envelope layer that checks each
// command's success flag (a command can fail with HTTP 200); Commands provides a
// raw escape hatch for command families not yet modeled here.
//
// Auth is the "Token" scheme: Authorization: Token {apiKey}. All requests target
// https://{domain}. The transport retries 429/5xx with backoff (the API rate
// limits at 3 req/s per token, 7 req/s per workspace).
package fibery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"time"
)

// Client talks to a single Fibery workspace.
type Client struct {
	token   string
	baseURL string // e.g. "https://my.fibery.io" (no trailing slash)
	hc      *http.Client

	delay      time.Duration // fixed pause before each request (0 = none)
	maxRetries int           // retries on 429/5xx/transport errors
}

// Option configures a Client.
type Option func(*Client)

// New returns a Client for the given workspace domain (e.g. "my.fibery.io") and
// API key. The domain may be a bare host or a full URL; the scheme defaults to
// https. Use WithBaseURL to override entirely (e.g. for a local test server).
func New(domain, token string, opts ...Option) *Client {
	c := &Client{
		token:      token,
		baseURL:    normalizeBaseURL(domain),
		hc:         http.DefaultClient,
		maxRetries: 3,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// WithHTTPClient sets the underlying HTTP client (e.g. the framework-injected
// client with tuned timeouts). Defaults to http.DefaultClient.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.hc = hc
		}
	}
}

// WithBaseURL overrides the computed https://{domain} base entirely.
func WithBaseURL(raw string) Option {
	return func(c *Client) { c.baseURL = strings.TrimRight(raw, "/") }
}

// WithDelay sets a fixed pause applied before every request (the upstream API
// has no backoff of its own; a small delay avoids hammering it in loops).
func WithDelay(d time.Duration) Option { return func(c *Client) { c.delay = d } }

// WithRetries sets how many times a request is retried on 429/5xx/transport
// errors (with exponential backoff). Zero disables retrying.
func WithRetries(n int) Option {
	return func(c *Client) {
		if n >= 0 {
			c.maxRetries = n
		}
	}
}

func normalizeBaseURL(domain string) string {
	d := strings.TrimRight(strings.TrimSpace(domain), "/")
	if d == "" {
		return ""
	}
	if strings.HasPrefix(d, "http://") || strings.HasPrefix(d, "https://") {
		return d
	}
	return "https://" + d
}

// APIError is returned for any non-200 response.
type APIError struct {
	Status int
	Method string
	Path   string
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("fibery: %s %s: status %d: %s", e.Method, e.Path, e.Status, e.Body)
}

// do performs an authenticated request. body (if non-nil) is JSON-encoded; out
// (if non-nil) receives the JSON-decoded 200 response. Retries on 429/5xx and
// transport errors up to maxRetries with exponential backoff.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("fibery: marshal request: %w", err)
		}
		payload = b
	}

	var lastErr error
	for attempt := 0; ; attempt++ {
		if c.delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(c.delay):
			}
		}

		status, respBody, err := c.attempt(ctx, method, path, payload)
		switch {
		case err != nil:
			lastErr = err
		case status == http.StatusOK:
			if out == nil {
				return nil
			}
			if err := json.Unmarshal(respBody, out); err != nil {
				return fmt.Errorf("fibery: decode response: %w", err)
			}
			return nil
		case retriable(status):
			lastErr = &APIError{Status: status, Method: method, Path: path, Body: string(respBody)}
		default:
			return &APIError{Status: status, Method: method, Path: path, Body: string(respBody)}
		}

		if attempt >= c.maxRetries {
			return lastErr
		}
		if err := sleepBackoff(ctx, attempt); err != nil {
			return err
		}
	}
}

func (c *Client) attempt(ctx context.Context, method, path string, payload []byte) (int, []byte, error) {
	var rdr io.Reader
	if payload != nil {
		rdr = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rdr)
	if err != nil {
		return 0, nil, fmt.Errorf("fibery: build request: %w", err)
	}
	req.Header.Set("Authorization", "Token "+c.token)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	if payload != nil {
		req.Header.Set("Accept", "application/json")
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, b, nil
}

func retriable(status int) bool {
	return status == http.StatusTooManyRequests || (status >= 500 && status <= 599)
}

func sleepBackoff(ctx context.Context, attempt int) error {
	base := time.Duration(1<<uint(attempt)) * 200 * time.Millisecond
	jitter := time.Duration(rand.Int63n(int64(150 * time.Millisecond)))
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(base + jitter):
		return nil
	}
}
