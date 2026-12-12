package web

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// RetryPolicy decides whether an HTTP operation may be retried.
//
// Retries belong at the operation layer: idempotency depends on the
// method, body replayability, idempotency keys, and response
// classification — never configure automatic retries on every request.
type RetryPolicy interface {
	ShouldRetry(resp *http.Response, err error) bool
}

// ShouldRetryHTTP returns true for network errors, 408, 429, and
// 5xx responses. Other 4xx are permanent caller errors.
func ShouldRetryHTTP(resp *http.Response, err error) bool {
	if err != nil {
		return true
	}
	if resp == nil {
		return false
	}
	switch resp.StatusCode {
	case http.StatusRequestTimeout, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// RetryTransport retries transient failures for an operation chosen by the caller.
// Each retry clones the request and obtains a fresh body through GetBody.
// A request with a nonempty body and no GetBody is attempted once.
type RetryTransport struct {
	Next       http.RoundTripper
	Attempts   int
	Initial    time.Duration
	MaxDelay   time.Duration
	Sleep      func(ctx context.Context, d time.Duration) error
	JitterRand func() float64
}

// defaultRetryTransport is shared so the default connection pool survives
// successive RoundTrip calls. http.Transport supports concurrent use.
var defaultRetryTransport = Transport()

func (t *RetryTransport) next() http.RoundTripper {
	if t.Next != nil {
		return t.Next
	}
	return defaultRetryTransport
}

func (t *RetryTransport) sleep(ctx context.Context, d time.Duration) error {
	if t.Sleep != nil {
		return t.Sleep(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// RoundTrip executes the request, retrying transient failures with
// jittered exponential backoff. A valid Retry-After sets a minimum wait.
// If the wait exceeds the effective delay cap or cannot fit before the
// request deadline, the current response is returned with its body readable.
func (t *RetryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	attempts := t.Attempts
	if attempts < 1 {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, errors.New("retry transport: attempts must be positive")
	}
	next := t.next()
	ctx := req.Context()
	hasBody := req.Body != nil && req.Body != http.NoBody
	var err error
	attemptReq := req
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			if attemptReq.Body != nil {
				_ = attemptReq.Body.Close()
			}
			return nil, err
		}
		var resp *http.Response
		resp, err = next.RoundTrip(attemptReq)
		if err == nil && resp != nil && !ShouldRetryHTTP(resp, nil) {
			return resp, nil
		}
		if attempt == attempts || hasBody && req.GetBody == nil {
			return resp, err
		}
		wait, fits := t.retryDelay(resp, attempt, time.Now())
		if deadline, ok := ctx.Deadline(); ok && wait >= time.Until(deadline) && ctx.Err() == nil {
			fits = false
		}
		if !fits {
			return resp, err
		}
		if resp != nil && resp.Body != nil {
			// Even a one-byte drain can stall indefinitely after the headers.
			_ = resp.Body.Close()
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := t.sleep(ctx, wait); err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		attemptReq = req.Clone(ctx)
		if hasBody {
			body, bodyErr := req.GetBody()
			if bodyErr != nil {
				return nil, fmt.Errorf("retry transport: recreate request body: %w", bodyErr)
			}
			attemptReq.Body = body
		}
	}
	return nil, err
}

// retryDelay returns false when the server asks for longer than the delay cap.
func (t *RetryTransport) retryDelay(resp *http.Response, attempt int, now time.Time) (time.Duration, bool) {
	delay := t.Initial
	if delay < 1 {
		delay = 100 * time.Millisecond
	}
	maxDelay := t.MaxDelay
	if maxDelay <= 0 {
		maxDelay = delay
	}
	base := math.Min(float64(delay)*math.Pow(2, float64(attempt-1)), float64(maxDelay))
	var jitter float64
	if t.JitterRand != nil {
		jitter = t.JitterRand()
	} else {
		jitter = 0.5 + rand.Float64()*0.25 //nolint:gosec // jitter, not security
	}
	wait := time.Duration(base * jitter)
	if resp == nil {
		return wait, true
	}
	value := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if value == "" {
		return wait, true
	}
	if strings.Trim(value, "0123456789") == "" {
		seconds, err := strconv.ParseUint(value, 10, 64)
		if err != nil || seconds > uint64(maxDelay/time.Second) {
			return 0, false
		}
		return max(wait, time.Duration(seconds)*time.Second), true
	}
	if date, err := http.ParseTime(value); err == nil {
		serverWait := date.Sub(now)
		return max(wait, serverWait), serverWait <= maxDelay
	}
	return wait, true
}

// NewRetryClient returns an *http.Client whose transport retries
// transient failures. Wrap Transport() explicitly; do not rely on
// transport-level retries hiding caller errors.
func NewRetryClient(rt *RetryTransport) *http.Client {
	return &http.Client{Transport: rt}
}
