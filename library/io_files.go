package library

import (
	"bufio"
	"fmt"
	"io"
	"syscall"

	"github.com/magisterai/lua"
)

// a fileHandle is what a file userdata holds. the three standard files have only the side they
// were given: a reader or a writer, and nothing to seek or close.
type fileHandle struct {
	source  io.Reader
	sink    io.Writer
	seeker  io.Seeker
	closer  io.Closer
	process Process
	// reader buffers what is read. it is dropped whenever the position is no longer where it
	// has read to: before a write, and on a seek.
	reader *bufio.Reader
	// pending is output the file has not been given yet, kept as buffering says and up to
	// capacity bytes of it.
	pending   []byte
	buffering bufferingMode
	capacity  int
	// open is the state's set of open files, which this one is in until it is closed.
	open     *openFiles
	standard bool
	closed   bool
}

func fileOf(state *lua.State, value lua.Value) (*fileHandle, bool) {
	held, _ := state.Userdata(value)
	handle, isFile := held.(*fileHandle)
	return handle, isFile
}

// openFileArgument is the open file a method was called on.
func openFileArgument(call lua.CallContext) (lua.Value, *fileHandle, error) {
	value := call.Argument(0)
	handle, isFile := fileOf(call.State(), value)
	if !isFile {
		return value, nil, call.ArgumentTypeError(0, "FILE*")
	}
	if handle.closed {
		return value, nil, call.RaiseString("attempt to use a closed file")
	}
	return value, handle, nil
}

// settle puts the file where the script believes it is before it is written to: what was read
// ahead is given back.
func (handle *fileHandle) settle() {
	if handle.reader == nil {
		return
	}
	if ahead := handle.readAhead(); ahead != 0 && handle.seeker != nil {
		_, _ = handle.seeker.Seek(-ahead, io.SeekCurrent)
	}
	handle.forgetRead()
}

// readAhead is how far the file itself is ahead of the script: what has been read and not yet
// used, in bytes of the file.
func (handle *fileHandle) readAhead() int64 {
	if handle.reader == nil {
		return 0
	}
	unread := handle.reader.Buffered()
	if text, translated := handle.source.(*textSource); translated {
		return text.rawLength(unread)
	}
	return int64(unread)
}

// forgetRead drops what was read ahead, for a file that is read next from another position.
func (handle *fileHandle) forgetRead() {
	handle.reader = nil
	if text, translated := handle.source.(*textSource); translated {
		text.reset()
	}
}

// inText puts the sides the file has in text mode.
func (handle *fileHandle) inText() {
	if handle.source != nil {
		handle.source = &textSource{raw: handle.source}
	}
	if handle.sink != nil {
		handle.sink = textSink{handle.sink}
	}
}

func (handle *fileHandle) close(call lua.CallContext) (int, error) {
	if handle.standard {
		text, err := call.State().String("cannot close standard file")
		if err != nil {
			return 0, err
		}
		return call.Return(lua.Nil(), text)
	}
	err := handle.release()
	if handle.process != nil {
		exit, failure := handle.process.Wait()
		if failure != nil {
			return fileResult(call, failure, "")
		}
		return exitResult(call, exit)
	}
	if err != nil {
		return fileResult(call, err, "")
	}
	return call.Return(lua.Boolean(true))
}

// release gives the file what is still waiting to be written and closes it. the first failure
// is the one reported.
func (handle *fileHandle) release() error {
	err := handle.flushPending()
	handle.closed, handle.reader = true, nil
	handle.open.remove(handle)
	if handle.standard {
		return err
	}
	if failure := handle.closer.Close(); err == nil {
		err = failure
	}
	return err
}

func fileClose(call lua.CallContext) (int, error) {
	_, handle, err := openFileArgument(call)
	if err != nil {
		return 0, err
	}
	return handle.close(call)
}

func fileFlush(call lua.CallContext) (int, error) {
	file, handle, err := openFileArgument(call)
	if err != nil {
		return 0, err
	}
	return handle.flush(call, file)
}

func fileWrite(call lua.CallContext) (int, error) {
	file, handle, err := openFileArgument(call)
	if err != nil {
		return 0, err
	}
	return handle.write(call, file, 1)
}

func fileRead(call lua.CallContext) (int, error) {
	_, handle, err := openFileArgument(call)
	if err != nil {
		return 0, err
	}
	return handle.read(call, 1)
}

func fileLines(call lua.CallContext) (int, error) {
	file, _, err := openFileArgument(call)
	if err != nil {
		return 0, err
	}
	iterator, err := lineIterator(call, file, 1, false)
	if err != nil {
		return 0, err
	}
	return call.Return(iterator)
}

func fileSeek(call lua.CallContext) (int, error) {
	_, handle, err := openFileArgument(call)
	if err != nil {
		return 0, err
	}
	from, err := call.OptionalString(1, "cur")
	if err != nil {
		return 0, err
	}
	whence, known := map[string]int{"set": io.SeekStart, "cur": io.SeekCurrent, "end": io.SeekEnd}[from]
	if !known {
		return 0, call.ArgumentError(1, "invalid option '"+from+"'")
	}
	offset, err := call.OptionalInteger(2, 0)
	if err != nil {
		return 0, err
	}
	if handle.seeker == nil {
		return fileResult(call, syscall.ESPIPE, "")
	}
	if err := handle.flushPending(); err != nil {
		return fileResult(call, err, "")
	}
	if whence == io.SeekCurrent {
		// the file itself is ahead of the script by what has been read and not yet used.
		offset -= handle.readAhead()
	}
	handle.forgetRead()
	position, err := handle.seeker.Seek(offset, whence)
	if err != nil {
		return fileResult(call, err, "")
	}
	return call.Return(lua.Integer(position))
}

// fileCollect closes a file that is collected or goes out of scope still open.
func fileCollect(call lua.CallContext) (int, error) {
	handle, isFile := fileOf(call.State(), call.Argument(0))
	if !isFile {
		return 0, call.ArgumentTypeError(0, "FILE*")
	}
	if handle.closed {
		return 0, nil
	}
	if handle.standard && call.ArgumentCount() > 1 {
		// a standard file that leaves a scope stays open: only what it holds is written.
		_ = handle.flushPending()
		return 0, nil
	}
	_ = handle.release()
	if handle.process != nil {
		_, _ = handle.process.Wait()
	}
	return 0, nil
}

func fileToString(call lua.CallContext) (int, error) {
	value := call.Argument(0)
	handle, isFile := fileOf(call.State(), value)
	if !isFile {
		return 0, call.ArgumentTypeError(0, "FILE*")
	}
	if handle.closed {
		return call.ReturnString("file (closed)")
	}
	return call.ReturnString(fmt.Sprintf("file (0x%014x)", value.Identity()))
}
