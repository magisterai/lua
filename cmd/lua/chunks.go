package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/magisterai/lua"
)

// messageHandler is the handler every chunk runs under, the reference's msghandler: it makes
// the text of an error and adds the stack to it, while the stack is still there. an error that
// is not text is described by its __tostring, without a stack, or named by its type.
func messageHandler(call lua.CallContext) (int, error) {
	state, failure := call.State(), call.Argument(0)
	text, isText := state.ToText(failure)
	if !isText {
		if describe := state.Metamethod(failure, "__tostring"); describe.Kind() != lua.NilKind {
			results, err := call.Call(describe, []lua.Value{failure}, nil)
			if err != nil {
				return 0, err
			}
			if len(results) != 0 && results[0].Kind() == lua.StringKind {
				return call.Return(results[0])
			}
		}
		text = "(error object is a " + failure.TypeName() + " value)"
	}
	message, err := state.String(text)
	if err != nil {
		return 0, err
	}
	// level 1 is this handler, and the stack that is shown begins at the function that failed.
	results, err := call.Call(call.Captured(0), []lua.Value{message, lua.Integer(2)}, nil)
	if err != nil || len(results) == 0 {
		return 0, err
	}
	return call.Return(results[0])
}

// loadText compiles a chunk as a function of the script's globals. message is why it does not
// compile.
func (session *session) loadText(text, chunkName, mode string) (function lua.Value, message string, err error) {
	arguments := make([]lua.Value, 4)
	for index, each := range []string{text, chunkName, mode} {
		if arguments[index], err = session.state.String(each); err != nil {
			return lua.Nil(), "", err
		}
	}
	arguments[3] = session.globals
	results, err := session.call.Call(session.load, arguments, nil)
	if err != nil {
		return lua.Nil(), "", err
	}
	if len(results) != 0 && results[0].Kind() != lua.NilKind {
		return results[0], "", nil
	}
	if len(results) > 1 {
		message, _ = session.state.ToText(results[1])
	}
	return lua.Nil(), message, nil
}

// errInterrupted is the error raised in a chunk that is interrupted from the keyboard.
var errInterrupted = errors.New("interrupted!")

const interruptedStatus = 130

// protected calls a function under the message handler, the reference's docall. message is the
// handler's text of an error. while the function runs, an interrupt from the keyboard raises an
// error in it, which it may catch, and a second one ends the process as it does when nothing
// is running.
//
// err is not an error of the script's: it is a limit or a deadline of the whole run, which
// nothing here can go on from.
func (session *session) protected(function lua.Value, arguments ...lua.Value) (results []lua.Value, message string,
	failed bool, err error) {
	ctx, cancel := context.WithCancelCause(session.call.Context())
	outer, reported := session.interrupt, session.interruptRead
	session.interrupt, session.interruptRead = ctx, false
	defer func() { session.interrupt, session.interruptRead = outer, reported }()
	signals, returned := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(signals, os.Interrupt)
	go func() {
		for interrupted := false; ; interrupted = true {
			select {
			case <-signals:
				if interrupted {
					// the status a shell gives a program that an interrupt ended.
					os.Exit(interruptedStatus)
				}
				cancel(errInterrupted)
			case <-returned:
				return
			}
		}
	}()
	results, err = session.call.CallHandled(lua.Raising(ctx), session.handler, function, arguments, nil)
	close(returned)
	signal.Stop(signals)
	cancel(nil)
	if err == nil {
		return results, "", false, nil
	}
	var failure *lua.Error
	if !errors.As(err, &failure) {
		return nil, "", true, err
	}
	defer failure.Close()
	message = "(error message not a string)"
	if value, invalid := failure.Value(); invalid == nil {
		if text, isText := session.state.ToText(value); isText {
			message = text
		}
	}
	return nil, message, true, nil
}

// describe is the text of an error that ended the whole run. an error main itself raised is
// its message alone, as in the reference, where nothing handles it. a limit or a deadline is
// written as a script's errors are, "source:line: message", with the stack it stopped at.
func describe(err error) string {
	text := err.Error()
	var raised *lua.Error
	if errors.As(err, &raised) {
		raised.Close()
		return text
	}
	var located *lua.SourceError
	if errors.As(err, &located) {
		line := "?"
		if located.Location.Line != 0 {
			line = strconv.Itoa(located.Location.Line)
		}
		text = located.Location.Source + ":" + line + ": " + located.Cause.Error()
	}
	if traced := lua.Traceback(err); traced != "" {
		text += "\n" + traced
	}
	return text
}

// runChunk calls a chunk that compiled, or reports why it did not. it says whether all went well.
func (session *session) runChunk(function lua.Value, message string, arguments []lua.Value) (bool, error) {
	if function.Kind() == lua.NilKind {
		session.report(message)
		return false, nil
	}
	_, message, failed, err := session.protected(function, arguments...)
	if err != nil {
		return false, err
	}
	if failed {
		session.report(message)
	}
	return !failed, nil
}

func (session *session) report(message string) { session.message(session.options.programName, message) }

// runText runs a chunk given as text, under the name its messages are to show.
func (session *session) runText(text, chunkName string) (bool, error) {
	function, message, err := session.loadText(text, chunkName, "t")
	if err != nil {
		return false, err
	}
	return session.runChunk(function, message, nil)
}

// runFile runs a file, or standard input when the name is empty. a script is given the
// arguments of the command line, read from the table arg as it is once the file has compiled.
func (session *session) runFile(name string, script bool) (bool, error) {
	contents, chunkName, err := session.readFile(name)
	if err != nil {
		session.report(err.Error())
		return false, nil
	}
	function, message, err := session.loadText(withoutFirstLine(contents), chunkName, "bt")
	if err != nil {
		return false, err
	}
	var arguments []lua.Value
	if script && function.Kind() != lua.NilKind {
		if arguments, err = session.scriptArguments(); err != nil {
			return false, err
		}
	}
	return session.runChunk(function, message, arguments)
}

