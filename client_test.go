package fibery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/time/rate"
)

func TestNormalizeBaseURL(t *testing.T) {
	cases := map[string]string{
		"my.fibery.io":          "https://my.fibery.io",
		"https://my.fibery.io/": "https://my.fibery.io",
		"http://localhost:8080": "http://localhost:8080",
		"":                      "",
	}
	for in, want := range cases {
		if got := normalizeBaseURL(in); got != want {
			t.Errorf("normalizeBaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDoAuthAndDecode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Token secret" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json; charset=utf-8" {
			t.Errorf("Content-Type = %q", got)
		}
		body, _ := io.ReadAll(r.Body)
		var in map[string]any
		_ = json.Unmarshal(body, &in)
		if in["ping"] != "pong" {
			t.Errorf("request body = %s", body)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := New("x", "secret", WithBaseURL(srv.URL))
	var out map[string]any
	if err := c.do(context.Background(), "POST", "/api/commands", map[string]any{"ping": "pong"}, &out); err != nil {
		t.Fatalf("do: %v", err)
	}
	if out["ok"] != true {
		t.Errorf("out = %v", out)
	}
}

func TestDoNon200IsAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadRequest)
	}))
	defer srv.Close()

	c := New("x", "secret", WithBaseURL(srv.URL), WithRetries(0))
	err := c.do(context.Background(), "GET", "/x", nil, nil)
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("want *APIError, got %T: %v", err, err)
	}
	if apiErr.Status != http.StatusBadRequest {
		t.Errorf("status = %d", apiErr.Status)
	}
}

func TestDoRetriesOn500ThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c := New("x", "secret", WithBaseURL(srv.URL), WithRetries(2))
	if err := c.do(context.Background(), "GET", "/x", nil, &map[string]any{}); err != nil {
		t.Fatalf("do: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("server calls = %d, want 2 (1 fail + 1 success)", got)
	}
}

// tokenSeq hands out its access tokens in turn, then repeats the last.
type tokenSeq struct {
	tokens []string
	calls  int
}

func (s *tokenSeq) Token() (*oauth2.Token, error) {
	i := min(s.calls, len(s.tokens)-1)
	s.calls++
	return &oauth2.Token{AccessToken: s.tokens[i], TokenType: "bearer"}, nil
}

