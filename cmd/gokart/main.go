package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// devGokartVersion marks a version built from source (no -X ldflags override).
const devGokartVersion = "dev"

var gokartVersion = devGokartVersion

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Args[0], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
