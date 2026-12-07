package library

import (
	"bufio"
	"context"
	"io"
	"os"

	"github.com/magisterai/lua"
)

// File is an open file as the io library uses one. *os.File is one.
type File interface {
	io.Reader
	io.Writer
	io.Seeker
	io.Closer
}

// Process is a command a script started with io.popen: its input or its output, and how it ended
// once that is closed. Stop ends the command at once, so that a read, a write or a wait that is
// blocked on it returns; it is called from another goroutine, when the context of the call that
// is waiting is done.
type Process interface {
	io.Reader
	io.Writer
	io.Closer
	Wait() (Exit, error)
	Stop() error
}

// a watchedProcess is a command that a call does not wait for past its context. the command is
// stopped only while a call is waiting on it, and for that call's context: a pipe that a script
// keeps from one call to the next outlives the context of the call that opened it.
type watchedProcess struct {
	Process
	state *lua.State
}

func unwatched() bool { return true }

// watch stops the command if the context of the call in progress is done before the returned
// function is called.
func (process *watchedProcess) watch() func() bool {
	ctx := process.state.Context()
	if ctx.Done() == nil {
		return unwatched
	}
	return context.AfterFunc(ctx, func() { _ = process.Process.Stop() })
}

func (process *watchedProcess) Read(buffer []byte) (int, error) {
	defer process.watch()()
	return process.Process.Read(buffer)
}

func (process *watchedProcess) Write(buffer []byte) (int, error) {
	defer process.watch()()
	return process.Process.Write(buffer)
}

func (process *watchedProcess) Close() error {
	defer process.watch()()
	return process.Process.Close()
}

func (process *watchedProcess) Wait() (Exit, error) {
	defer process.watch()()
	return process.Process.Wait()
}

// Files is what the io library may reach outside the state. A state opens no files of its own:
// each field is something the host lets a script do, and a nil field is something it cannot.
// LocalFiles is the machine the host runs on.
type Files struct {
	// Open opens the file a script names. flag is one of the flag combinations of package os
	// that Lua's modes stand for, as os.OpenFile takes them.
	Open func(name string, flag int) (File, error)
	// Temporary makes the file io.tmpfile returns, which goes away when it is closed.
	Temporary func() (File, error)
	// Run starts a command for io.popen, to be written to or read from.
	Run func(command string, writing bool) (Process, error)
	// Input, Output and Error are io.stdin, io.stdout and io.stderr. A writer that keeps output
	// of its own and has a method Flush() error is asked to write it out when a script flushes
	// the file. Input is read through Interruptible, so that a script does not wait for it past
	// the context of its call, unless it is a *bufio.Reader: that one is read as it is, buffer
	// and all, which lets a host that reads standard input itself share it with a script.
	Input  io.Reader
	Output io.Writer
	Error  io.Writer
	// Text says that a file opened without "b" in its mode, and the pipe of a command, are in
	// the text mode of the C library on Windows: a line end is a carriage return and a line
	// feed in the file and a line feed to the script, and a byte of value 26 ends a file that
	// is read. LocalFiles sets it on Windows. The three standard files are as the host gives
	// them.
	Text bool
}

// IO is the io library, the table "io", over what files lets it reach. Each environment has
// default input and output files of its own.
func IO(files Files) lua.Library {
	return lua.NewLibrary("io", func(state *lua.State, members lua.Value) error {
		return files.open(state, members)
	})
}

// the library keeps two values of its own for each environment: a table with the default input
// and output files, and the metatable of files. every function is created holding both.
const (
	capturedDefaults = iota
	capturedMetatable
)

const (
	defaultInput  = "input"
	defaultOutput = "output"
)

// fileBytes is what a file is charged to the memory limit: its handle and what it buffers of
// what is read and of what is written.
const fileBytes = 4096 + bufferCapacity + 192

