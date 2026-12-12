package generator

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"testing"
)

func TestExecRunnerOutputAndExit(t *testing.T) {
	if i := slices.Index(os.Args, "--"); i >= 0 && len(os.Args) == i+3 && os.Args[i+1] == "runner-output" {
		if _, err := fmt.Fprint(os.Stdout, "ordinary output"); err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprint(os.Stderr, "diagnostic"); err != nil {
			t.Fatal(err)
		}
		if os.Args[i+2] == "fail" {
			os.Exit(7)
		}
		os.Exit(0)
	}
	for _, mode := range []string{"ok", "fail"} {
		var stdout, stderr bytes.Buffer
		err := (execRunner{}).Run(t.Context(), Command{
			Name: os.Args[0], Args: []string{"-test.run=^TestExecRunnerOutputAndExit$", "--", "runner-output", mode},
			Dir: t.TempDir(), Stdout: &stdout, Stderr: &stderr,
		})
		if mode == "fail" {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 7 {
				t.Fatalf("exit error = %v", err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
		if stdout.String() != "ordinary output" || stderr.String() != "diagnostic" {
			t.Fatalf("stdout %q, stderr %q", &stdout, &stderr)
		}
	}
}
