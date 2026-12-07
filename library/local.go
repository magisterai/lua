package library

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// LocalSystem lets the os library reach the machine the host runs on: its clock, its
// environment, its files and its shell, and os.exit ends the host's process. A host that wants
// less takes this and sets the fields it withholds to nil, or writes its own.
func LocalSystem() System {
	started := time.Now()
	return System{
		Now: time.Now, Location: time.Local,
		// the processor time of the host's process, as C's clock is; where the system is not
		// asked for that, the time since the library was made.
		Clock:       func() float64 { return processorTime(started) },
		Environment: os.LookupEnv, Remove: os.Remove, Rename: os.Rename,
		TemporaryName: func() (string, error) {
			file, err := os.CreateTemp("", "lua_")
			if err != nil {
				return "", err
			}
			return file.Name(), file.Close()
		},
		Execute: func(ctx context.Context, command string) (Exit, error) {
			// the shell is killed when the context is done.
			shell := shellCommand(ctx, command)
			shell.Stdin, shell.Stdout, shell.Stderr = os.Stdin, os.Stdout, os.Stderr
			return exitOf(shell.Run())
		},
		Exit: os.Exit,
	}
}

// exitOf reads how a command ended from the error of running it.
func exitOf(err error) (Exit, error) {
	var ended *exec.ExitError
	if err == nil || !errors.As(err, &ended) {
		return Exit{}, err
	}
	if status, known := ended.Sys().(syscall.WaitStatus); known && status.Signaled() {
		return Exit{Code: int(status.Signal()), Signaled: true}, nil
	}
	return Exit{Code: ended.ExitCode()}, nil
}

// LocalFiles lets the io library reach the machine the host runs on: any file the process can
// open, its standard input and output, and commands in its shell.
func LocalFiles() Files {
	return Files{
		Open: func(name string, flag int) (File, error) { return os.OpenFile(name, flag, 0o666) },
		Temporary: func() (File, error) {
			file, err := os.CreateTemp("", "lua_")
			if err != nil {
				return nil, err
			}
			// the file has no name from here on, and is gone when it is closed. a system that
			// does not let go of the name of a file that is open has it removed at the close.
			if os.Remove(file.Name()) != nil {
				return removedAtClose{file}, nil
			}
			return file, nil
		},
		Run:   runCommand,
		Input: standardInput(), Output: standardOutput(os.Stdout), Error: standardOutput(os.Stderr),
		Text: textFiles,
	}
}

// standardInput and standardOutput are the standard files of the process as the C library has
// them: in text mode where files are.
func standardInput() io.Reader {
	if textFiles {
		return &textSource{raw: os.Stdin}
	}
	return os.Stdin
}

func standardOutput(file *os.File) io.Writer {
	if textFiles {
		return textSink{file}
	}
	return file
}

// removedAtClose is a temporary file whose name outlives it until it is closed.
type removedAtClose struct{ *os.File }

func (file removedAtClose) Close() error {
	err := file.File.Close()
	if removal := os.Remove(file.Name()); err == nil {
		err = removal
	}
	return err
}

// a localProcess is a shell command with a pipe to its input or from its output.
type localProcess struct {
	command *exec.Cmd
	input   io.WriteCloser
	output  io.ReadCloser
}

func runCommand(command string, writing bool) (Process, error) {
	process := &localProcess{command: shellCommand(context.Background(), command)}
	process.command.Stderr = os.Stderr
	var err error
	if writing {
		process.command.Stdout = os.Stdout
		process.input, err = process.command.StdinPipe()
	} else {
		process.command.Stdin = os.Stdin
		process.output, err = process.command.StdoutPipe()
	}
	if err != nil {
		return nil, err
	}
	return process, process.command.Start()
}

func (process *localProcess) Read(buffer []byte) (int, error) {
	if process.output == nil {
		return 0, syscall.EBADF
	}
	return process.output.Read(buffer)
}

func (process *localProcess) Write(buffer []byte) (int, error) {
	if process.input == nil {
		return 0, syscall.EBADF
	}
	return process.input.Write(buffer)
}

func (process *localProcess) Close() error {
	if process.input != nil {
		return process.input.Close()
	}
	// the pipe is closed with whatever the command has not yet said left unread, as pclose
	// closes it: a command that goes on writing is stopped by that, and one that never ends is
	// not waited for.
	return process.output.Close()
}

func (process *localProcess) Wait() (Exit, error) { return exitOf(process.command.Wait()) }

// Stop kills the shell and closes this end of its pipe: what the shell started may live on and
// hold the other end, and a read must not wait for it.
func (process *localProcess) Stop() error {
	err := process.command.Process.Kill()
	if process.output != nil {
		err = errors.Join(err, process.output.Close())
	}
	if process.input != nil {
		err = errors.Join(err, process.input.Close())
	}
	return err
}
