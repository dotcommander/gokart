package generator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratedTemplateSafety(t *testing.T) {
	t.Parallel()
	for _, layout := range []string{"flat", "structured"} {
		t.Run(layout, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			opts := ApplyOptions{ExistingFilePolicy: ExistingFilePolicyOverwrite}
			config := "main.go"
			var err error
			if layout == "flat" {
				_, err = ScaffoldFlat(dir, goldenName, goldenModule, true, true, opts)
			} else {
				config = "internal/app/config.go"
				_, err = ScaffoldStructured(dir, goldenName, goldenModule, true, false, false, false, true, true, opts)
			}
			if err != nil {
				t.Fatal(err)
			}
			read := func(path string) string {
				t.Helper()
				b, err := os.ReadFile(filepath.Join(dir, path))
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			source := read(config)
			if strings.Contains(source, "os.WriteFile(path,") || strings.Contains(source, "os.Rename(") {
				t.Fatal("bootstrap can overwrite an existing config")
			}
			for _, step := range []string{
				`os.CreateTemp(dir,`, `defer os.Remove(f.Name())`, `f.WriteString(defaultConfig)`,
				`if err := f.Close(); err != nil`, `os.Link(f.Name(), path); err != nil && !os.IsExist(err)`,
			} {
				var found bool
				_, source, found = strings.Cut(source, step)
				if !found {
					t.Fatalf("missing or out-of-order publication step %q", step)
				}
			}
			if layout == "structured" {
				db := read("internal/app/context.go")
				if !strings.Contains(db, "if dbPath != \":memory:\" {\n\t\tdb.SetConnMaxLifetime(time.Hour)\n\t}") || strings.Count(db, "SetConnMaxLifetime(") != 1 {
					t.Error("only file-backed SQLite connections should expire")
				}
				root := read("internal/commands/root.go")
				_, fallback, ok := strings.Cut(root, `if cli.Config != "" || !errors.As(err, &notFound)`)
				if !ok || !strings.Contains(fallback, `v.SetConfigFile(filepath.Join(userConfigDir, "demo", "config.yaml"))`) {
					t.Error("missing bootstrap fallback after app-named discovery")
				}
			}
		})
	}
}
