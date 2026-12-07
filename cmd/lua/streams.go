package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
)

// standardOutput is the standard output of the process as print, the io library and the prompt
// all write to it, so that what they write comes out in the order it was written. written to a
// terminal nothing is kept back. written to a file or a pipe it is kept until there is a buffer
// of it, as the output of a C program is, and Flush writes what is kept.
type standardOutput struct {
	// file is what is written to in the end, by way of writer: the local standard output, which
	// on Windows turns line ends as a C program's does.
	writer   io.Writer
	buffer   *bufio.Writer
	terminal bool
}

func newStandardOutput(file *os.File, writer io.Writer) *standardOutput {
	return &standardOutput{writer: writer, buffer: bufio.NewWriterSize(writer, 1<<16), terminal: isTerminal(file)}
}

func (output *standardOutput) Write(content []byte) (int, error) {
	if output.terminal {
		return output.writer.Write(content)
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

// readContext is the context a read of standard input does not wait past: an interrupt from
// the keyboard that no read has reported yet, and otherwise the limit on the whole run.
func (session *session) readContext() context.Context {
	if session.interrupt != nil && !session.interruptRead {
		return session.interrupt
	}
	return session.limit
}

// keyboard is standard input as every reader of it reads it. a read that an interrupt from the
// keyboard ended says so once, so that a script that catches the interrupt can read again.
type keyboard struct {
	session *session
	reader  io.Reader
}

func (input keyboard) Read(buffer []byte) (int, error) {
	count, err := input.reader.Read(buffer)
	if errors.Is(err, errInterrupted) {
		input.session.interruptRead = true
	}
	return count, err
}
