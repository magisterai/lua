package lua

import "errors"

var ErrNotClosable = errors.New("to-be-closed variable got a non-closable value")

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
	depth := len(thread.frames)
	// a variable closed without an error is given no second argument, as in the reference.
	err := thread.callHandler(thread.handler(value, eventClose), thread.stackTop, 0, value)
	if err == nil && len(thread.frames) > depth {
		thread.frames[len(thread.frames)-1].marks |= frameCloser
	}
	if failure, failed := err.(*runtimeError); failed && failure.call {
		// the instruction was stepped back, so the frame no longer says what was being called.
		failure.call = false
		failure.message += " (metamethod 'close')"
	}
	return err
}

// an unwinding is a protected call that has caught an error and is closing the variables of the
// frames that failed, before it returns the error. each handler runs as a frame of its own above
// the failed ones, not as a call from go, so that it can yield as any function of a coroutine
// can. the failed frames stay until the last handler has run: they are marked, and the debug
// library does not count them.
//
// under a handler's frame is a frame that belongs to no function. it is what the handler returns
// to, which is where the next handler is entered or the error delivered.
type unwinding struct {
	// position is the frame of the protected call, and failure the error in force: a handler
	// that raises replaces it.
	position int
	failure  *executionFailure
	// hidden is how many frames are marked as failed on this call's account, and extent the
	// frame up to which they all are, so that no frame is looked at twice.
	hidden, extent int
}

// catch gives an error to the protected call at a frame, which may be closing variables for an
// earlier error: then this one was raised by a handler and takes the earlier one's place.
func (thread *executionThread) catch(position int, failure *executionFailure) error {
	if last := len(thread.unwinds) - 1; last >= 0 && thread.unwinds[last].position == position {
		thread.unwinds[last].failure = failure
		return thread.closeNext()
	}
	// most failed calls held no variable to close, and those need no record of an unwinding.
	if last := len(thread.closing) - 1; last < 0 || thread.closing[last] < thread.frames[position].base {
		thread.deliver(position, failure)
		return nil
	}
	thread.unwinds = append(thread.unwinds, unwinding{position: position, failure: failure, extent: position + 1})
	return thread.closeNext()
}

// deliver gives the protected call at a frame its results for an error: false and the error.
func (thread *executionThread) deliver(position int, failure *executionFailure) {
	base := thread.frames[position].base
	thread.unwind(position+1, base+2)
	thread.settle()
	thread.protectedDepth--
	thread.stack[base], thread.stack[base+1] = Boolean(false), failure.value
	frame := &thread.frames[position]
	frame.top, frame.continuation = 2, continuationProtectedReady
	thread.pendingFailure = nil
}

// closeNext enters the handler of the innermost variable the failed frames still hold, or with
// none left gives the protected call its results.
func (thread *executionThread) closeNext() error {
	record := &thread.unwinds[len(thread.unwinds)-1]
	base := thread.frames[record.position].base
	last := len(thread.closing) - 1
	if last < 0 || thread.closing[last] < base {
		position, failure := record.position, record.failure
		thread.unwound -= record.hidden
		record.failure, thread.unwinds = nil, thread.unwinds[:len(thread.unwinds)-1]
		thread.deliver(position, failure)
		return nil
	}
	value := thread.stack[thread.closing[last]]
	thread.closing = thread.closing[:last]
	record.hidden += thread.hideFrames(record.extent) + 1
	thread.unwound++
	top := thread.stackTop
	if len(thread.frames) == cap(thread.frames) {
		thread.growFrames()
	}
	thread.frames = append(thread.frames, callFrame{
		base: top, returnBase: top, continuation: continuationResultsWaiting, marks: frameUnwound | frameUnwinder,
	})
	record.extent = len(thread.frames)
	// nothing says how the handler was called: the reference gives it no name here either.
	handler, failure := thread.handler(value, eventClose), record.failure
	if failure.absent {
		return thread.callHandler(handler, top, 0, value)
	}
	return thread.callHandler(handler, top, 0, value, failure.value)
}

// closed is where a handler that closeNext entered returns to.
func (thread *executionThread) closed() error {
	record := &thread.unwinds[len(thread.unwinds)-1]
	thread.stackTop = thread.frames[len(thread.frames)-1].base
	thread.frames = thread.frames[:len(thread.frames)-1]
	thread.unwound--
	record.hidden--
	record.extent = len(thread.frames)
	return thread.closeNext()
}

// closeOnError runs the __close handlers of every variable at or above a stack index before the
// frames holding them are discarded, as calls from go: for an error that no protected call of
// this run caught, and for a coroutine that is closed. each receives the error being raised; an error raised by a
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

func (thread *executionThread) callClose(value Value, failure *executionFailure) (*executionFailure, error) {
	arguments := [2]Value{value, failure.value}
	count := 2
	if failure.absent {
		count = 1
	}
	err := thread.nestedCall(thread.handler(value, eventClose), arguments[:count]...)
	if err == nil {
		return nil, nil
	}
	if thread.interrupted != nil {
		return nil, thread.interrupted
	}
	if err == errCStackOverflow {
		return thread.describeFailure(err), nil
	}
	var raised *Error
	if !errors.As(err, &raised) {
		return nil, err
	}
	defer raised.Close()
	replaced, invalid := raised.Value()
	if invalid != nil {
		return nil, invalid
	}
	return &executionFailure{
		value: replaced, cause: raised.cause, handled: raised.handled, trace: raised.trace,
	}, nil
}

// closeForShutdown runs the __close handlers of the variables the main thread holds at or above
// a stack index, for a state that a function asked to be closed. the frames are left where the
// request stopped them and the handlers run above them, innermost first and with no error, as
// lua_close runs them. the variables of a coroutine are not closed, as there. it is called as
// the request passes each call from go, which is about to discard what it holds.
func (thread *executionThread) closeForShutdown(level int) {
	if thread != &thread.State.thread || len(thread.closing) == 0 {
		return
	}
	interrupted, boundary, abandoned := thread.interrupted, thread.boundary, thread.abandoned
	thread.interrupted, thread.boundary, thread.abandoned = nil, len(thread.frames), len(thread.frames)
	_, _ = thread.closeOnError(level, &executionFailure{absent: true})
	thread.interrupted, thread.boundary, thread.abandoned = interrupted, boundary, abandoned
}
