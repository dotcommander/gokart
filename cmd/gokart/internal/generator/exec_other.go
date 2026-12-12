//go:build !unix

package generator

import "os/exec"

// CommandContext already cancels the direct child on these platforms.
func configureCancellation(_ *exec.Cmd) {}
