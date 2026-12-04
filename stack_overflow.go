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

// handlerArgument decides whether an error reaching an xpcall frame goes to its message handler,
// and with what value. an error raised by the handler itself goes to the handler again, as in
// the reference, where each such call nests a C call: at that limit the handler is told so, and
// a little past it the result is "error in error handling".
func (thread *executionThread) handlerArgument(kind continuationKind, base int,
	failure *executionFailure) (Value, bool) {
	if kind == continuationHandledWaiting {
		return failure.value, true
	}
	if kind != continuationHandlerRunning || errors.Is(failure.cause, errErrorHandling) {
		return Nil(), false
	}
	switch level := thread.protectedDepth + int(thread.stack[base+3].payload) + 1; {
	case level == maximumProtectedCalls:
		return thread.intern("C stack overflow"), true
	case level < maximumProtectedCalls*11/10:
		return failure.value, true
	}
	return Nil(), false
}
