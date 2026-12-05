package lua

import (
	"errors"
	"strconv"
)

// baseIterators are the functions pairs and ipairs hand to generic loops. they are created once
// per state and rooted by the collector, so a program cannot make them stale by clearing globals.
type baseIterators struct{ next, array Value }

// Base is the base library: its members are globals, _G and _VERSION among them. it has no
// dofile, loadfile, or require: a state reads no files. load compiles text and reads the chunks
// string.dump writes, and what it loads has the globals of the environment its own library went
// into.
var Base = Library{open: openBase}

func openBase(state *State, members, environment Value) error {
	iterators := &state.libraries.iterators
	if iterators.next.Kind() == NilKind {
		var err error
		if iterators.next, err = state.NewHostFunction(baseNext); err != nil {
			return err
		}
		if iterators.array, err = state.NewHostFunction(baseArrayNext); err != nil {
			return err
		}
	}
	if err := state.SetFunctions(members, map[string]HostFunction{
		"error": baseError, "pcall": baseProtectedCall, "pairs": basePairs, "ipairs": baseArrayPairs,
		"setmetatable": baseSetMetatable, "getmetatable": baseGetMetatable, "rawget": baseRawGet,
		"rawset": baseRawSet, "rawequal": baseRawEqual, "rawlen": baseRawLength, "type": baseType,
		"tostring": baseToString, "tonumber": baseToNumber, "select": baseSelect, "assert": baseAssert,
		"print": basePrint, "xpcall": baseHandledCall, "collectgarbage": baseCollectGarbage, "warn": baseWarn,
	}); err != nil {
		return err
	}
	load, err := state.NewHostFunction(baseLoad, environment)
	if err != nil {
		return err
	}
	for name, value := range map[string]Value{
		"load": load, "next": iterators.next, "_G": environment, "_VERSION": state.intern("Lua 5.5"),
	} {
		if err := state.Set(members, state.intern(name), value); err != nil {
			return err
		}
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
		// the handler's first four results are the call's: the fourth is a value to close when
		// the loop ends.
		return call.continueWith(handler, 1, 4)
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

// continueWith calls function with the first count arguments of this call, and makes its
// results, adjusted to expected of them unless that is negative, the results of this call.
func (call CallContext) continueWith(function Value, count, expected int) (int, error) {
	thread := call.thread
	thread.frames[len(thread.frames)-1].continuation = continuationResultsWaiting
	if err := thread.enter(function, nil, call.base, count, call.base, expected, false); err != nil {
		return 0, err
	}
	return 0, errContinueCall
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
	if frame, _ := call.thread.frameAt(level); value.Kind() == StringKind && level > 0 && frame != nil {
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
