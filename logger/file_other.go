//go:build !unix && !windows

package logger

import "os"

// Fail closed when the platform cannot establish private file ownership.
const logOpenFlags = 0

func logDirectory() string          { return "" }
func safeMetadata(os.FileInfo) bool { return false }
func secureLog(*os.File) error      { return os.ErrPermission }
