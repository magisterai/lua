package library

import (
	"context"
	"os/exec"
	"syscall"
)

// foreignErrors says that the errors of this system are not the C library's, in number or in
// words.
const foreignErrors = true

// textFiles says that the C library of this system has a text mode, in which a file is not what
// a program reads and writes byte for byte.
const textFiles = true

// shellCommand is a command as the C library's system and popen run one on Windows: by the
// command interpreter, which is given the line as it stands. go would otherwise quote it as an
// argument, which the interpreter does not read as one.
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	shell := exec.CommandContext(ctx, "cmd")
	shell.SysProcAttr = &syscall.SysProcAttr{CmdLine: "cmd /c " + command}
	return shell
}
