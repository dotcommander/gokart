package web_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dotcommander/gokart/web"
)

type forbiddenDrain struct{ t *testing.T }

func (r forbiddenDrain) Read([]byte) (int, error) {
	r.t.Error("read from a discarded response; the peer may never send a byte")
	return 0, io.EOF
}

func TestRetryTransportClosesWithoutDraining(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"exhausted", "cancel during backoff"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://example.test", nil)
			if err != nil {
				t.Fatal(err)
			}
			first := &closeTrackingBody{Reader: forbiddenDrain{t}}
			last := &closeTrackingBody{Reader: strings.NewReader("busy")}
			calls := 0
			rt := &web.RetryTransport{
				Attempts: 2,
				Next: roundTripFunc(func(*http.Request) (*http.Response, error) {
					calls++
					body := first
					if calls > 1 {
						body = last
					}
					return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: body}, nil
				}),
				Sleep: func(context.Context, time.Duration) error {
					if !first.closed {
						t.Error("discarded response still open during backoff")
					}
					if mode == "cancel during backoff" {
						cancel()
					}
					return nil
				},
			}
			resp, err := rt.RoundTrip(req)
			if mode == "cancel during backoff" {
				if err != context.Canceled || resp != nil || calls != 1 || !first.closed {
					t.Fatalf("resp=%v err=%v calls=%d closed=%t", resp, err, calls, first.closed)
				}
				return
			}
			if err != nil || resp == nil || resp.Body != last || last.closed || !first.closed {
				t.Fatalf("resp=%v err=%v closed=%t/%t", resp, err, first.closed, last.closed)
			}
			t.Cleanup(func() { _ = resp.Body.Close() })
			data, err := io.ReadAll(io.LimitReader(resp.Body, 5))
			if err != nil || string(data) != "busy" {
				t.Fatalf("terminal body=%q err=%v", data, err)
			}
		})
	}
}
