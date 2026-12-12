// Command signed-storage constructs S3-compatible requests without sending them.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(context.Background(), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, out io.Writer) error {
	file, err := os.Open("demo.json")
	if err != nil {
		return fmt.Errorf("open demo configuration: %w", err)
	}
	defer file.Close()
	var cfg configuration
	decoder := json.NewDecoder(io.LimitReader(file, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return fmt.Errorf("decode demo configuration: %w", err)
	}
	requests, err := presign(ctx, cfg)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(requests); err != nil {
		return fmt.Errorf("encode requests: %w", err)
	}
	return nil
}
