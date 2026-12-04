package lua

import (
	"errors"
	"strconv"
)

// baseIterators are the functions pairs and ipairs hand to generic loops. they are created once
// per state and rooted by the collector, so a program cannot make them stale by clearing globals.
type baseIterators struct{ next, array Value }

// OpenBase installs the base library in environment, along with _G and _VERSION. it has no
// dofile, loadfile, or require: a state reads no files. load compiles text chunks only.
// loading a chunk does not install libraries implicitly.
func (state *State) OpenBase(environment Value) error {
	table, err := state.table(environment)
	if err != nil {
		return err
	}
	if state.libraries.iterators.next.Kind() == NilKind {
		if state.libraries.iterators.next, err = state.NewHostFunction(baseNext); err != nil {
			return err
		}
		if state.libraries.iterators.array, err = state.NewHostFunction(baseArrayNext); err != nil {
			return err
		}
	}
	if err := state.install(table, "", []LibraryFunction{
		{"error", baseError}, {"pcall", baseProtectedCall}, {"pairs", basePairs}, {"ipairs", baseArrayPairs},
		{"setmetatable", baseSetMetatable}, {"getmetatable", baseGetMetatable}, {"rawget", baseRawGet},
		{"rawset", baseRawSet}, {"rawequal", baseRawEqual}, {"rawlen", baseRawLength}, {"type", baseType},
		{"tostring", baseToString}, {"tonumber", baseToNumber}, {"select", baseSelect}, {"assert", baseAssert},
		{"print", basePrint}, {"xpcall", baseHandledCall}, {"collectgarbage", baseCollectGarbage},
		{"load", baseLoad}, {"warn", baseWarn},
	}); err != nil {
		return err
	}
	state.libraries.globals = environment
	if err := state.store(table, state.intern("_G"), environment); err != nil {
		return err
	}
	if err := state.store(table, state.intern("_VERSION"), state.intern("Lua 5.5")); err != nil {
		return err
	}
	return state.store(table, state.intern("next"), state.libraries.iterators.next)
}

// LibraryFunction is a host function and the name a library gives it.
type LibraryFunction struct {
	Name     string
	Function HostFunction
}

// OpenLibrary creates a table of functions and stores it in environment under name, as each
// standard library is installed. A function's error messages then name it as "name.function".
// It returns the library's table, for the constants a library adds.
func (state *State) OpenLibrary(environment Value, name string, functions []LibraryFunction) (Value, error) {
	table, err := state.table(environment)
	if err != nil {
		return Nil(), err
	}
	library, err := state.NewTable(0)
	if err != nil {
		return Nil(), err
	}
	if err := state.store(table, state.intern(name), library); err != nil {
		return Nil(), err
	}
	return library, state.install(&state.tables.at(library.index()).value, name+".", functions)
}

// install creates a library's functions in a table and records the name each is known by.
func (state *State) install(table *tableObject, prefix string, functions []LibraryFunction) error {
	if state.libraries.functionNames == nil {
		state.libraries.functionNames = make(map[Value]string)
	}
	for _, entry := range functions {
		function, err := state.NewHostFunction(entry.Function)
		if err != nil {
			return err
		}
		if err := state.store(table, state.intern(entry.Name), function); err != nil {
			return err
		}
		state.libraries.functionNames[function] = prefix + entry.Name
	}
	return nil
}

func baseNext(call CallContext) (int, error) {
	if err := call.requireTable(0); err != nil {
		return 0, err
	}
	key, value, found, err := call.thread.Next(call.Argument(0), call.Argument(1))
	if err != nil {
		return 0, err
	}
	if !found {
		return 1, call.SetResult(0, Nil())
	}
	if err := call.SetResult(0, key); err != nil {
		return 0, err
	}
	return 2, call.SetResult(1, value)
}

