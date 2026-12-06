package shushu

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testHTTPClient(t *testing.T, base string) *Client {
	t.Helper()
	c, err := NewClient(Config{APIKey: "test-key", BaseURL: base})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestClientConfiguration(t *testing.T) {
	t.Setenv("SHUSHU_API_KEY", "")
	if _, err := NewClient(Config{}); err == nil {
		t.Fatal("expected an error for a missing API key")
	}
	t.Setenv("SHUSHU_API_KEY", "from-env")
	c, err := NewClient(Config{})
	if err != nil || c.apiKey != "from-env" || c.baseURL != "https://openapi.shushu.fan" || c.timeout != 30*time.Second {
		t.Fatal("unexpected default client configuration", err)
	}
	for _, cfg := range []Config{
		{APIKey: "line1\r\nline2"}, {Timeout: -time.Second}, {BaseURL: "/relative"},
		{BaseURL: "https://"}, {BaseURL: "https://u:p@localhost"}, {BaseURL: "file://local/x"},
		{BaseURL: "http://localhost?x=y"}, {BaseURL: "http://localhost#dest"},
	} {
		if _, err := NewClient(cfg); err == nil {
			t.Errorf("accepted invalid configuration %+v", cfg)
		}
	}
	var zero Client
	if _, err := zero.DailyPasswords(context.Background(), nil); err == nil {
		t.Fatal("uninitialized client unexpectedly succeeded")
	}
}

func TestClientWireMetadataAndConcurrentUse(t *testing.T) {
	const payload = "{\"passwords\":[{\"n\":\"大坝\",\"s\":\"0017\"}],\"new_id\":18446744073709551615}"
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/prefix/v1/df/daily_pwd" || r.Header.Get("Authorization") != "Bearer test-key" || r.Header.Get("Idempotency-Key") != "" || r.Header.Get("Accept") != "application/json" {
			t.Error("unexpected request path or headers", r.URL)
		}
		w.Header().Set("X-Request-Id", "current-attempt")
		w.Header().Set("Location", "/next")
		fmt.Fprint(w, payload)
	}))
	defer s.Close()
	c := testHTTPClient(t, s.URL+"/prefix/")
	if _, err := c.DailyPasswords(context.Background(), &RequestOptions{IdempotencyKey: "bad key"}); err == nil {
		t.Fatal("accepted invalid idempotency key")
	}
	const n = 12
	results := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			resp, err := c.DailyPasswords(context.Background(), nil)
			if err == nil && (resp.Status != 200 || resp.RequestID != "current-attempt" || resp.Location != "/next" || string(resp.RawBody) != payload ||
				len(resp.Body.Passwords) != 1 || resp.Body.Passwords[0].Password != "0017") {
				err = errors.New("response metadata, raw bytes or leading zeroes lost")
			}
			results <- err
		}()
	}
	for i := 0; i < n; i++ {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if calls.Load() != n {
		t.Fatalf("got %d requests, want %d", calls.Load(), n)
	}
}

func TestClientHTTPAndDecodingErrors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, code string
	}{
		{"duplicate", 409, `{"error":"request_already_submitted","request_id":"original"}`, "request_already_submitted"},
		{"limited", 429, `{"error":"account_rate_limit"}`, "account_rate_limit"},
		{"non JSON", 502, "<html>gateway unavailable</html>", "http_error"},
		{"malformed", 200, "{", "invalid_json_response"},
		{"concatenated", 200, "{} {}", "invalid_json_response"},
		{"null", 200, " null\n", "invalid_json_response"},
		{"wrong type", 200, `{"passwords":"invalid"}`, "invalid_json_response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "3")
				w.Header().Set("X-Request-Id", "this-attempt")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer s.Close()
			resp, err := testHTTPClient(t, s.URL).DailyPasswords(context.Background(), nil)
			var e *APIError
			if resp != nil || !errors.As(err, &e) || e.Status != tc.status || e.Code != tc.code || e.RequestID != "this-attempt" || e.RetryAfter != "3" || string(e.Body) != tc.body {
				t.Fatalf("unexpected error: %#v", err)
			}
		})
	}
}

