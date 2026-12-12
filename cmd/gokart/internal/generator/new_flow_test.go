package generator

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCreatePreparesDependenciesWhenVerificationDisabled(t *testing.T) {
	t.Parallel()
	target := filepath.Join(t.TempDir(), "demo")
	kong := goStep("get", "github.com/alecthomas/kong@v1.16.1")
	tidy := goStep("mod", "tidy")
	service := New(Dependencies{Runner: newScriptedRunner(t, target, kong, tidy)})
	result, err := service.Create(context.Background(), CreateRequest{
		Args: []string{target}, NoVerify: true, ConfigScope: configScopeAuto,
	}, Runtime{})
	if err != nil {
		t.Fatal(err)
	}
	if result.VerifyRan {
		t.Fatal("verification unexpectedly ran")
	}
	if got, want := strings.Join(result.NextArgs, " "), "build -o demo ."; got != want {
		t.Fatalf("next args=%q want=%q", got, want)
	}
}

func TestCreateRunsTestsAndBuildAfterSingleDependencyPreparation(t *testing.T) {
	t.Parallel()
	target := filepath.Join(t.TempDir(), "demo")
	kong := goStep("get", "github.com/alecthomas/kong@v1.16.1")
	tidy := goStep("mod", "tidy")
	service := New(Dependencies{Runner: newScriptedRunner(t, target, kong, tidy, goStep("test", "./..."), goStep("build", "./..."))})
	result, err := service.Create(context.Background(), CreateRequest{
		Args: []string{target}, Example: true, ConfigScope: configScopeAuto,
	}, Runtime{})
	if err != nil {
		t.Fatal(err)
	}
	if !result.VerifyRan || !result.VerifyPassed || len(result.Checks) != 4 {
		t.Fatalf("result=%+v", result)
	}
}

func TestCreateDependencyFailureIsPartialScaffoldFailure(t *testing.T) {
	t.Parallel()
	target := filepath.Join(t.TempDir(), "demo")
	kong := goStep("get", "github.com/alecthomas/kong@v1.16.1")
	kong.err = errors.New("runner failed")
	service := New(Dependencies{Runner: newScriptedRunner(t, target, kong)})
	result, err := service.Create(context.Background(), CreateRequest{
		Args: []string{target}, NoVerify: true, ConfigScope: configScopeAuto,
	}, Runtime{})
	var op *OperationError
	if !errors.As(err, &op) || op.Kind != ErrorScaffoldFailed || !op.Partial {
		t.Fatalf("error=%v", err)
	}
	if !strings.Contains(err.Error(), "recover with: cd ") || len(result.Checks) != 1 || result.Checks[0].Status != "failed" {
		t.Fatalf("result=%+v error=%v", result, err)
	}
}

func TestVerifyOnlyTidiesTestsAndBuilds(t *testing.T) {
	t.Parallel()
	target := t.TempDir()
	tidy := goStep("mod", "tidy")
	service := New(Dependencies{Runner: newScriptedRunner(t, target, tidy, goStep("test", "./..."), goStep("build", "./..."))})
	result, err := service.Create(context.Background(), CreateRequest{
		Args: []string{target}, VerifyOnly: true, ConfigScope: configScopeAuto,
	}, Runtime{})
	if err != nil {
		t.Fatal(err)
	}
	if !result.VerifyPassed {
		t.Fatalf("result=%+v", result)
	}
}

func TestStructuredExampleIsImmediatelyAddCompatible(t *testing.T) {
	t.Parallel()
	target := filepath.Join(t.TempDir(), "demo")
	kong := goStep("get", "github.com/alecthomas/kong@v1.16.1")
	tidy := goStep("mod", "tidy")
	service := New(Dependencies{Runner: newScriptedRunner(t, target, kong, tidy)})
	result, err := service.Create(context.Background(), CreateRequest{
		Args: []string{target}, Structured: true, Example: true, NoVerify: true, ConfigScope: configScopeAuto,
	}, Runtime{})
	if err != nil {
		t.Fatal(err)
	}
	if !result.WriteManifest {
		t.Fatal("structured scaffold did not write a manifest")
	}
	add, err := service.Add(context.Background(), AddRequest{Dir: target, Integrations: []string{"sqlite"}, DryRun: true}, Runtime{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(add.Added, []string{"sqlite"}) {
		t.Fatalf("add result=%+v", add)
	}
}

func TestFlatScaffoldNeverWritesManifest(t *testing.T) {
	t.Parallel()
	for _, useGlobal := range []bool{false, true} {
		dir := t.TempDir()
		if _, err := ScaffoldFlat(dir, "demo", "example.com/demo", useGlobal, true, ApplyOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, scaffoldManifestPath)); !os.IsNotExist(err) {
			t.Fatalf("useGlobal=%v manifest stat error=%v", useGlobal, err)
		}
	}
}