func basePairs(call CallContext) (int, error) {
	table := call.Argument(0)
	if handler := call.thread.handler(table, eventPairs); handler.Kind() != NilKind {
		arguments, destination := [1]Value{table}, [3]Value{}
		results, err := call.Call(handler, arguments[:], destination[:0])
		if err != nil {
			return 0, err
		}
		copy(destination[:], results[:min(len(results), 3)])
		return call.setResults(destination[:]...)
	}
	if call.argumentCount == 0 {
		return 0, call.ArgumentError(0, "value expected")
	}
	// like C Lua, pairs does not look at what it was given: next reports a value that is no table.
	return call.setResults(call.thread.libraries.iterators.next, table, Nil())
}

func baseArrayPairs(call CallContext) (int, error) {
	if call.argumentCount == 0 {
		return 0, call.ArgumentError(0, "value expected")
	}
	return call.setResults(call.thread.libraries.iterators.array, call.Argument(0), Integer(0))
}

func baseArrayNext(call CallContext) (int, error) {
	index, valid := call.Argument(1).Integer()
	if !valid {
		return 0, errors.New("bad argument #2 to 'ipairs' iterator (integer expected)")
	}
	value, err := call.index(call.Argument(0), Integer(index+1))
	if err != nil {
		return 0, err
	}
	if value.Kind() == NilKind {
		return 1, call.SetResult(0, Nil())
	}
	return call.setResults(Integer(index+1), value)
}

// setResults is the library's own way to return values. unlike SetResult it trusts its caller:
// the context is active and the values belong to this state.
func (call CallContext) setResults(values ...Value) (int, error) {
	thread := call.thread
	if required := call.base + len(values); required > thread.stackTop {
		previous := thread.stackTop
		thread.resizeStack(required)
		clear(thread.stack[previous:required])
	}
	copy(thread.stack[call.base:], values)
	thread.hostExtent = max(thread.hostExtent, call.base+len(values))
	return len(values), nil
}

// argument is Argument for the library, without the check that the context is still active.
func (call CallContext) argument(index int) Value {
	if index >= call.argumentCount {
		return Nil()
	}
	return call.thread.stack[call.base+index]
}

func baseProtectedCall(call CallContext) (int, error) {
	if call.argumentCount == 0 {
		return 0, errors.New("bad argument #1 to 'pcall' (value expected)")
	}
	thread := call.thread
	frame := &thread.frames[len(thread.frames)-1]
	frame.continuation = continuationProtectedWaiting
	if err := thread.protect(); err != nil {
		return 0, err
	}
	if err := thread.enter(call.Argument(0), nil, call.base+1, call.argumentCount-1,
		call.base+1, -1, false); err != nil {
		return 0, err
	}
	return 0, errContinueCall
}

func baseError(call CallContext) (int, error) {
	value, level := call.Argument(0), int64(1)
	if supplied := call.Argument(1); supplied.Kind() != NilKind {
		var valid bool
		level, valid = supplied.Integer()
		if !valid && supplied.Kind() == FloatKind {
			number, _ := supplied.Float()
			level, valid = exactInteger(number)
		}
		if !valid {
			return 0, errors.New("bad argument #2 to 'error' (integer expected)")
		}
	}
	return 0, call.raiseAt(value, level)
}

// raiseAt raises value as error does: a string gains the position of the function level frames
// above this one, when that function is a lua function.
func (call CallContext) raiseAt(value Value, level int64) error {
	if value.Kind() == StringKind && level > 0 && level < int64(len(call.thread.frames)) {
		frame := &call.thread.frames[len(call.thread.frames)-1-int(level)]
		if frame.routine != nil && len(frame.routine.Positions) != 0 && frame.instruction > 0 {
			position := frame.routine.Positions[frame.instruction-1]
			text := call.thread.errorMessage(value)
			located := frame.routine.Source + ":" + strconv.Itoa(int(position.Line)) + ": " + text
			raised := call.Raise(call.thread.intern(located))
			if failure, ok := raised.(*raisedError); ok {
				failure.routine, failure.instruction = frame.routine, int32(frame.instruction)
				failure.prefix = int32(len(located) - len(text))
			}
			return raised
		}
	}
	return call.Raise(value)
}
