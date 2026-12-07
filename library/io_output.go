package library

import (
	"bytes"
	"io"
	"syscall"

	"github.com/magisterai/lua"
)

// output is buffered as the reference's is, by the C library there and here by the file's
// handle: a file opened by a script keeps what is written until there is a buffer of it, and
// file:setvbuf chooses otherwise. the standard files are not buffered until a script asks,
// because print and the host write to the same place without going through here.
type bufferingMode uint8

const (
	unbuffered bufferingMode = iota
	fullyBuffered
	lineBuffered
)

// bufferCapacity is the most a file keeps before writing it. the memory limit is charged this
// much for each file, so a size a script asks for is honoured only up to it.
const bufferCapacity = 4096

// openFiles are the files of a state that are open, so that os.exit can write what they hold as
// the exit of a C program does. the state's registry is where the os library finds them.
type openFiles struct {
	handles map[*fileHandle]struct{}
}

const openFilesKey = "library.io: open files"

// openFilesOf finds the state's set of open files, and makes it when create is set.
func openFilesOf(state *lua.State, create bool) (*openFiles, error) {
	registry, err := state.Registry()
	if err != nil {
		return nil, err
	}
	key, err := state.String(openFilesKey)
	if err != nil {
		return nil, err
	}
	stored, err := state.Get(registry, key)
	if err != nil {
		return nil, err
	}
	if held, _ := state.Userdata(stored); held != nil {
		if open, isSet := held.(*openFiles); isSet {
			return open, nil
		}
	}
	if !create {
		return nil, nil
	}
	open := &openFiles{handles: map[*fileHandle]struct{}{}}
	value, err := state.NewUserdata(open, 64, 0)
	if err != nil {
		return nil, err
	}
	return open, state.Set(registry, key, value)
}

func (open *openFiles) add(handle *fileHandle) {
	handle.open = open
	open.handles[handle] = struct{}{}
}

func (open *openFiles) remove(handle *fileHandle) {
	if open != nil {
		delete(open.handles, handle)
	}
}

// flushOpenFiles writes what every open file of the state still holds.
func flushOpenFiles(state *lua.State) {
	open, err := openFilesOf(state, false)
	if err != nil || open == nil {
		return
	}
	for handle := range open.handles {
		_ = handle.flushPending()
	}
}

// flushPending gives the file what is waiting. what could not be written is dropped, so that a
// file that fails does not fail again for the same bytes.
func (handle *fileHandle) flushPending() error {
	if len(handle.pending) == 0 {
		return nil
	}
	_, err := handle.sink.Write(handle.pending)
	handle.pending = handle.pending[:0]
	return err
}

func (handle *fileHandle) flush(call lua.CallContext, file lua.Value) (int, error) {
	err := handle.flushPending()
	if err == nil && handle.sink != nil {
		// a host's writer that keeps output of its own writes it out too: the script asked.
		err = flushWriter(handle.sink)
	}
	if err != nil {
		return fileResult(call, err, "")
	}
	return call.Return(file)
}

func (handle *fileHandle) write(call lua.CallContext, file lua.Value, first int) (int, error) {
	handle.settle()
	for index := first; index < call.ArgumentCount(); index++ {
		text, err := call.StringArgument(index)
		if err != nil {
			return 0, err
		}
		if err := spend(call, len(text)); err != nil {
			return 0, err
		}
		if handle.sink == nil {
			return fileResult(call, syscall.EBADF, "")
		}
		if err := handle.put(text); err != nil {
			return fileResult(call, err, "")
		}
	}
	return call.Return(file)
}

// put writes text as the file's buffering says.
func (handle *fileHandle) put(text string) error {
	if handle.buffering == unbuffered || len(handle.pending)+len(text) > handle.capacity {
		if err := handle.flushPending(); err != nil {
			return err
		}
		if handle.buffering == unbuffered || len(text) >= handle.capacity {
			_, err := io.WriteString(handle.sink, text)
			return err
		}
	}
	handle.pending = append(handle.pending, text...)
	// a line that ends takes with it everything written before it.
	if handle.buffering == lineBuffered && bytes.IndexByte(handle.pending[len(handle.pending)-len(text):], '\n') >= 0 {
		return handle.flushPending()
	}
	return nil
}

func fileSetBuffering(call lua.CallContext) (int, error) {
	_, handle, err := openFileArgument(call)
	if err != nil {
		return 0, err
	}
	name, err := call.StringArgument(1)
	if err != nil {
		return 0, err
	}
	mode, known := map[string]bufferingMode{"no": unbuffered, "full": fullyBuffered, "line": lineBuffered}[name]
	if !known {
		return 0, call.ArgumentError(1, "invalid option '"+name+"'")
	}
	size, err := call.OptionalInteger(2, bufferCapacity)
	if err != nil {
		return 0, err
	}
	if err := handle.flushPending(); err != nil {
		return fileResult(call, err, "")
	}
	handle.buffering, handle.capacity = mode, int(min(max(size, 1), bufferCapacity))
	return call.Return(lua.Boolean(true))
}
