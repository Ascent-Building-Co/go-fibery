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
// Auth is an API key (New), sent as Authorization: Token {apiKey}, or OAuth
// access tokens from a token source (NewWithTokenSource), sent as Authorization:
// Bearer {token} (oauth.go). All requests target https://{domain}. The API rate limits at 3 req/s per token
// and 7 req/s per workspace: the client paces itself to 3 req/s by default
// (WithRateLimiter), and retries 429/5xx with backoff, waiting as long as a 429's
// Retry-After asks.
package fibery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/time/rate"
)

// Client talks to a single Fibery workspace.
type Client struct {
	tokenSource oauth2.TokenSource // credentials: an API key or OAuth tokens
	baseURL     string             // e.g. "https://my.fibery.io" (no trailing slash)
	hc          *http.Client

	limiter    RateLimiter   // paces every request (nil = none)
	delay      time.Duration // fixed pause before each request (0 = none)
	maxRetries int           // retries on 429/5xx/transport errors
	// graphQLFields is what GraphQL calls each database of a space,
	// once asked.
	graphQLFields sync.Map
}

// RateLimiter paces requests: Wait blocks until the next request may go, or ctx
// ends. *rate.Limiter satisfies it.
type RateLimiter interface {
	Wait(ctx context.Context) error
}

// DefaultRateLimit is Fibery's documented per-token limit, which a Client keeps
// to unless given another RateLimiter.
const DefaultRateLimit rate.Limit = 3

// Option configures a Client.
type Option func(*Client)

// New returns a Client for the given workspace domain (e.g. "my.fibery.io") and
// API key. The domain may be a bare host or a full URL; the scheme defaults to
// https. Use WithBaseURL to override entirely (e.g. for a local test server).
func New(domain, apiKey string, opts ...Option) *Client {
	// An API key is a token that never changes, of type "Token", which
	// oauth2.Token.Type passes through.
	key := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: apiKey, TokenType: "Token"})
	return NewWithTokenSource(domain, key, opts...)
}

// NewWithTokenSource returns a Client for the given workspace domain that
// authenticates with OAuth access tokens from ts. The source refreshes them: an
// oauth2.Config's TokenSource does, given a refresh token from the "offline"
// scope (see OAuthEndpoint).
func NewWithTokenSource(domain string, ts oauth2.TokenSource, opts ...Option) *Client {
	c := &Client{
		tokenSource: ts,
		baseURL:     normalizeBaseURL(domain),
		hc:          http.DefaultClient,
		limiter:     rate.NewLimiter(DefaultRateLimit, 1),
		maxRetries:  3,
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

// WithRateLimiter replaces the default pacing of DefaultRateLimit. Fibery also
// limits the whole workspace to 7 req/s, so clients for one workspace can share a
// limiter, such as rate.NewLimiter(7, 1), to stay under it together.
func WithRateLimiter(l RateLimiter) Option {
	return func(c *Client) {
		if l != nil {
			c.limiter = l
		}
	}
}

// WithNoRateLimiting turns pacing off: requests go at once, and a 429 is retried.
func WithNoRateLimiting() Option { return func(c *Client) { c.limiter = nil } }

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
// (if non-nil) receives the JSON-decoded 200 response. Every request waits for
// the rate limiter. Retries on 429/5xx and transport errors up to maxRetries
// with exponential backoff, or after a 429's Retry-After.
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
			if err := sleep(ctx, c.delay); err != nil {
				return err
			}
		}

		status, header, respBody, err := c.send(ctx, method, path, payload)
		var wait time.Duration
		var stop stopError
		switch {
		case errors.As(err, &stop):
			return stop.err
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
			wait = retryAfter(status, header)
		default:
			return &APIError{Status: status, Method: method, Path: path, Body: string(respBody)}
		}

		if attempt >= c.maxRetries {
			return lastErr
		}
		if wait > 0 {
			err = sleep(ctx, wait)
		} else {
			err = sleepBackoff(ctx, attempt)
		}
		if err != nil {
			return err
		}
	}
}

// send makes one request with the current credentials, after the rate limiter
// lets it go. An OAuth access token can expire between being read and being
// checked; on a 401, a source that refreshes on expiry hands over a new token,
// and send tries once more with it. An API key never changes, so its 401 stands.
// Errors from the limiter and the token source are not worth retrying, so they
// come back as stopError.
func (c *Client) send(ctx context.Context, method, path string, payload []byte) (int, http.Header, []byte, error) {
	if err := c.pace(ctx); err != nil {
		return 0, nil, nil, stopError{err}
	}
	auth, err := c.authorization()
	if err != nil {
		return 0, nil, nil, stopError{err}
	}
	status, header, body, err := c.attempt(ctx, method, path, auth, payload)
	if err != nil || status != http.StatusUnauthorized {
		return status, header, body, err
	}
	next, err := c.authorization()
	if err != nil || next == auth {
		return status, header, body, nil
	}
	if err := c.pace(ctx); err != nil {
		return 0, nil, nil, stopError{err}
	}
	return c.attempt(ctx, method, path, next, payload)
}

// stopError is an error do returns at once instead of retrying.
type stopError struct{ err error }

func (e stopError) Error() string { return e.err.Error() }
func (e stopError) Unwrap() error { return e.err }

// pace waits for the rate limiter, if there is one.
func (c *Client) pace(ctx context.Context) error {
	if c.limiter == nil {
		return nil
	}
	if err := c.limiter.Wait(ctx); err != nil {
		return fmt.Errorf("fibery: rate limiter: %w", err)
	}
	return nil
}

// authorization returns the Authorization header: the token source's current
// token with its type, "Token" for an API key and "Bearer" for OAuth.
func (c *Client) authorization() (string, error) {
	tok, err := c.tokenSource.Token()
	if err != nil {
		return "", fmt.Errorf("fibery: token: %w", err)
	}
	return tok.Type() + " " + tok.AccessToken, nil
}

func (c *Client) attempt(ctx context.Context, method, path, auth string, payload []byte) (int, http.Header, []byte, error) {
	var rdr io.Reader
	if payload != nil {
		rdr = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rdr)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("fibery: build request: %w", err)
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	if payload != nil {
		req.Header.Set("Accept", "application/json")
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, resp.Header, nil, err
	}
	return resp.StatusCode, resp.Header, b, nil
}

func retriable(status int) bool {
	return status == http.StatusTooManyRequests || (status >= 500 && status <= 599)
}

// retryAfter returns how long a 429's Retry-After header asks to wait, given in
// seconds or as an HTTP date; zero when there is none. Fibery does not document
// the header, so a 429 without it falls back to backoff.
func retryAfter(status int, h http.Header) time.Duration {
	if status != http.StatusTooManyRequests {
		return 0
	}
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}

func sleepBackoff(ctx context.Context, attempt int) error {
	base := time.Duration(1<<uint(attempt)) * 200 * time.Millisecond
	jitter := time.Duration(rand.Int63n(int64(150 * time.Millisecond)))
	return sleep(ctx, base+jitter)
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
