package library

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
)

// a read from a file may wait for as long as the file has nothing to give: a terminal, a pipe,
// a socket. a call that was given a context does not wait past it. there are two ways to end a
// read that waits, and which one a file gets depends on what the file can do.

// a deadlineReader is a file that can be told when to stop waiting, as the files of package os
// that are pipes, terminals and sockets can.
type deadlineReader interface {
	io.Reader
	SetReadDeadline(deadline time.Time) error
}

// Interruptible returns a reader of source whose Read does not wait past the context current
// returns when the read begins: it returns the cause the context was cancelled with. current
// is State.Context for a reader a script reads, so that the context is that of the call the
// script is in.
//
// A source that can be told when to stop waiting, as an *os.File that is a pipe or a terminal
// can, is told. Any other source is read on a goroutine of its own, and what that read brings
// after the context has ended is kept for the next Read, so nothing is lost; the goroutine
// lives until the source gives it something. A file on a disk does not wait and is returned
// as it is.
//
// The io library reads the standard input a host gives it through this, unless the host gives
// a *bufio.Reader: that is read as it is, buffer and all, by a host that reads standard input
// itself and has made it interruptible, or not, as it chose.
func Interruptible(source io.Reader, current func() context.Context) io.Reader {
	if described, describes := source.(interface{ Stat() (fs.FileInfo, error) }); describes {
		if information, err := described.Stat(); err == nil && information.Mode().IsRegular() {
			return source
		}
	}
	if limited := untilDeadline(source, current); limited != nil {
		return limited
	}
	return &pumpedSource{source: source, current: current, results: make(chan pumpedRead, 1)}
}

// untilDeadline is a reader of a source that can be told when to stop waiting, or nil for a
// source that cannot.
func untilDeadline(source io.Reader, current func() context.Context) io.Reader {
	file, limited := source.(deadlineReader)
	if !limited || file.SetReadDeadline(time.Time{}) != nil {
		return nil
	}
	return &deadlineSource{file: file, current: current}
}

type deadlineSource struct {
	file    deadlineReader
	current func() context.Context
}

func (source *deadlineSource) Read(buffer []byte) (int, error) {
	ctx := source.current()
	if ctx.Done() == nil {
		return source.file.Read(buffer)
	}
	if ctx.Err() != nil {
		return 0, context.Cause(ctx)
	}
	told := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = source.file.SetReadDeadline(time.Now())
		close(told)
	})
	count, err := source.file.Read(buffer)
	if !stop() {
		// the file was told to stop, or is being told: it is let wait again for the next call.
		<-told
		_ = source.file.SetReadDeadline(time.Time{})
		if errors.Is(err, os.ErrDeadlineExceeded) {
			err = context.Cause(ctx)
		}
	}
	return count, err
}

// pumpedCapacity is the most one read on a goroutine asks its source for.
const pumpedCapacity = 1 << 16

// a pumpedSource reads a source that cannot be told to stop waiting. while a context can end
// the wait, the read is made on a goroutine and waited for here.
type pumpedSource struct {
	source  io.Reader
	current func() context.Context
	// reading says a read is on its way, into scratch, which is the goroutine's until its
	// result has come.
	reading bool
	results chan pumpedRead
	scratch []byte
	// unread is what a read brought that the reader has not yet taken, and failure the error
	// it ended with.
	unread  []byte
	failure error
}

type pumpedRead struct {
	count int
	err   error
}

func (pump *pumpedSource) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	if count := pump.take(buffer); count != 0 || pump.failure != nil {
		if count != 0 {
			return count, nil
		}
		failure := pump.failure
		pump.failure = nil
		return 0, failure
	}
	ctx := pump.current()
	if !pump.reading {
		if ctx.Done() == nil {
			return pump.source.Read(buffer)
		}
		if ctx.Err() != nil {
			return 0, context.Cause(ctx)
		}
		if size := min(len(buffer), pumpedCapacity); len(pump.scratch) < size {
			pump.scratch = make([]byte, size)
		}
		pump.reading = true
		go func(into []byte) {
			count, err := pump.source.Read(into)
			pump.results <- pumpedRead{count, err}
		}(pump.scratch)
	}
	select {
	case result := <-pump.results:
		pump.reading = false
		pump.unread, pump.failure = pump.scratch[:result.count], result.err
		return pump.Read(buffer)
	case <-ctx.Done():
		// a read that came in at the same moment is not lost: it is waited for next time.
		return 0, context.Cause(ctx)
	}
}

// take gives the reader what an earlier read brought.
func (pump *pumpedSource) take(buffer []byte) int {
	count := copy(buffer, pump.unread)
	pump.unread = pump.unread[count:]
	return count
}