func (files Files) open(state *lua.State, members lua.Value) error {
	defaults, err := state.NewTable(0)
	if err != nil {
		return err
	}
	metatable, err := state.NewTable(0)
	if err != nil {
		return err
	}
	methods, err := state.NewTable(0)
	if err != nil {
		return err
	}
	install := func(table lua.Value, functions map[string]lua.HostFunction) error {
		for name, function := range functions {
			value, err := state.NewHostFunction(function, defaults, metatable)
			if err != nil {
				return err
			}
			if err := setFields(state, table, map[string]lua.Value{name: value}); err != nil {
				return err
			}
		}
		return nil
	}
	if err := install(members, map[string]lua.HostFunction{
		"close": ioClose, "flush": ioFlush, "input": files.input, "output": files.output, "lines": files.lines,
		"open": files.openFile, "popen": files.run, "read": ioRead, "tmpfile": files.temporary, "type": ioType,
		"write": ioWrite,
	}); err != nil {
		return err
	}
	if err := install(methods, map[string]lua.HostFunction{
		"close": fileClose, "flush": fileFlush, "lines": fileLines, "read": fileRead, "seek": fileSeek,
		"setvbuf": fileSetBuffering, "write": fileWrite,
	}); err != nil {
		return err
	}
	if err := install(metatable, map[string]lua.HostFunction{
		"__gc": fileCollect, "__close": fileCollect, "__tostring": fileToString,
	}); err != nil {
		return err
	}
	name, err := state.String("FILE*")
	if err != nil {
		return err
	}
	if err := setFields(state, metatable, map[string]lua.Value{"__index": methods, "__name": name}); err != nil {
		return err
	}
	standard := map[string]*fileHandle{
		"stdin": {source: files.Input, standard: true}, "stdout": {sink: files.Output, standard: true},
		"stderr": {sink: files.Error, standard: true},
	}
	for name, handle := range standard {
		// a standard file that is a real file can be moved about in, as in the reference.
		if seeker, seekable := handle.source.(io.Seeker); seekable {
			handle.seeker = seeker
		} else if seeker, seekable := handle.sink.(io.Seeker); seekable {
			handle.seeker = seeker
		}
		// a script that waits for standard input does not wait past the context of its call.
		if _, shared := handle.source.(*bufio.Reader); handle.source != nil && !shared {
			handle.source = Interruptible(handle.source, state.Context)
		}
		value, err := newFile(state, metatable, handle)
		if err != nil {
			return err
		}
		if err := setFields(state, members, map[string]lua.Value{name: value}); err != nil {
			return err
		}
		switch name {
		case "stdin":
			err = setFields(state, defaults, map[string]lua.Value{defaultInput: value})
		case "stdout":
			err = setFields(state, defaults, map[string]lua.Value{defaultOutput: value})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// newFile wraps a handle in a userdata with the metatable of files, and counts it among the
// state's open files.
func newFile(state *lua.State, metatable lua.Value, handle *fileHandle) (lua.Value, error) {
	open, err := openFilesOf(state, true)
	if err != nil {
		return lua.Nil(), err
	}
	value, err := state.NewUserdata(handle, fileBytes, 0)
	if err != nil {
		return lua.Nil(), err
	}
	if handle.capacity = bufferCapacity; !handle.standard {
		handle.buffering = fullyBuffered
	}
	open.add(handle)
	return value, state.SetMetatable(value, metatable)
}

// defaultFile is the file io.read or io.write works on.
func defaultFile(call lua.CallContext, which string) (lua.Value, *fileHandle, error) {
	key, err := call.State().String(which)
	if err != nil {
		return lua.Nil(), nil, err
	}
	value, err := call.State().Get(call.Captured(capturedDefaults), key)
	if err != nil {
		return lua.Nil(), nil, err
	}
	handle, _ := fileOf(call.State(), value)
	if handle == nil || handle.closed {
		return lua.Nil(), nil, call.RaiseString("default " + which + " file is closed")
	}
	return value, handle, nil
}

// modeFlags turns one of Lua's modes into the flags a file is opened with.
func modeFlags(mode string) (flag int, valid bool) {
	if len(mode) == 0 {
		return 0, false
	}
	rest := mode[1:]
	update := len(rest) != 0 && rest[0] == '+'
	if update {
		rest = rest[1:]
	}
	if rest != "" && rest != "b" {
		return 0, false
	}
	switch mode[0] {
	case 'r':
		flag = os.O_RDONLY
	case 'w':
		flag = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	case 'a':
		flag = os.O_WRONLY | os.O_CREATE | os.O_APPEND
	default:
		return 0, false
	}
	if update {
		flag = flag&^(os.O_RDONLY|os.O_WRONLY) | os.O_RDWR
	}
	return flag, true
}

// openNamed opens a file for a script, or returns the error of the attempt.
func (files Files) openNamed(call lua.CallContext, name string, flag int, binary bool) (lua.Value, error) {
	if files.Open == nil {
		return lua.Nil(), os.ErrPermission
	}
	file, err := files.Open(name, flag)
	if err != nil {
		return lua.Nil(), err
	}
	// a file has only the side it was opened for, so that a write to a file opened for reading
	// fails when it is made and not when the buffer is written.
	handle := &fileHandle{seeker: file, closer: file}
	if flag&os.O_WRONLY == 0 {
		handle.source = file
		// a file that can wait and can be told when to stop is told with the context of the
		// call that reads it. a host's file that cannot be told is read as it is.
		if limited := untilDeadline(file, call.State().Context); limited != nil {
			handle.source = limited
		}
	}
	if flag&(os.O_WRONLY|os.O_RDWR) != 0 {
		handle.sink = file
	}
	if files.Text && !binary {
		handle.inText()
	}
	value, failure := newFile(call.State(), call.Captured(capturedMetatable), handle)
	if failure != nil {
		file.Close()
		return lua.Nil(), &hostFailure{failure}
	}
	return value, nil
}

// a hostFailure is an error of the runtime's own, as against one of the file system: it stops
// the function, where the other is reported to the script.
type hostFailure struct{ cause error }

func (failure *hostFailure) Error() string { return failure.cause.Error() }
func (failure *hostFailure) Unwrap() error { return failure.cause }

func (files Files) openFile(call lua.CallContext) (int, error) {
	name, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	mode, err := call.OptionalString(1, "r")
	if err != nil {
		return 0, err
	}
	flag, valid := modeFlags(mode)
	if !valid {
		return 0, call.ArgumentError(1, "invalid mode")
	}
	file, err := files.openNamed(call, name, flag, mode[len(mode)-1] == 'b')
	if failure, internal := err.(*hostFailure); internal {
		return 0, failure.cause
	}
	if err != nil {
		return fileResult(call, err, name)
	}
	return call.Return(file)
}

func (files Files) temporary(call lua.CallContext) (int, error) {
	if files.Temporary == nil {
		return fileResult(call, os.ErrPermission, "")
	}
	file, err := files.Temporary()
	if err != nil {
		return fileResult(call, err, "")
	}
	handle := &fileHandle{source: file, sink: file, seeker: file, closer: file}
	value, err := newFile(call.State(), call.Captured(capturedMetatable), handle)
	if err != nil {
		file.Close()
		return 0, err
	}
	return call.Return(value)
}

func (files Files) run(call lua.CallContext) (int, error) {
	command, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	mode, err := call.OptionalString(1, "r")
	if err != nil {
		return 0, err
	}
	if mode != "r" && mode != "w" {
		return 0, call.ArgumentError(1, "invalid mode")
	}
	if files.Run == nil {
		return 0, unsupported(call, "popen")
	}
	started, err := files.Run(command, mode == "w")
	if err != nil {
		return fileResult(call, err, command)
	}
	process := &watchedProcess{Process: started, state: call.State()}
	handle := &fileHandle{closer: process, process: process}
	if mode == "w" {
		handle.sink = process
	} else {
		handle.source = process
	}
	if files.Text {
		handle.inText()
	}
	value, err := newFile(call.State(), call.Captured(capturedMetatable), handle)
	if err != nil {
		process.Close()
		return 0, err
	}
	return call.Return(value)
}

// redirect is io.input and io.output: with no argument the default file, and with a file or a
// name the new default.
func (files Files) redirect(call lua.CallContext, which string, flag int) (int, error) {
	state := call.State()
	key, err := state.String(which)
	if err != nil {
		return 0, err
	}
	argument := call.Argument(0)
	if argument.Kind() != lua.NilKind {
		file := argument
		if name, isName := state.ToText(argument); isName && argument.Kind() != lua.UserdataKind {
			opened, err := files.openNamed(call, name, flag, false)
			if failure, internal := err.(*hostFailure); internal {
				return 0, failure.cause
			}
			if err != nil {
				message, _ := describeSystemError(err)
				return 0, call.RaiseString("cannot open file '" + name + "' (" + message + ")")
			}
			file = opened
		} else if handle, _ := fileOf(state, argument); handle == nil {
			return 0, call.ArgumentTypeError(0, "FILE*")
		}
		if err := state.Set(call.Captured(capturedDefaults), key, file); err != nil {
			return 0, err
		}
	}
	current, err := state.Get(call.Captured(capturedDefaults), key)
	if err != nil {
		return 0, err
	}
	return call.Return(current)
}

func (files Files) input(call lua.CallContext) (int, error) {
	return files.redirect(call, defaultInput, os.O_RDONLY)
}

func (files Files) output(call lua.CallContext) (int, error) {
	return files.redirect(call, defaultOutput, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
}

func ioType(call lua.CallContext) (int, error) {
	if err := call.RequireArgument(0); err != nil {
		return 0, err
	}
	handle, _ := fileOf(call.State(), call.Argument(0))
	switch {
	case handle == nil:
		return call.Return(lua.Nil())
	case handle.closed:
		return call.ReturnString("closed file")
	}
	return call.ReturnString("file")
}

func ioClose(call lua.CallContext) (int, error) {
	if call.Argument(0).Kind() != lua.NilKind {
		return fileClose(call)
	}
	_, handle, err := defaultFile(call, defaultOutput)
	if err != nil {
		return 0, err
	}
	return handle.close(call)
}

func ioFlush(call lua.CallContext) (int, error) {
	file, handle, err := defaultFile(call, defaultOutput)
	if err != nil {
		return 0, err
	}
	return handle.flush(call, file)
}

func ioRead(call lua.CallContext) (int, error) {
	_, handle, err := defaultFile(call, defaultInput)
	if err != nil {
		return 0, err
	}
	return handle.read(call, 0)
}

func ioWrite(call lua.CallContext) (int, error) {
	file, handle, err := defaultFile(call, defaultOutput)
	if err != nil {
		return 0, err
	}
	return handle.write(call, file, 0)
}

// lines iterates over the default input, or over a file it opens and closes when the loop ends.
func (files Files) lines(call lua.CallContext) (int, error) {
	if call.Argument(0).Kind() == lua.NilKind {
		file, _, err := defaultFile(call, defaultInput)
		if err != nil {
			return 0, err
		}
		iterator, err := lineIterator(call, file, 1, false)
		if err != nil {
			return 0, err
		}
		return call.Return(iterator)
	}
	name, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	file, err := files.openNamed(call, name, os.O_RDONLY, false)
	if failure, internal := err.(*hostFailure); internal {
		return 0, failure.cause
	}
	if err != nil {
		message, _ := describeSystemError(err)
		return 0, call.RaiseString("cannot open file '" + name + "' (" + message + ")")
	}
	iterator, err := lineIterator(call, file, 1, true)
	if err != nil {
		return 0, err
	}
	// the file is the loop's closing value, so that leaving the loop early closes it too.
	return call.Return(iterator, lua.Nil(), lua.Nil(), file)
}
