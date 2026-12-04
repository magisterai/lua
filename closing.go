package lua

import "errors"

var (
	ErrNotClosable   = errors.New("to-be-closed variable got a non-closable value")
	ErrGlobalDefined = errors.New("global variable already defined")
)

// markClose registers a to-be-closed variable. nil and false need no closing; any other value
// must have a __close handler now, though the handler is looked up again when it is called.
func (thread *executionThread) markClose(index int, name Value) error {
	value := thread.stack[index]
	if !value.Truth() {
		return nil
	}
	if thread.handler(value, eventClose).Kind() == NilKind {
		return &runtimeError{message: "variable '" + thread.strings.at(name.index()).value.text +
			"' got a non-closable value", cause: ErrNotClosable}
	}
	thread.closing = append(thread.closing, index)
	return nil
}

func (state *State) definedError(name Value) error {
	return &runtimeError{
		message: "global '" + state.strings.at(name.index()).value.text + "' already defined", cause: ErrGlobalDefined,
	}
}

// closeScope leaves the scopes at and above a stack index: captured variables are closed, and
// the innermost pending __close handler is entered. the instruction that asked is set to run
// again, so it enters the next handler when this one returns and continues once none is left.
func (thread *executionThread) closeScope(level int) error {
	if len(thread.openUpvalues) != 0 {
		thread.closeUpvalues(level)
	}
	last := len(thread.closing) - 1
	if last < 0 || thread.closing[last] < level {
		return nil
	}
	value := thread.stack[thread.closing[last]]
	thread.closing = thread.closing[:last]
	thread.frames[len(thread.frames)-1].instruction--
	// the handler's results are discarded; its return window is the argument area.
	err := thread.callHandler(thread.handler(value, eventClose), thread.stackTop, 0, value, Nil())
	if failure, failed := err.(*runtimeError); failed && failure.call {
		// the instruction was stepped back, so the frame no longer says what was being called.
		failure.call = false
		failure.message += " (metamethod 'close')"
	}
	return err
}

// closeOnError runs the __close handlers of every variable at or above a stack index before the
// frames holding them are discarded. each receives the error being raised; an error raised by a
// handler replaces it. an interruption stops the closing and is returned as the error.
func (thread *executionThread) closeOnError(level int, failure *executionFailure) (*executionFailure, error) {
	for {
		last := len(thread.closing) - 1
		if last < 0 || thread.closing[last] < level {
			return failure, nil
		}
		value := thread.stack[thread.closing[last]]
		thread.closing = thread.closing[:last]
		replacement, err := thread.callClose(value, failure)
		if err != nil {
			return nil, err
		}
		if replacement != nil {
			failure = replacement
		}
	}
}

// nestedCall runs a metamethod to completion from inside the runtime, at a point where the
// frames below are consistent. like host reentry it nests go calls, so it shares that limit.
// the arguments stay rooted for the duration.
func (thread *executionThread) nestedCall(handler Value, arguments ...Value) error {
	if thread.hostDepth >= maximumHostCalls {
		return errCStackOverflow
	}
	roots, activation := len(thread.hostRoots), thread.activeHost
	thread.root(arguments...)
	thread.hostDepth++
	thread.activeHost = 0
	defer func() {
		thread.activeHost = activation
		thread.hostDepth--
		thread.dropRoots(roots)
	}()
	var object *functionObject
	if handler.Kind() == FunctionKind {
		object = &thread.functions.at(handler.index()).value
	}
	_, err := thread.invoke(handler, object, arguments, nil)
	return err
}

func (thread *executionThread) callClose(value Value, failure *executionFailure) (*executionFailure, error) {
	err := thread.nestedCall(thread.handler(value, eventClose), value, failure.value)
	if err == nil {
		return nil, nil
	}
	if thread.interrupted != nil {
		return nil, thread.interrupted
	}
	if err == errCStackOverflow {
		return thread.describeFailure(err), nil
	}
	var raised *LuaError
	if !errors.As(err, &raised) {
		return nil, err
	}
	defer raised.Close()
	replaced, invalid := raised.Value()
	if invalid != nil {
		return nil, invalid
	}
	return &executionFailure{value: replaced, cause: raised.cause}, nil
}
