package main

import (
	"bufio"
	"os"
)

// standardOutput is the standard output of the process as print, the io library and the prompt
// all write to it, so that what they write comes out in the order it was written. written to a
// terminal nothing is kept back. written to a file or a pipe it is kept until there is a buffer
// of it, as the output of a C program is, and Flush writes what is kept.
type standardOutput struct {
	file     *os.File
	buffer   *bufio.Writer
	terminal bool
}

func newStandardOutput(file *os.File) *standardOutput {
	return &standardOutput{file: file, buffer: bufio.NewWriterSize(file, 1<<16), terminal: isTerminal(file)}
}

func (output *standardOutput) Write(content []byte) (int, error) {
	if output.terminal {
		return output.file.Write(content)
	}
	return output.buffer.Write(content)
}

func (output *standardOutput) Flush() error { return output.buffer.Flush() }

// isTerminal says whether a file is a terminal, as far as the standard library can tell: a
// character device that is not the null device.
func isTerminal(file *os.File) bool {
	status, err := file.Stat()
	if err != nil || status.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(status, null)
}

// printed is where print writes: to the standard output, which is then written out, as the
// reference's print does for every line whatever its output is.
type printed struct{ output *standardOutput }

func (lines printed) Write(content []byte) (int, error) {
	count, err := lines.output.Write(content)
	if err == nil {
		err = lines.output.Flush()
	}
	return count, err
}
