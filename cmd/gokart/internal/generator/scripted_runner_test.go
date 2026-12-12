package generator

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
)

type commandStep struct {
	name           string
	args           []string
	stdout, stderr string
	err            error
}

func goStep(args ...string) commandStep { return commandStep{name: "go", args: args} }

type scriptedRunner struct {
	t     *testing.T
	dir   string
	steps []commandStep
}

func newScriptedRunner(t *testing.T, dir string, steps ...commandStep) *scriptedRunner {
	r := &scriptedRunner{t: t, dir: dir, steps: steps}
	t.Cleanup(func() {
		if len(r.steps) > 0 {
			t.Errorf("missing commands starting with %s %q", r.steps[0].name, r.steps[0].args)
		}
	})
	return r
}

func (r *scriptedRunner) Run(_ context.Context, cmd Command) error {
	r.t.Helper()
	if len(r.steps) == 0 {
		r.t.Fatalf("unexpected %s %q in %q", cmd.Name, cmd.Args, cmd.Dir)
	}
	step := r.steps[0]
	r.steps = r.steps[1:]
	if cmd.Dir != r.dir || cmd.Name != step.name || !slices.Equal(cmd.Args, step.args) {
		r.t.Fatalf("got %s %q in %q, want %s %q in %q", cmd.Name, cmd.Args, cmd.Dir, step.name, step.args, r.dir)
	}
	write := func(w io.Writer, s string) {
		if s == "" {
			return
		}
		if n, err := io.WriteString(w, s); n != len(s) || err != nil {
			r.t.Fatalf("output wrote %d of %d bytes: %v", n, len(s), err)
		}
	}
	write(cmd.Stdout, step.stdout)
	write(cmd.Stderr, step.stderr)
	return step.err
}

func TestVerificationStopsAfterFailedTests(t *testing.T) {
	dir := t.TempDir()
	step := goStep("test", "./...")
	step.err = errors.New("test failed")
	service := New(Dependencies{Runner: newScriptedRunner(t, dir, goStep("mod", "tidy"), step)})
	result, err := service.Create(t.Context(), CreateRequest{Args: []string{dir}, VerifyOnly: true, ConfigScope: configScopeAuto}, Runtime{})
	if err == nil || result.VerifyPassed || len(result.Checks) != 2 || result.Checks[1].Status != checkStatusFailed {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
