package sqlite

import (
	"fmt"
	"net/url"
	"strings"
)

// sqlitePathMode classifies storage for both defaults and pool validation.
// ResolveConfig reports parse errors that DefaultConfig cannot return.
func sqlitePathMode(path string) (mode Mode, shared bool, err error) {
	if path == ":memory:" {
		return ModeMemory, false, nil
	}
	uri, ok := strings.CutPrefix(path, "file:")
	if !ok {
		return ModeReadWrite, false, nil
	}
	uri, _, _ = strings.Cut(uri, "#")
	name, query, _ := strings.Cut(uri, "?")
	name, err = url.PathUnescape(name)
	if err != nil {
		return ModeReadWrite, false, fmt.Errorf("invalid SQLite URI path: %w", err)
	}
	params, err := url.ParseQuery(query)
	if err != nil {
		return ModeReadWrite, false, fmt.Errorf("invalid SQLite URI query: %w", err)
	}
	if len(params["mode"]) > 1 || len(params["cache"]) > 1 {
		return ModeReadWrite, false, fmt.Errorf("ambiguous SQLite URI mode or cache")
	}
	if name == ":memory:" || params.Get("mode") == "memory" {
		return ModeMemory, params.Get("cache") == "shared", nil
	}
	return ModeReadWrite, false, nil
}
