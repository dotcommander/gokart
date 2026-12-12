package main

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestOrderedMapOutOfOrderAndBounded(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	release := make(chan struct{})
	started := make(chan struct{})
	var active atomic.Int32
	got, err := orderedMap(ctx, 2, []int{0, 1, 2, 3}, func(ctx context.Context, n int) (int, error) {
		count := active.Add(1)
		defer active.Add(-1)
		if count > 2 {
			t.Errorf("%d callbacks active with limit 2", count)
		}
		switch n {
		case 0:
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		case 1:
			select {
			case <-started:
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		case 2:
			// Index 1 has already finished when the second worker receives index 2.
			close(release)
		}
		return n * 10, nil
	})
	if err != nil || !slices.Equal(got, []int{0, 10, 20, 30}) {
		t.Fatalf("results = %v, err = %v", got, err)
	}
}

func TestOrderedMapJoinsOnCancellation(t *testing.T) {
	for _, mode := range []string{"worker error", "caller cancellation"} {
		t.Run(mode, func(t *testing.T) {
			ctx, timeout := context.WithTimeout(t.Context(), 5*time.Second)
			defer timeout()
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			failure := errors.New("worker failed")
			want := error(context.Canceled)
			if mode == "worker error" {
				want = failure
			}
			started := make(chan struct{})
			var entered, exited atomic.Int32
			got, err := orderedMap(ctx, 2, []int{0, 1, 2, 3}, func(ctx context.Context, n int) (int, error) {
				entered.Add(1)
				defer exited.Add(1)
				switch n {
				case 0:
					close(started)
				case 1:
					select {
					case <-started:
					case <-ctx.Done():
						return 0, ctx.Err()
					}
					if mode == "worker error" {
						return 0, failure
					}
					cancel()
				}
				<-ctx.Done()
				return 0, ctx.Err()
			})
			if !errors.Is(err, want) || got != nil || entered.Load() != 2 || exited.Load() != 2 {
				t.Fatalf("results = %v, err = %v, entered = %d, exited = %d", got, err, entered.Load(), exited.Load())
			}
		})
	}
}
