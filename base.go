package lua

import (
	"errors"
	"fmt"
)

// OpenBase installs the currently implemented base functions, error and pcall, in environment.
// Loading a chunk does not install libraries implicitly. xpcall and the rest of base remain unsupported.
func (state *State) OpenBase(environment Value) error {
	table, err := state.table(environment)
	if err != nil {
		return err
	}
	for _, entry := range []struct {
		name     string
		function HostFunction
	}{
		{"error", baseError}, {"pcall", baseProtectedCall},
	} {
		function, err := state.NewHostFunction(entry.function)
		if err != nil {
			return err
		}
		if err := state.store(table, state.intern(entry.name), function); err != nil {
			return err
		}
	}
	return nil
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
