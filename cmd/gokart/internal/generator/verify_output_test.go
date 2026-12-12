package generator

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestRunGoCommandBoundsFailureOutput(t *testing.T) {
	t.Parallel()
	failure := errors.New("exit status 1")
	dir := t.TempDir()
	step := goStep("test", "./...")
	step.stdout = strings.Repeat("x", 1<<20)
	step.stderr, step.err = step.stdout, failure
	service := New(Dependencies{Runner: newScriptedRunner(t, dir, step)})
	err := service.runGoCommand(context.Background(), dir, Runtime{}, "test", "./...")
	want := "go test ./... failed: exit status 1\n" + strings.Repeat("x", 4096) + "\n... (truncated)"
	if err == nil || err.Error() != want || !errors.Is(err, failure) {
		t.Fatalf("unexpected bounded diagnostic: %v", err)
	}
}

func TestRunGoCommandKeepsShortOutputFormatting(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	step := goStep("test", "./...")
	step.stdout = " detail \n"
	step.stderr, step.err = step.stdout, errors.New("exit status 1")
	service := New(Dependencies{Runner: newScriptedRunner(t, dir, step)})
	err := service.runGoCommand(context.Background(), dir, Runtime{}, "test", "./...")
	if err == nil || err.Error() != "go test ./... failed: exit status 1\ndetail \n detail" {
		t.Fatalf("unexpected short diagnostic: %v", err)
	}
}

func TestCommandOutputRetainsOnlyBoundedPrefix(t *testing.T) {
	t.Parallel()
	var output commandOutput
	for range 100 {
		data := strings.Repeat("x", 1024)
		if written, err := io.WriteString(&output, data); err != nil || written != len(data) {
			t.Fatalf("write returned %d, %v", written, err)
		}
	}
	if output.size != 4096 {
		t.Fatalf("retained %d bytes", output.size)
	}
	text, truncated := output.result()
	if !truncated || text != strings.Repeat("x", 4096) {
		t.Fatalf("unexpected capture length %d, truncated %v", len(text), truncated)
	}
}