// readFile reads a file to run, and says what chunk name it has. the error is worded as the
// reference words it.
func (session *session) readFile(name string) (contents, chunkName string, err error) {
	if name == "" {
		read, err := io.ReadAll(session.input)
		return string(read), "=stdin", err
	}
	read, err := os.ReadFile(name)
	if err != nil {
		return "", "", errors.New("cannot open " + name + reasonOf(err))
	}
	return string(read), "@" + name, nil
}

// reasonOf is what the system said of a failure, as C's strerror words it. a file that is not
// there is worded here, since Windows has words of its own for it.
func reasonOf(err error) string {
	var number syscall.Errno
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ": No such file or directory"
	case errors.As(err, &number):
		reason := number.Error()
		return ": " + strings.ToUpper(reason[:1]) + reason[1:]
	}
	return ""
}

// withoutFirstLine prepares a file to be loaded as the reference does: a mark of byte order is
// dropped, and so is a first line that begins with '#', which lets a script name its
// interpreter. the end of the line stays, so that the lines after it keep their numbers, unless
// what follows is a binary chunk, which begins where the line ends.
func withoutFirstLine(contents string) string {
	contents = strings.TrimPrefix(contents, "\xef\xbb\xbf")
	if !strings.HasPrefix(contents, "#") {
		return contents
	}
	_, rest, _ := strings.Cut(contents, "\n")
	if strings.HasPrefix(rest, "\x1b") {
		return rest
	}
	return "\n" + rest
}

// runInitialization runs what LUA_INIT holds: a chunk, or after '@' the name of a file. the
// variable named for this version of Lua is preferred to the plain one.
func (session *session) runInitialization() (bool, error) {
	name := "LUA_INIT" + versionSuffix
	text, set := session.variable(name)
	if !set {
		name = "LUA_INIT"
		if text, set = session.variable(name); !set {
			return true, nil
		}
	}
	if strings.HasPrefix(text, "@") {
		return session.runFile(text[1:], false)
	}
	return session.runText(text, "="+name)
}

// runOptions acts on -e, -l and -W, in the order they were given.
func (session *session) runOptions() (bool, error) {
	// whatever LUA_INIT did, the options begin with warnings off.
	if err := session.setWarnings("@off"); err != nil {
		return false, err
	}
	limit := session.options.script
	if limit < 1 {
		limit = len(session.arguments)
	}
	for index := 1; index < limit; index++ {
		argument := session.arguments[index]
		if len(argument) < 2 {
			continue
		}
		switch letter := argument[1]; letter {
		case 'e', 'l':
			extra := argument[2:]
			if extra == "" {
				index++
				extra = session.arguments[index]
			}
			run := session.requireLibrary
			if letter == 'e' {
				run = func(text string) (bool, error) { return session.runText(text, "=(command line)") }
			}
			if succeeded, err := run(extra); err != nil || !succeeded {
				return false, err
			}
		case 'W':
			if err := session.setWarnings("@on"); err != nil {
				return false, err
			}
		}
	}
	return true, nil
}

// requireLibrary is -l: the global is set to what require returns for the module. after '=' is
// the module's name when the global has another, and without one a global's name ends where a
// '-' begins what is taken for the module's version.
func (session *session) requireLibrary(named string) (bool, error) {
	call := session.call
	global, module, explicit := strings.Cut(named, "=")
	if !explicit {
		module = named
		global, _, _ = strings.Cut(named, "-")
	}
	require, err := session.global("require")
	if err != nil {
		return false, err
	}
	moduleName, err := session.state.String(module)
	if err != nil {
		return false, err
	}
	results, message, failed, err := session.protected(require, moduleName)
	if err != nil {
		return false, err
	}
	if failed {
		session.report(message)
		return false, nil
	}
	key, err := session.state.String(global)
	if err != nil {
		return false, err
	}
	loaded := lua.Nil()
	if len(results) != 0 {
		loaded = results[0]
	}
	return true, call.Assign(session.globals, key, loaded)
}

// global reads a global as a script reads one.
func (session *session) global(name string) (lua.Value, error) {
	key, err := session.state.String(name)
	if err != nil {
		return lua.Nil(), err
	}
	value, err := session.call.Index(session.globals, key)
	if err != nil {
		return lua.Nil(), err
	}
	return value, session.call.Hold(value)
}

// runScript runs the script the command line names. "-" is standard input, unless it comes
// after "--", where it is a file of that name.
func (session *session) runScript() (bool, error) {
	script := session.options.script
	if script < 1 {
		return true, nil
	}
	name := session.arguments[script]
	if name == "-" && session.arguments[script-1] != "--" {
		name = ""
	}
	return session.runFile(name, true)
}

func (session *session) scriptArguments() ([]lua.Value, error) {
	call := session.call
	table, err := session.global("arg")
	if err != nil {
		return nil, err
	}
	if table.Kind() != lua.TableKind {
		return nil, call.RaiseString("'arg' is not a table")
	}
	count, err := call.Length(table)
	if err != nil {
		return nil, err
	}
	arguments := make([]lua.Value, 0, count)
	for index := int64(1); index <= count; index++ {
		value, err := session.state.Get(table, lua.Integer(index))
		if err != nil {
			return nil, err
		}
		if err := call.Hold(value); err != nil {
			return nil, err
		}
		arguments = append(arguments, value)
	}
	return arguments, nil
}
