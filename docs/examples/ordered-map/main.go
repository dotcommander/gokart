// Run with: go run ./docs/examples/ordered-map
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
)

// orderedMap waits for every started callback. Callbacks doing blocking work
// must honor ctx so peers can stop on the first error or caller cancellation.
func orderedMap[T, R any](ctx context.Context, limit int, input []T, fn func(context.Context, T) (R, error)) ([]R, error) {
	if limit < 1 {
		return nil, errors.New("worker limit must be positive")
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	output := make([]R, len(input))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(limit, len(input)) {
		workers.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				value, err := fn(ctx, input[i])
				if err != nil {
					cancel(err)
					return
				}
				output[i] = value
			}
		})
	}
send:
	for i := range input {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	workers.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	return output, nil
}

func main() {
	squares, err := orderedMap(context.Background(), 2, []int{3, 1, 4}, func(_ context.Context, n int) (int, error) {
		return n * n, nil
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(squares)
}
