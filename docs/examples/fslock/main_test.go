//go:build ignore

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestScheduledAcrossProcesses(t *testing.T) {
	if dir := os.Getenv("GOKART_TEST_LOCK_HOLDER"); dir != "" {
		skipped, err := scheduled(dir, func() error {
			fmt.Println("entered")
			_, err := io.Copy(io.Discard, os.Stdin)
			return err
		})
		if err != nil || skipped {
			t.Fatalf("holder skipped=%t: %v", skipped, err)
		}
		return
	}
	dir := t.TempDir()
	t.Setenv("GOKART_JOB_DIR", dir)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestScheduledAcrossProcesses$")
	cmd.Env = append(os.Environ(), "GOKART_TEST_LOCK_HOLDER="+dir)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	ready := make(chan string, 1)
	go func() { line, _ := bufio.NewReader(out).ReadString('\n'); ready <- line }()
	select {
	case line := <-ready:
		if line != "entered\n" {
			t.Fatalf("holder output = %q", line)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("holder did not acquire lock")
	}
	file := filepath.Join(dir, "scheduled.lock")
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	invoke := func(want string) {
		t.Helper()
		c := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestScheduledCommandHelper$")
		c.Env = append(os.Environ(), "GOKART_TEST_SCHEDULED=1")
		output, err := c.CombinedOutput()
		if err != nil || string(output) != want+"\n" {
			t.Fatalf("command output=%q, err=%v", output, err)
		}
	}
	invoke("skipped: job already running")
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	waited = true
	if err != nil {
		t.Fatal(err)
	}
	invoke("running scheduled job")
	after, err := os.Stat(file)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("lock file replaced or removed: %v", err)
	}
}

func TestScheduledCommandHelper(t *testing.T) {
	if os.Getenv("GOKART_TEST_SCHEDULED") == "1" {
		main()
		os.Exit(0)
	}
}

func TestScheduledReturnsJobErrorAndReleases(t *testing.T) {
	dir := t.TempDir()
	failure := errors.New("job failed")
	skipped, err := scheduled(dir, func() error { return failure })
	if skipped || !errors.Is(err, failure) {
		t.Fatalf("skipped=%t err=%v", skipped, err)
	}
	skipped, err = scheduled(dir, func() error { return nil })
	if skipped || err != nil {
		t.Fatalf("retry skipped=%t err=%v", skipped, err)
	}
}
