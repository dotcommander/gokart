package cache

import (
	"context"
	"runtime"
	"sync"
)

// A flightGroup runs the loader on the leader's stack. Followers can
// abandon their wait without leaving a goroutine or a subscription behind.
type flightGroup struct {
	active sync.Map // key -> *flight
}

type flight struct {
	done       chan struct{}
	value      any
	err        error
	panicValue any
	exited     bool
}

func (g *flightGroup) do(ctx context.Context, key string, load func() (any, error)) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f := &flight{done: make(chan struct{})}
	if current, loaded := g.active.LoadOrStore(key, f); loaded {
		return current.(*flight).wait(ctx)
	}

	// Publish even abnormal exits so followers cannot hang or mistake a
	// panic or runtime.Goexit for a successful fill.
	returned := false
	defer func() {
		if !returned {
			f.panicValue = recover()
			f.exited = f.panicValue == nil
		}
		g.active.Delete(key)
		close(f.done)
		if f.panicValue != nil {
			panic(f.panicValue)
		}
	}()
	f.value, f.err = load()
	returned = true
	return f.value, f.err
}

func (f *flight) wait(ctx context.Context) (any, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.done:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f.panicValue != nil {
			panic(f.panicValue)
		}
		if f.exited {
			runtime.Goexit()
		}
		return f.value, f.err
	}
}
