package generator

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type diagnosticRunner struct {
	t      *testing.T
	output string
	err    error
}

func (runner diagnosticRunner) Run(_ context.Context, command Command) error {
	runner.t.Helper()
	for _, writer := range []io.Writer{command.Stdout, command.Stderr} {
		written, err := io.WriteString(writer, runner.output)
		if err != nil || written != len(runner.output) {
			runner.t.Fatalf("output was not drained: wrote %d of %d bytes, error %v", written, len(runner.output), err)
		}
	}
	return runner.err
}

func TestRunGoCommandBoundsFailureOutput(t *testing.T) {
	t.Parallel()
	failure := errors.New("exit status 1")
	service := New(Dependencies{Runner: diagnosticRunner{t: t, output: strings.Repeat("x", 1<<20), err: failure}})
	err := service.runGoCommand(context.Background(), t.TempDir(), Runtime{}, "test", "./...")
	want := "go test ./... failed: exit status 1\n" + strings.Repeat("x", 4096) + "\n... (truncated)"
	if err == nil || err.Error() != want || !errors.Is(err, failure) {
		t.Fatalf("unexpected bounded diagnostic: %v", err)
	}
}

func TestRunGoCommandKeepsShortOutputFormatting(t *testing.T) {
	t.Parallel()
	service := New(Dependencies{Runner: diagnosticRunner{t: t, output: " detail \n", err: errors.New("exit status 1")}})
	err := service.runGoCommand(context.Background(), t.TempDir(), Runtime{}, "test", "./...")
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
