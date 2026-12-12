package cache

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// missOnlyHook keeps these concurrency tests independent of a Redis server.
type missOnlyHook struct{}

func (missOnlyHook) DialHook(next redis.DialHook) redis.DialHook { return next }
func (missOnlyHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (missOnlyHook) ProcessHook(redis.ProcessHook) redis.ProcessHook {
	return func(_ context.Context, cmd redis.Cmder) error {
		switch cmd := cmd.(type) {
		case *redis.StringCmd:
			cmd.SetErr(redis.Nil)
			return redis.Nil
		case *redis.StatusCmd:
			cmd.SetVal("OK")
			return nil
		default:
			return fmt.Errorf("unexpected Redis command %s", cmd.Name())
		}
	}
}

func TestRememberMethodsUseIndependentFlights(t *testing.T) {
	t.Parallel()
	for _, jsonFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("json-first=%t", jsonFirst), func(t *testing.T) {
			t.Parallel()
			client := redis.NewClient(&redis.Options{
				Dialer: func(context.Context, string, string) (net.Conn, error) {
					return nil, fmt.Errorf("unexpected Redis connection")
				},
			})
			client.AddHook(missOnlyHook{})
			t.Cleanup(func() { _ = client.Close() })
			c := &Cache{client: client}
			ctx := context.Background()
			firstEntered := make(chan struct{})
			secondEntered := make(chan struct{})
			release := make(chan struct{})
			results := make(chan error, 2)
			call := func(json bool, entered chan struct{}, block bool) {
				defer func() {
					if p := recover(); p != nil {
						results <- fmt.Errorf("cache fill panicked: %v", p)
					}
				}()
				fn := func() (any, error) {
					close(entered)
					if block {
						<-release
					}
					return "value", nil
				}
				if json {
					var value string
					err := c.RememberJSON(ctx, "x", time.Minute, &value, fn)
					if err == nil && value != "value" {
						err = fmt.Errorf("JSON value = %q", value)
					}
					results <- err
					return
				}
				value, err := c.Remember(ctx, "json:x", time.Minute, fn)
				if err == nil && value != "value" {
					err = fmt.Errorf("string value = %q", value)
				}
				results <- err
			}
			go call(jsonFirst, firstEntered, true)
			<-firstEntered
			go call(!jsonFirst, secondEntered, false)
			independent := false
			select {
			case <-secondEntered:
				independent = true
			case <-time.After(5 * time.Second):
			}
			close(release)
			for range 2 {
				if err := <-results; err != nil {
					t.Error(err)
				}
			}
			if !independent {
				t.Error("distinct Redis keys shared an in-flight computation")
			}
		})
	}
}

type failedRecheckHook struct {
	missOnlyHook
	calls int
	err   error
}

func (h *failedRecheckHook) ProcessHook(redis.ProcessHook) redis.ProcessHook {
	return func(_ context.Context, cmd redis.Cmder) error {
		h.calls++
		if cmd.Name() != "get" {
			return fmt.Errorf("unexpected command %s", cmd.Name())
		}
		if h.calls == 1 {
			return redis.Nil
		}
		return h.err
	}
}

func TestRememberRecheckError(t *testing.T) {
	for _, method := range []string{"Remember", "RememberJSON"} {
		t.Run(method, func(t *testing.T) {
			client := redis.NewClient(&redis.Options{})
			defer client.Close()
			hook := &failedRecheckHook{err: context.DeadlineExceeded}
			client.AddHook(hook)
			c := &Cache{client: client}
			load := func() (any, error) {
				t.Error("loader called after failed recheck")
				return "replacement", nil
			}
			var err error
			if method == "Remember" {
				_, err = c.Remember(t.Context(), "key", time.Minute, load)
			} else {
				var dest string
				err = c.RememberJSON(t.Context(), "key", time.Minute, &dest, load)
			}
			if err != hook.err || hook.calls != 2 {
				t.Fatalf("got err=%v commands=%d, want recheck error after two GETs", err, hook.calls)
			}
		})
	}
}
