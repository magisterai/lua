package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/magisterai/lua"
	"github.com/magisterai/lua/library"
)

// version is the first line the reference prints, with the name of this implementation in it.
const version = "Lua 5.5.1 for Go, by Magister AI. Lua is Copyright (C) 1994-2026 Lua.org, PUC-Rio"

// unlimitedInstructions is the budget of a script that was given none: more than a script runs
// in a lifetime.
const unlimitedInstructions = 1 << 62

// a session is one run of the command. it does what the reference's interpreter does, in the
// order it does it, and as there, all of it happens inside one function the state calls.
type session struct {
	options   options
	arguments []string
	input     *bufio.Reader
	output    *standardOutput
	errors    io.Writer
	// files are the local files, whose standard files the three above are made of.
	files library.Files
	// limit is the context of the whole run. interrupt is the context of the chunk that is
	// running, which an interrupt from the keyboard ends, and interruptRead says a read of
	// standard input has reported that interrupt: the next read waits again.
	limit, interrupt context.Context
	interruptRead    bool
	// variable reads a variable of the process's environment.
	variable func(name string) (string, bool)
	// terminal says that standard input is a terminal.
	terminal bool

	state *lua.State
	// call is the call of main, which every chunk is run from.
	call lua.CallContext
	// globals is the table of globals the script sees. the others are functions the script
	// cannot reach or replace: load, pcall, warn and the message handler.
	globals, load, attempt, warn, handler lua.Value
}

// the values main is created holding.
const (
	capturedGlobals = iota
	capturedLoad
	capturedAttempt
	capturedWarn
	capturedHandler
)

// run is the whole command, and returns the status the process exits with.
func run(arguments []string) int {
	// the standard files are the local ones, which on Windows are in text mode as a C program's
	// are: the command writes through them whatever it writes.
	files := library.LocalFiles()
	output := newStandardOutput(os.Stdout, files.Output)
	defer output.Flush()
	chosen, err := collectOptions(arguments)
	if err != nil {
		writeUsage(files.Error, chosen.programName, err)
		return 1
	}
	if chosen.version {
		fmt.Fprintln(output, version)
	}
	session := &session{
		options: chosen, arguments: arguments, output: output, errors: files.Error, files: files,
		variable: os.LookupEnv, terminal: isTerminal(os.Stdin), limit: context.Background(),
	}
	session.input = bufio.NewReaderSize(keyboard{session, library.Interruptible(files.Input, session.readContext)},
		1<<16)
	if chosen.ignoreEnvironment {
		session.variable = func(string) (string, bool) { return "", false }
	}
	if chosen.parseOnly || chosen.listing {
		return session.compileOnly()
	}
	succeeded, err := session.execute()
	if err != nil {
		session.message(chosen.programName, describe(err))
	}
	if _, err := session.state.Close(); err != nil {
		session.message(chosen.programName, err.Error())
	}
	if !succeeded || err != nil {
		return 1
	}
	return 0
}

// execute makes the state and calls main in it.
func (session *session) execute() (bool, error) {
	state := lua.NewState()
	session.state = state
	instructions := uint64(unlimitedInstructions)
	if session.options.instructions != 0 {
		instructions = session.options.instructions
	}
	if err := state.SetLimits(instructions, 200_000); err != nil {
		return false, err
	}
	if session.options.memory != 0 {
		if err := state.SetMemoryLimit(session.options.memory); err != nil {
			return false, err
		}
	}
	state.SetOutput(printed{session.output})
	state.SetWarningHandler(func(message string) { fmt.Fprintf(session.errors, "Lua warning: %s\n", message) })
	main, err := session.prepare()
	if err != nil {
		return false, err
	}
	if session.options.timeout != 0 {
		var cancel context.CancelFunc
		session.limit, cancel = context.WithTimeout(session.limit, session.options.timeout)
		defer cancel()
	}
	results, err := state.CallWithContext(session.limit, main, nil, nil)
	return len(results) == 1 && results[0].Truth(), err
}

// prepare makes the script's globals and the function main. the functions main keeps for itself
// come from an environment of their own, so that nothing a script does to its globals changes
// how the command loads a chunk, calls it or describes its error.
func (session *session) prepare() (lua.Value, error) {
	state := session.state
	libraries, err := session.chosenLibraries()
	if err != nil {
		return lua.Nil(), err
	}
	globals, err := state.NewEnvironment(libraries...)
	if err != nil {
		return lua.Nil(), err
	}
	private, err := state.NewEnvironment(lua.Base.Only("load", "pcall", "warn"), lua.Debug.Only("traceback"))
	if err != nil {
		return lua.Nil(), err
	}
	kept := map[string]lua.Value{}
	for _, name := range []string{"load", "pcall", "warn", "debug"} {
		if kept[name], err = session.field(private, name); err != nil {
			return lua.Nil(), err
		}
	}
	traceback, err := session.field(kept["debug"], "traceback")
	if err != nil {
		return lua.Nil(), err
	}
	handler, err := state.NewHostFunction(messageHandler, traceback)
	if err != nil {
		return lua.Nil(), err
	}
	if err := session.setPaths(globals); err != nil {
		return lua.Nil(), err
	}
	if err := session.addDebugger(globals, kept["load"], kept["pcall"]); err != nil {
		return lua.Nil(), err
	}
	return state.NewHostFunction(session.main, globals, kept["load"], kept["pcall"], kept["warn"], handler)
}

