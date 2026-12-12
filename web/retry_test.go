package web_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dotcommander/gokart/web"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type closeTrackingBody struct {
	io.Reader
	closed bool
}

func (b *closeTrackingBody) Close() error { b.closed = true; return nil }

func TestRetryTransportInvalidAttemptsClosesBody(t *testing.T) {
	body := &closeTrackingBody{Reader: strings.NewReader("payload")}
	req, err := http.NewRequest(http.MethodPost, "http://example.test", body)
	if err != nil {
		t.Fatal(err)
	}
	rt := &web.RetryTransport{}
	if _, err := rt.RoundTrip(req); err == nil || !body.closed {
		t.Fatalf("error = %v, body closed = %t", err, body.closed)
	}
}

func TestRetryTransportDefaultReusesConnection(t *testing.T) {
	var connections atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	server.Start()
	defer server.Close()

	rt := &web.RetryTransport{Attempts: 1}
	for range 2 {
		req, err := http.NewRequest(http.MethodGet, server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := rt.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(io.Discard, resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if err := resp.Body.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if got := connections.Load(); got != 1 {
		t.Fatalf("connections = %d, want 1", got)
	}
}

func TestShouldRetryHTTP(t *testing.T) {
	t.Parallel()
	if !web.ShouldRetryHTTP(nil, errors.New("boom")) {
		t.Error("network error should retry")
	}
	for _, code := range []int{408, 429, 500, 502, 503, 504} {
		if !web.ShouldRetryHTTP(&http.Response{StatusCode: code}, nil) {
			t.Errorf("status %d should retry", code)
		}
	}
	for _, code := range []int{200, 400, 401, 403, 404, 422} {
		if web.ShouldRetryHTTP(&http.Response{StatusCode: code}, nil) {
			t.Errorf("status %d should not retry", code)
		}
	}
}

type reply struct {
	status int
	err    error
}

// This operation always reads the same destination. Record even rejected attempts
// so a retry to an unexpected URL remains visible to the caller.
type scriptedTransport struct {
	method, url string
	replies     []reply
	attempts    []string
}

func (s *scriptedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	attempt := req.Method + " " + req.URL.String()
	s.attempts = append(s.attempts, attempt)
	if req.Method != s.method || req.URL.String() != s.url {
		return nil, fmt.Errorf("unexpected request %s", attempt)
	}
	if len(s.replies) == 0 {
		return nil, fmt.Errorf("script exhausted for %s", attempt)
	}
	next := s.replies[0]
	s.replies = s.replies[1:]
	if next.err != nil {
		return nil, next.err
	}
	return &http.Response{StatusCode: next.status, Body: http.NoBody, Request: req}, nil
}

func ExampleRetryTransport() {
	const url = "https://inventory.example/items/42"
	next := &scriptedTransport{
		method: http.MethodGet, url: url,
		replies: []reply{{err: errors.New("connection reset")}, {status: 503}, {status: 200}},
	}
	var delays []time.Duration
	client := web.NewRetryClient(&web.RetryTransport{
		Next: next, Attempts: 3, Initial: time.Second, MaxDelay: 2 * time.Second,
		JitterRand: func() float64 { return 0.5 },
		Sleep: func(_ context.Context, delay time.Duration) error {
			delays = append(delays, delay)
			return nil
		},
	})
	resp, err := client.Get(url)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer resp.Body.Close()
	fmt.Printf("status %d after %d attempts, delays %v\n", resp.StatusCode, len(next.attempts), delays)
	// Output: status 200 after 3 attempts, delays [500ms 1s]
}

func TestScriptedTransportRejectsUnexpectedRequests(t *testing.T) {
	const url = "https://inventory.example/items/42"
	script := &scriptedTransport{method: http.MethodGet, url: url}
	for _, tc := range []struct{ method, url, want string }{
		{"GET", url + "/other", "unexpected request"},
		{"POST", url, "unexpected request"},
		{"GET", url, "script exhausted"},
	} {
		req, err := http.NewRequest(tc.method, tc.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := script.RoundTrip(req); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s %s: got %v, want %s", tc.method, tc.url, err, tc.want)
		}
	}
	if !slices.Equal(script.attempts, []string{"GET " + url + "/other", "POST " + url, "GET " + url}) {
		t.Fatalf("attempts = %q", script.attempts)
	}
}

func TestRetryTransportDoesNotRetry4xx(t *testing.T) {
	t.Parallel()
	calls := 0
	next := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	rt := &web.RetryTransport{Next: next, Attempts: 3, Initial: time.Millisecond,
		Sleep: func(context.Context, time.Duration) error { return nil }}
	req, _ := http.NewRequest(http.MethodGet, "http://example.com", nil)
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 404 {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestRetryTransportHonorsContextCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	next := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	rt := &web.RetryTransport{Next: next, Attempts: 3, Initial: time.Millisecond}
	req, _ := http.NewRequest(http.MethodGet, "http://example.com", nil)
	req = req.WithContext(ctx)
	_, err := rt.RoundTrip(req)
	if err == nil {
		t.Fatal("want context error")
	}
}

func TestRetryTransportReplaysRequestBody(t *testing.T) {
	t.Parallel()
	req, err := http.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	rt := &web.RetryTransport{
		Attempts: 3,
		Sleep:    func(context.Context, time.Duration) error { return nil },
		Next: roundTripFunc(func(attempt *http.Request) (*http.Response, error) {
			calls++
			if calls > 1 && attempt == req {
				t.Error("retry reused the original request")
			}
			body, err := io.ReadAll(attempt.Body)
			if err != nil {
				t.Fatal(err)
			}
			if err := attempt.Body.Close(); err != nil {
				t.Fatal(err)
			}
			if string(body) != "payload" {
				t.Errorf("attempt %d payload = %q", calls, body)
			}
			status := http.StatusServiceUnavailable
			if calls == 3 {
				status = http.StatusOK
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("response"))}, nil
		}),
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if calls != 3 || resp.StatusCode != http.StatusOK {
		t.Fatalf("calls = %d, status = %d", calls, resp.StatusCode)
	}
}

func TestRetryTransportReturnsNonReplayableResponse(t *testing.T) {
	t.Parallel()
	req, err := http.NewRequest(http.MethodPost, "http://example.com", io.NopCloser(strings.NewReader("payload")))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	rt := &web.RetryTransport{
		Attempts: 3,
		Sleep: func(context.Context, time.Duration) error {
			t.Error("non-replayable request entered backoff")
			return nil
		},
		Next: roundTripFunc(func(attempt *http.Request) (*http.Response, error) {
			calls++
			_ = attempt.Body.Close()
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("retry later"))}, nil
		}),
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "retry later" || calls != 1 {
		t.Fatalf("calls = %d, body = %q, err = %v", calls, body, err)
	}
}

func TestRetryTransportReturnsBodyReplayError(t *testing.T) {
	t.Parallel()
	req, err := http.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("replay failed")
	req.GetBody = func() (io.ReadCloser, error) { return nil, boom }
	calls := 0
	rt := &web.RetryTransport{
		Attempts: 2,
		Sleep:    func(context.Context, time.Duration) error { return nil },
		Next: roundTripFunc(func(attempt *http.Request) (*http.Response, error) {
			calls++
			_ = attempt.Body.Close()
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("retry later"))}, nil
		}),
	}
	resp, err := rt.RoundTrip(req)
	if !errors.Is(err, boom) || resp != nil || calls != 1 {
		t.Fatalf("calls = %d, response = %v, err = %v", calls, resp, err)
	}
}

func TestRetryTransportServerDelay(t *testing.T) {
	const local = 100 * time.Millisecond

	for _, tc := range []struct {
		name   string
		header string
		budget time.Duration
		wait   time.Duration // zero means return the first response
	}{
		{"seconds", "5", time.Minute, 5 * time.Second},
		{"date", "future date", time.Minute, 7 * time.Second},
		{"past date", "past date", time.Minute, local},
		{"zero", "0", time.Minute, local},
		{"malformed", "+2", time.Minute, local},
		{"above cap", "11", time.Minute, 0},
		{"overflow", "9999999999999999999999999", time.Minute, 0},
		{"above deadline", "5", 2 * time.Second, 0},
		{"at deadline", "5", 5 * time.Second, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				header := tc.header
				switch header {
				case "future date":
					header = time.Now().Add(7 * time.Second).UTC().Format(http.TimeFormat)
				case "past date":
					header = time.Now().Add(-time.Minute).UTC().Format(http.TimeFormat)
				}
				ctx, cancel := context.WithTimeout(context.Background(), tc.budget)
				defer cancel()
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.test/", nil)
				if err != nil {
					t.Fatal(err)
				}
				var calls int
				var waits []time.Duration
				rt := web.RetryTransport{
					Attempts: 2, Initial: local, MaxDelay: 10 * time.Second,
					JitterRand: func() float64 { return 1 },
					Sleep:      func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil },
					Next: roundTripFunc(func(r *http.Request) (*http.Response, error) {
						calls++
						if calls == 2 {
							return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: r}, nil
						}
						return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {header}}, Body: io.NopCloser(strings.NewReader("back off")), Request: r}, nil
					}),
				}
				resp, err := rt.RoundTrip(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				if tc.wait != 0 {
					if calls != 2 || resp.StatusCode != http.StatusOK || !slices.Equal(waits, []time.Duration{tc.wait}) {
						t.Errorf("calls=%d status=%d waits=%v", calls, resp.StatusCode, waits)
					}
					return
				}
				body, err := io.ReadAll(resp.Body)
				if err != nil || calls != 1 || len(waits) != 0 || resp.StatusCode != http.StatusTooManyRequests || string(body) != "back off" {
					t.Errorf("calls=%d waits=%v status=%d body=%q err=%v", calls, waits, resp.StatusCode, body, err)
				}
			})
		})
	}
}
