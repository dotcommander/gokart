package cache

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestRememberFollowerCancellation(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"Remember", "RememberJSON"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			// Redis setup may use the process-wide resolver. Only run our
			// hooked, network-free operations inside the synctest bubble.
			client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6379"})
			client.AddHook(missOnlyHook{})
			t.Cleanup(func() { _ = client.Close() })
			c := &Cache{client: client}
			synctest.Test(t, func(t *testing.T) {
				entered, release := make(chan struct{}), make(chan struct{})
				load := func() (any, error) {
					close(entered)
					<-release
					return "filled", nil
				}
				type result struct {
					value string
					err   error
				}
				start := func(ctx context.Context) <-chan result {
					out := make(chan result, 1)
					go func() {
						var r result
						if method == "Remember" {
							r.value, r.err = c.Remember(ctx, "key", time.Minute, load)
						} else {
							r.err = c.RememberJSON(ctx, "key", time.Minute, &r.value, load)
						}
						out <- r
					}()
					return out
				}
				leader := start(t.Context())
				<-entered
				ctx, cancel := context.WithCancel(t.Context())
				follower := start(ctx)
				survivor := start(t.Context())
				synctest.Wait()
				cancel()
				synctest.Wait()
				select {
				case got := <-follower:
					if got.err != context.Canceled || got.value != "" {
						t.Errorf("canceled follower = %+v", got)
					}
				default:
					t.Error("canceled follower still waiting for leader")
				}
				close(release)
				for _, got := range []result{<-leader, <-survivor} {
					if got.err != nil || got.value != "filled" {
						t.Errorf("live caller = %+v", got)
					}
				}
			})
		})
	}
}
