//go:build unix

package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestInterruptCancelsVerification(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("starts a CLI subprocess")
	}
	if dir := os.Getenv("GOKART_TEST_SIGNAL_PROJECT"); dir != "" {
		os.Args = []string{"gokart", "new", dir, "--verify-only"}
		main()
		return
	}
	for _, signal := range []string{"INT", "TERM"} {
		t.Run(signal, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			// Send the signal only once the CLI has started its isolated Go group.
			// Bound the helper lifetime even if cancellation regresses.
			script := "#!/bin/sh\nkill -" + signal + " \"$PPID\"\nexec /bin/sleep 4\n"
			if err := os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			t.Cleanup(cancel)
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInterruptCancelsVerification$")
			cmd.Env = append(os.Environ(), "PATH="+dir, "GOKART_TEST_SIGNAL_PROJECT="+dir)
			out, err := cmd.CombinedOutput()
			if err == nil || ctx.Err() != nil || !bytes.Contains(out, []byte("go mod tidy canceled")) {
				t.Fatalf("expected controlled cancellation, got %v: %s", err, out)
			}
			if _, err := os.Stat(filepath.Join(dir, ".gokart.lock")); !os.IsNotExist(err) {
				t.Fatalf("lock was not released: %v", err)
			}
		})
	}
}