func TestClientNeverFollowsRedirects(t *testing.T) {
	var forwarded atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { forwarded.Add(1) }))
	defer target.Close()
	for _, status := range []int{301, 302, 307, 308} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, status) }))
			defer s.Close()
			_, err := testHTTPClient(t, s.URL).ParseLoadout(context.Background(), "test-code", nil)
			var e *APIError
			if !errors.As(err, &e) || e.Status != status {
				t.Fatalf("expected redirect status %d, got %v", status, err)
			}
		})
	}
	if forwarded.Load() != 0 {
		t.Fatal("redirect target received an SDK request")
	}
}

func TestClientCustomTLSTransport(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.Header.Get("Authorization") != "Bearer local-test" {
			t.Error("expected an authenticated TLS request")
		}
		fmt.Fprint(w, `{"passwords":[]}`)
	}))
	defer s.Close()
	c, err := NewClient(Config{APIKey: "local-test", BaseURL: s.URL, Transport: s.Client().Transport})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := c.DailyPasswords(context.Background(), nil)
	if err != nil || reply.Body.Passwords == nil {
		t.Fatalf("custom TLS transport: %v", err)
	}
}

func TestClientLostConnectionDoesNotRepeatBusinessCall(t *testing.T) {
	for _, method := range []string{"GET", "POST"} {
		t.Run(method, func(t *testing.T) {
			var attempts atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/df/daily_pwd" {
					fmt.Fprint(w, "{}")
					return
				}
				if r.Method != method {
					t.Error("wrong method", r.Method)
				}
				if attempts.Add(1) > 1 {
					fmt.Fprint(w, "{}")
					return
				}
				_, _ = io.Copy(io.Discard, r.Body)
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.Close() // Simulate an accepted call whose reply is lost.
			}))
			defer s.Close()
			c := testHTTPClient(t, s.URL)
			if _, err := c.DailyPasswords(context.Background(), nil); err != nil {
				t.Fatal(err)
			}
			var err error
			if method == http.MethodPost {
				_, err = c.ParseLoadout(context.Background(), "test-code", &ParseLoadoutOptions{IdempotencyKey: "test-operation"})
			} else {
				_, err = c.MarketSnapshot(context.Background(), nil)
			}
			var e *APIError
			if !errors.As(err, &e) || e.Code != "network_error" || attempts.Load() != 1 {
				t.Fatalf("lost response: attempts=%d, error=%v", attempts.Load(), err)
			}
		})
	}
}

func TestClientCancellationAndIncompleteResponse(t *testing.T) {
	t.Run("cancel before send", func(t *testing.T) {
		s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("received canceled request") }))
		defer s.Close()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := testHTTPClient(t, s.URL).DailyPasswords(ctx, nil)
		var e *APIError
		if !errors.Is(err, context.Canceled) || !errors.As(err, &e) || e.Code != "request_canceled" {
			t.Fatal(err)
		}
	})
	t.Run("deadline", func(t *testing.T) {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
		defer s.Close()
		c, err := NewClient(Config{APIKey: "test", BaseURL: s.URL, Timeout: 100 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.DailyPasswords(context.Background(), nil)
		var e *APIError
		if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &e) || e.Code != "request_timeout" {
			t.Fatal(err)
		}
	})
	t.Run("partial response", func(t *testing.T) {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			w.Header().Set("X-Request-Id", "partial")
			fmt.Fprint(w, "{")
		}))
		defer s.Close()
		_, err := testHTTPClient(t, s.URL).DailyPasswords(context.Background(), nil)
		var e *APIError
		if !errors.Is(err, io.ErrUnexpectedEOF) || !errors.As(err, &e) || e.Status != 200 || e.RequestID != "partial" || string(e.Body) != "{" || !strings.Contains(e.Error(), "network_error") {
			t.Fatal(err)
		}
	})
}
