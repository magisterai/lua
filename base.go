package lua

import (
	"errors"
	"fmt"
)

// baseIterators are the functions pairs and ipairs hand to generic loops. they are created once
// per state and rooted by the collector, so a program cannot make them stale by clearing globals.
type baseIterators struct{ next, array Value }

// OpenBase installs the implemented base functions in environment: error, pcall, next, pairs,
// ipairs, setmetatable, getmetatable, rawget, rawset, rawequal, and rawlen.
// loading a chunk does not install libraries implicitly.
func (state *State) OpenBase(environment Value) error {
	table, err := state.table(environment)
	if err != nil {
		return err
	}
	if state.iterators.next.Kind() == NilKind {
		if state.iterators.next, err = state.NewHostFunction(baseNext); err != nil {
			return err
		}
		if state.iterators.array, err = state.NewHostFunction(baseArrayNext); err != nil {
			return err
		}
	}
	for _, entry := range []struct {
		name     string
		function HostFunction
	}{
		{"error", baseError}, {"pcall", baseProtectedCall}, {"pairs", basePairs}, {"ipairs", baseArrayPairs},
		{"setmetatable", baseSetMetatable}, {"getmetatable", baseGetMetatable}, {"rawget", baseRawGet},
		{"rawset", baseRawSet}, {"rawequal", baseRawEqual}, {"rawlen", baseRawLength},
	} {
		function, err := state.NewHostFunction(entry.function)
		if err != nil {
			return err
		}
		if err := state.store(table, state.intern(entry.name), function); err != nil {
			return err
		}
	}
	return state.store(table, state.intern("next"), state.iterators.next)
}

func baseNext(call CallContext) (int, error) {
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
	if table.Kind() != TableKind {
		return 0, ErrTableExpected
	}
	return call.setResults(call.thread.iterators.next, table, Nil())
}

func baseArrayPairs(call CallContext) (int, error) {
	if call.argumentCount == 0 {
		return 0, errors.New("bad argument #1 to 'ipairs' (table expected, got no value)")
	}
	return call.setResults(call.thread.iterators.array, call.Argument(0), Integer(0))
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

func (call CallContext) setResults(values ...Value) (int, error) {
	for index, value := range values {
		if err := call.SetResult(index, value); err != nil {
			return 0, err
		}
	}
	return len(values), nil
}

func baseProtectedCall(call CallContext) (int, error) {
	if call.argumentCount == 0 {
		return 0, errors.New("bad argument #1 to 'pcall' (value expected)")
	}
	thread := call.thread
	frame := &thread.frames[len(thread.frames)-1]
	frame.continuation = continuationProtectedWaiting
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
	if value.Kind() == StringKind && level > 0 && level < int64(len(call.thread.frames)) {
		frame := &call.thread.frames[len(call.thread.frames)-1-int(level)]
		if frame.routine != nil && len(frame.routine.Positions) != 0 && frame.instruction > 0 {
			location := frame.routine.Location(frame.instruction - 1)
			text := call.thread.errorMessage(value)
			value = call.thread.intern(fmt.Sprintf("%s:%d: %s", location.Source, location.Line, text))
			failure := call.Raise(value).(*raisedError)
			failure.cause = &SourceError{Location: location, Cause: errors.New(text)}
			return 0, failure
		}
	}
	return 0, call.Raise(value)
}
