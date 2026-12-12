package app

import (
	"fmt"
	"os"
	"path/filepath"
)

// ConfigDir returns the demo config directory (created if missing)
// under the platform user config directory.
func ConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("config dir: %w", err)
	}
	dir := filepath.Join(base, "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("config dir: %w", err)
	}
	return dir, nil
}

// EnsureConfigDir creates the config directory and writes the default
// config.yaml if it does not already exist.
func EnsureConfigDir() error {
	dir, err := ConfigDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "config.yaml")
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat config: %w", err)
	}
	// Link a complete file without replacing a concurrent creator's config.
	f, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return fmt.Errorf("create default config: %w", err)
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(defaultConfig); err != nil {
		_ = f.Close()
		return fmt.Errorf("write default config: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close default config: %w", err)
	}
	if err := os.Link(f.Name(), path); err != nil && !os.IsExist(err) {
		return fmt.Errorf("publish default config: %w", err)
	}
	return nil
}

const defaultConfig = `# demo configuration
# Run: demo --help
`