// field reads a field with a name from a table, without asking a metatable.
func (session *session) field(table lua.Value, name string) (lua.Value, error) {
	key, err := session.state.String(name)
	if err != nil {
		return lua.Nil(), err
	}
	return session.state.Get(table, key)
}

func (session *session) setField(table lua.Value, name string, value lua.Value) error {
	key, err := session.state.String(name)
	if err != nil {
		return err
	}
	return session.state.Set(table, key, value)
}

// chosenLibraries are the libraries the script is given: all of them, as the reference's
// interpreter gives, unless the command line names fewer.
func (session *session) chosenLibraries() ([]lua.Library, error) {
	system := library.LocalSystem()
	execute := system.Execute
	// what the script has written comes out before what a command it runs writes.
	system.Execute = func(ctx context.Context, command string) (library.Exit, error) {
		_ = session.output.Flush()
		return execute(ctx, command)
	}
	system.Exit = func(code int) {
		_ = session.output.Flush()
		os.Exit(code)
	}
	files := session.files
	started := files.Run
	files.Run = func(command string, writing bool) (library.Process, error) {
		_ = session.output.Flush()
		return started(command, writing)
	}
	// the io library reads standard input through the reader the command reads it through, so
	// that neither takes what the other is to read.
	files.Input, files.Output = session.input, session.output
	available := []struct {
		name    string
		library lua.Library
	}{
		{"base", lua.Base}, {"coroutine", lua.Coroutine}, {"debug", lua.Debug}, {"package", lua.Package(session.read)},
		{"string", library.String}, {"table", library.Table}, {"math", library.Math}, {"utf8", library.UTF8},
		{"io", library.IO(files)}, {"os", library.OS(system)},
	}
	var chosen []lua.Library
	if session.options.libraries == nil {
		for _, each := range available {
			chosen = append(chosen, each.library)
		}
		return chosen, nil
	}
	for _, name := range session.options.libraries {
		found := false
		for _, each := range available {
			if each.name == name {
				chosen, found = append(chosen, each.library), true
			}
		}
		if !found {
			var names []string
			for _, each := range available {
				names = append(names, each.name)
			}
			return nil, errors.New("no library '" + name + "': the libraries are " + strings.Join(names, ", "))
		}
	}
	return chosen, nil
}

// read is how the package library reads a file. the empty name is standard input, which
// loadfile and dofile read when they are given no name.
func (session *session) read(name string) ([]byte, error) {
	if name == "" {
		return io.ReadAll(session.input)
	}
	return os.ReadFile(name)
}

// main is the reference's pmain: the table arg, LUA_INIT, the options that run code, the
// script, and then the prompt or standard input when there was nothing else to run. it returns
// true when nothing failed.
func (session *session) main(call lua.CallContext) (int, error) {
	session.call = call
	session.globals, session.load = call.Captured(capturedGlobals), call.Captured(capturedLoad)
	session.attempt, session.warn = call.Captured(capturedAttempt), call.Captured(capturedWarn)
	session.handler = call.Captured(capturedHandler)
	chosen := session.options
	// a state has warnings on once it has a handler, and the reference's begins with them off.
	if err := session.setWarnings("@off"); err != nil {
		return 0, err
	}
	if err := session.createArgumentTable(); err != nil {
		return 0, err
	}
	for _, step := range []func() (bool, error){session.runInitialization, session.runOptions, session.runScript} {
		if succeeded, err := step(); err != nil || !succeeded {
			return 0, err
		}
	}
	switch {
	case chosen.interactive:
		if err := session.interact(); err != nil {
			return 0, err
		}
	case chosen.script < 1 && !chosen.executes && !chosen.version:
		if session.terminal {
			fmt.Fprintln(session.output, version)
			if err := session.interact(); err != nil {
				return 0, err
			}
		} else if _, err := session.runFile("", false); err != nil {
			// standard input is run as a file is, and as in the reference a failure of it does
			// not fail the command.
			return 0, err
		}
	}
	return call.Return(lua.Boolean(true))
}

func (session *session) setWarnings(control string) error {
	message, err := session.state.String(control)
	if err != nil {
		return err
	}
	_, err = session.call.Call(session.warn, []lua.Value{message}, nil)
	return err
}

// message writes a line to standard error, after the name of the program when it has one.
func (session *session) message(programName, text string) {
	_ = session.output.Flush()
	if programName != "" {
		fmt.Fprintf(session.errors, "%s: ", programName)
	}
	fmt.Fprintf(session.errors, "%s\n", text)
}
