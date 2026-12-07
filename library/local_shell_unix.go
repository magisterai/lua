//go:build !windows

package library

import (
	"context"
	"os/exec"
)

// foreignErrors says that the errors of this system are not the C library's, in number or in
// words.
const foreignErrors = false

// shellCommand is a command as the C library's system and popen run one: by the shell.
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "/bin/sh", "-c", command)
}
