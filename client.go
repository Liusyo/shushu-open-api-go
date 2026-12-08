// Package shushu provides a server-side client for the Shushu Open Platform API.
package shushu

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// Version is the SDK version, independent of the public API's /v1 path.
const Version = "0.4.0"

// Config configures a Client. The zero value reads SHUSHU_API_KEY and uses the public gateway.
type Config struct {
	APIKey  string
	BaseURL string
	Timeout time.Duration // Zero uses 30 seconds, including reading the body.
	// Transport optionally supplies a proxy, TLS configuration or test transport.
	// A custom transport is responsible for its own retry behavior.
	Transport http.RoundTripper
}

// Client is safe to share between goroutines when its transport is safe for concurrent use.
type Client struct {
	baseURL string
	apiKey  string
	timeout time.Duration
	http    *http.Client
}

// RequestOptions applies to calls that accept an Idempotency-Key header.
type RequestOptions struct {
	IdempotencyKey string
}

func (o *RequestOptions) key() string {
	if o == nil {
		return ""
	}
	return o.IdempotencyKey
}

// Data wraps endpoints whose JSON payload is nested under the data field.
type Data[T any] struct {
	Data T `json:"data"`
}

// Response contains the typed payload and the exact JSON received from the gateway.
type Response[T any] struct {
	Body      T
	RawBody   json.RawMessage
	Status    int
	RequestID string
	Location  string
}

// APIError describes an HTTP, transport or response-decoding failure.
// Status is zero before response headers arrive. Body may contain non-JSON text.
// For unsuccessful HTTP responses, RequestID identifies this attempt; a request_id
// inside Body can identify an earlier attempt.
type APIError struct {
	Status     int
	Code       string
	Message    string
	RequestID  string
	RetryAfter string
	Body       []byte
	cause      error
}

func (e *APIError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("shushu: HTTP %d (%s): %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("shushu: %s: %s", e.Code, e.Message)
}

func (e *APIError) Unwrap() error { return e.cause }

// NewClient creates a client without making a network request.
func NewClient(cfg Config) (*Client, error) {
	key := cfg.APIKey
	if key == "" {
		key = os.Getenv("SHUSHU_API_KEY")
	}
	key = strings.TrimSpace(key)
	if key == "" || strings.IndexFunc(key, func(r rune) bool { return r < '!' || r > '~' }) >= 0 {
		return nil, errors.New("shushu: provide a valid APIKey or set SHUSHU_API_KEY")
	}
	base := cfg.BaseURL
	if base == "" {
		base = "https://openapi.shushu.fan"
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(base, "?#") {
		return nil, errors.New("shushu: BaseURL must be an absolute HTTP(S) URL without credentials, query or fragment")
	}
	timeout := cfg.Timeout
	if timeout < 0 {
		return nil, errors.New("shushu: Timeout must be nonnegative")
	}
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	transport := cfg.Transport
	if transport == nil {
		// Even a GET can cost credits. A fresh HTTP/1 connection prevents net/http
		// from replaying a request when a reused connection dies before the reply.
		transport = &http.Transport{
			Proxy:             http.ProxyFromEnvironment,
			DisableKeepAlives: true,
			TLSNextProto:      map[string]func(string, *tls.Conn) http.RoundTripper{},
		}
	}
	return &Client{
		baseURL: strings.TrimRight(u.String(), "/"),
		apiKey:  key,
		timeout: timeout,
		http: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}, nil
}

var idempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

func request[T any](ctx context.Context, c *Client, method, path string, query url.Values, body any, key string) (*Response[T], error) {
	if c == nil || c.http == nil {
		return nil, errors.New("shushu: initialize the client with NewClient")
	}
	if ctx == nil {
		return nil, errors.New("shushu: provide a request context")
	}
	if key != "" && !idempotencyKeyPattern.MatchString(key) {
		return nil, errors.New("shushu: invalid Idempotency-Key (use 1–128 ASCII letters, digits, dot, underscore, colon or hyphen)")
	}
	target := c.baseURL + path
	if len(query) != 0 {
		target += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("shushu: encode request: %w", err)
		}
		reader = bytes.NewReader(payload)
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, transportError(err, nil)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		e := transportError(err, res)
		e.Body = raw
		return nil, e
	}
	id := res.Header.Get("X-Request-Id")
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var details struct {
			Code    string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &details)
		if details.Code == "" {
			details.Code = "http_error"
		}
		if details.Message == "" {
			details.Message = http.StatusText(res.StatusCode)
		}
		return nil, &APIError{Status: res.StatusCode, RequestID: id, Code: details.Code, Message: details.Message, RetryAfter: res.Header.Get("Retry-After"), Body: raw}
	}
	out := &Response[T]{RawBody: raw, Status: res.StatusCode, RequestID: id, Location: res.Header.Get("Location")}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		err = errors.New("expected a JSON response object, received null")
	} else {
		err = json.Unmarshal(raw, &out.Body)
	}
	if err != nil {
		return nil, &APIError{Status: res.StatusCode, RequestID: id, Code: "invalid_json_response", Message: err.Error(), RetryAfter: res.Header.Get("Retry-After"), Body: raw, cause: err}
	}
	return out, nil
}

func transportError(err error, res *http.Response) *APIError {
	e := &APIError{Code: "network_error", Message: err.Error(), cause: err}
	var timeout net.Error
	switch {
	case errors.Is(err, context.Canceled):
		e.Code = "request_canceled"
	case errors.As(err, &timeout) && timeout.Timeout():
		e.Code = "request_timeout"
	}
	if res != nil {
		e.Status = res.StatusCode
		e.RequestID = res.Header.Get("X-Request-Id")
		e.RetryAfter = res.Header.Get("Retry-After")
	}
	return e
}
