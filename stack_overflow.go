package lua

import (
	"errors"
	"fmt"
)

// stack overflow is an ordinary lua error, as in C Lua: pcall catches it, and what a handler
// sees is the reference's message. two limits raise it. the frame limit is the host's. the value
// limit bounds the stack of a recursion whose frames are large; it is above the reference's own,
// because a call here copies its arguments where the reference's frames overlap.
const (
	maximumStackValues = 4 * MaximumCallValues
	// the reference keeps this much of its stack back for whatever handles the overflow:
	// message handlers and __close methods, which run while the stack is still full.
	overflowFrames = 200
	overflowValues = overflowFrames * 64
	// maximumProtectedCalls is how deeply pcall and xpcall nest. they nest no go calls here, but
	// in the reference each is a C call, and its limit on those is what a program meets.
	maximumProtectedCalls = 200
)

var (
	errStackOverflow  = &runtimeError{message: "stack overflow", cause: ErrFrameLimit}
	errCStackOverflow = &runtimeError{message: "C stack overflow", cause: ErrHostCallLimit}
	errErrorHandling  = fmt.Errorf("error in error handling: %w", ErrFrameLimit)
)

// overflow reports a call the stack has no room for and opens the headroom for handling it.
// running out of that too is the reference's "error in error handling", which has no position.
func (thread *executionThread) overflow() error {
	if thread.overflowing {
		return &raisedError{value: thread.intern("error in error handling"), cause: errErrorHandling}
	}
	thread.overflowing, thread.swollen = true, true
	thread.frameLimit += overflowFrames
	return errStackOverflow
}

// settle withdraws the headroom once the stack is back inside its limits: an error caught by
// a handler that is itself running in the headroom leaves it open. the stack's length comes
// back inside the value limit too, because only growth is checked against it.
func (thread *executionThread) settle() {
	if !thread.overflowing || len(thread.frames) > thread.frameLimit-overflowFrames ||
		thread.stackTop > maximumStackValues {
		return
	}
	thread.overflowing = false
	thread.frameLimit -= overflowFrames
	if len(thread.stack) > maximumStackValues+registerWindow {
		thread.stack = thread.stack[:maximumStackValues+registerWindow]
	}
}

// configuredFrameLimit is the limit the host set, whether or not headroom is open.
func (thread *executionThread) configuredFrameLimit() int {
	if thread.overflowing {
		return thread.frameLimit - overflowFrames
	}
	return thread.frameLimit
}

func (thread *executionThread) stackValueLimit() int {
	if thread.overflowing {
		return maximumStackValues + overflowValues
	}
	return maximumStackValues
}

// overflowAtCaller is for an overflow noticed once the frame that caused it has been entered:
// the reference refuses the call instead, so its position is the caller's.
func (thread *executionThread) overflowAtCaller() error {
	err := thread.overflow()
	last := len(thread.frames) - 1
	if err != errStackOverflow || last < 1 || thread.frames[last].instruction != 0 {
		return err
	}
	caller := &thread.frames[last-1]
	if caller.routine == nil || len(caller.routine.Positions) == 0 || caller.instruction == 0 {
		return err
	}
	return &SourceError{Location: caller.routine.Location(caller.instruction - 1), Cause: err}
}

// protect counts a protected call whose frame is already marked as waiting, so that the error
// for one too many is caught by that call itself, as the reference's is. the count falls when
// the frame stops waiting: its callee or handler returned, or it caught an error.
func (thread *executionThread) protect() error {
	thread.protectedDepth++
	if thread.protectedDepth > maximumProtectedCalls {
		return errCStackOverflow
	}
	return nil
}

// handle gives a failure to the message handler it was raised under: that of the nearest
// protected call below, when that call is an xpcall. the handler runs here, where the error
// happened and before any frame is discarded, so that it can look at the stack; what it returns
// becomes the error value. a pcall in between has no handler, as in the reference.
//
// an error raised by the handler goes to the handler again, one call inside another. in the
// reference each such call nests a C call: at that limit the handler is told so, and a little
// past it the result is "error in error handling".
func (thread *executionThread) handle(failure *executionFailure) (*executionFailure, error) {
	for attempts := 0; ; attempts++ {
		if failure.handled || errors.Is(failure.cause, errErrorHandling) {
			return failure, nil
		}
		handler, found := thread.messageHandler()
		if !found {
			return failure, nil
		}
		value := failure.value
		switch level := thread.protectedDepth + thread.handling + attempts + 1; {
		case level == maximumProtectedCalls:
			value = thread.intern("C stack overflow")
		case level >= maximumProtectedCalls*11/10:
			return &executionFailure{
				value: thread.intern("error in error handling"), cause: errErrorHandling, handled: true,
			}, nil
		}
		thread.pendingFailure = failure
		thread.handling++
		result, err := thread.callMessageHandler(handler, value)
		thread.handling--
		if err == nil {
			if result.Kind() == NilKind {
				result = thread.intern("<no error object>")
			}
			return &executionFailure{value: result, cause: failure.cause, raised: failure.raised, handled: true}, nil
		}
		if thread.interrupted != nil {
			return nil, thread.interrupted
		}
		var raised *Error
		if !errors.As(err, &raised) {
			return nil, err
		}
		replaced, invalid := raised.Value()
		raised.Close()
		if invalid != nil {
			return nil, invalid
		}
		// an error the handler raised has been to the handler already, unless there was no
		// room to call it: then it is tried again with the headroom that failure opened.
		failure = &executionFailure{value: replaced, cause: raised.cause, handled: raised.handled}
	}
}

// messageHandler finds the handler an error raised now belongs to.
func (thread *executionThread) messageHandler() (Value, bool) {
	floor := max(thread.finalizing-1, thread.abandoned, 0)
	position := thread.protectedFrame(floor)
	// a host function's call is the nearer protected call when none stands above its frames.
	if thread.handlerThread == thread && thread.handlerDepth >= floor && thread.handlerDepth > position {
		return thread.hostHandler, true
	}
	if position < 0 || thread.frames[position].continuation != continuationHandledWaiting {
		return Nil(), false
	}
	return thread.stack[thread.frames[position].base+1], true
}

// callMessageHandler runs a handler to completion above the frames that failed.
func (thread *executionThread) callMessageHandler(handler, value Value) (Value, error) {
	roots, activation := len(thread.hostRoots), thread.activeHost
	thread.root(value)
	thread.activeHost = 0
	defer func() {
		thread.activeHost = activation
		thread.dropRoots(roots)
	}()
	arguments, storage := [1]Value{value}, [1]Value{}
	results, err := thread.invoke(handler, &thread.functions.at(handler.index()).value, arguments[:], storage[:0])
	if err != nil || len(results) == 0 {
		return Nil(), err
	}
	return results[0], nil
}