// authServer accepts only the Authorization header want, counting every call.
func authServer(t *testing.T, want string, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != want {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
}

func TestOAuthSendsTheBearerToken(t *testing.T) {
	var calls atomic.Int32
	srv := authServer(t, "Bearer abc", &calls)
	defer srv.Close()

	c := NewWithTokenSource("x", &tokenSeq{tokens: []string{"abc"}}, WithBaseURL(srv.URL))
	if err := c.do(context.Background(), "GET", "/x", nil, nil); err != nil {
		t.Fatalf("do: %v", err)
	}
}

// A token that expired between being read and being checked is replaced once
// by the source's refreshed token, without counting as a retry.
func TestOAuthRetriesA401WithARefreshedToken(t *testing.T) {
	var calls atomic.Int32
	srv := authServer(t, "Bearer new", &calls)
	defer srv.Close()

	c := NewWithTokenSource("x", &tokenSeq{tokens: []string{"old", "new"}}, WithBaseURL(srv.URL), WithRetries(0))
	if err := c.do(context.Background(), "GET", "/x", nil, nil); err != nil {
		t.Fatalf("do: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("server calls = %d, want 2", got)
	}
}

func TestOAuthA401WithTheSameTokenFails(t *testing.T) {
	var calls atomic.Int32
	srv := authServer(t, "Bearer other", &calls)
	defer srv.Close()

	c := NewWithTokenSource("x", &tokenSeq{tokens: []string{"same"}}, WithBaseURL(srv.URL))
	err := c.do(context.Background(), "GET", "/x", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusUnauthorized {
		t.Fatalf("want a 401 APIError, got %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("server calls = %d, want 1", got)
	}
}

type failingSource struct{ err error }

func (s failingSource) Token() (*oauth2.Token, error) { return nil, s.err }

func TestTokenSourceErrorsAreNotRetried(t *testing.T) {
	var calls atomic.Int32
	srv := authServer(t, "", &calls)
	defer srv.Close()

	revoked := errors.New("refresh token revoked")
	c := NewWithTokenSource("x", failingSource{revoked}, WithBaseURL(srv.URL), WithRetries(3))
	if err := c.do(context.Background(), "GET", "/x", nil, nil); !errors.Is(err, revoked) {
		t.Fatalf("want the token source's error, got %v", err)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("server calls = %d, want 0", got)
	}
}

func TestNewPacesToFiberysLimit(t *testing.T) {
	l, ok := New("x", "secret").limiter.(*rate.Limiter)
	if !ok || l.Limit() != DefaultRateLimit || l.Burst() != 1 {
		t.Fatalf("default limiter = %#v", New("x", "secret").limiter)
	}
	if c := New("x", "secret", WithNoRateLimiting()); c.limiter != nil {
		t.Errorf("WithNoRateLimiting left a limiter: %#v", c.limiter)
	}
}

// countingLimiter lets every request go, counting them, or fails with err.
type countingLimiter struct {
	waits atomic.Int32
	err   error
}

func (l *countingLimiter) Wait(context.Context) error {
	l.waits.Add(1)
	return l.err
}

func TestEveryRequestWaitsForTheRateLimiter(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	limiter := &countingLimiter{}
	c := New("x", "secret", WithBaseURL(srv.URL), WithRetries(1), WithRateLimiter(limiter))
	if err := c.do(context.Background(), "GET", "/x", nil, nil); err != nil {
		t.Fatalf("do: %v", err)
	}
	if got := limiter.waits.Load(); got != 2 {
		t.Errorf("limiter waits = %d, want 2 (the request and its retry)", got)
	}
}

func TestARateLimiterErrorStopsTheRequest(t *testing.T) {
	var calls atomic.Int32
	srv := authServer(t, "Token secret", &calls)
	defer srv.Close()

	limiter := &countingLimiter{err: context.DeadlineExceeded}
	c := New("x", "secret", WithBaseURL(srv.URL), WithRetries(3), WithRateLimiter(limiter))
	if err := c.do(context.Background(), "GET", "/x", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want the limiter's error, got %v", err)
	}
	if calls.Load() != 0 || limiter.waits.Load() != 1 {
		t.Errorf("server calls = %d, limiter waits = %d; want 0 and 1", calls.Load(), limiter.waits.Load())
	}
}

func TestRetryAfter(t *testing.T) {
	header := func(v string) http.Header {
		h := http.Header{}
		if v != "" {
			h.Set("Retry-After", v)
		}
		return h
	}
	if got := retryAfter(http.StatusTooManyRequests, header("2")); got != 2*time.Second {
		t.Errorf("seconds: got %v", got)
	}
	at := time.Now().Add(3 * time.Second).UTC().Format(http.TimeFormat)
	if got := retryAfter(http.StatusTooManyRequests, header(at)); got <= time.Second || got > 3*time.Second {
		t.Errorf("HTTP date: got %v", got)
	}
	for name, tc := range map[string]struct {
		status int
		value  string
	}{
		"no header":    {http.StatusTooManyRequests, ""},
		"not a 429":    {http.StatusServiceUnavailable, "5"},
		"unreadable":   {http.StatusTooManyRequests, "soon"},
		"date gone by": {http.StatusTooManyRequests, time.Now().Add(-time.Minute).UTC().Format(http.TimeFormat)},
	} {
		if got := retryAfter(tc.status, header(tc.value)); got != 0 {
			t.Errorf("%s: got %v, want 0", name, got)
		}
	}
}

// An API key never changes, so a 401 with it is not sent again.
func TestAnAPIKeys401IsNotResent(t *testing.T) {
	var calls atomic.Int32
	srv := authServer(t, "Token right", &calls)
	defer srv.Close()

	c := New("x", "wrong", WithBaseURL(srv.URL))
	err := c.do(context.Background(), "GET", "/x", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusUnauthorized {
		t.Fatalf("want a 401 APIError, got %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("server calls = %d, want 1", got)
	}
}
