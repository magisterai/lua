package lua

import "errors"

// what follows lets a host drive a coroutine as a script does: make one of a function, resume
// it for the values it yields, and close it. a coroutine a host resumes is the same object a
// script would, so each can resume what the other made.

var ErrCoroutineExpected = errors.New("coroutine value required")

// NewCoroutine makes a coroutine that calls function when it is first resumed.
func (state *State) NewCoroutine(function Value) (Value, error) {
	if state.closed {
		return Nil(), ErrClosedState
	}
	if resolveSlot(state, &state.functions, function, FunctionKind) == nil {
		return Nil(), state.objectError(function, ErrFunctionExpected)
	}
	if err := state.reserveForHost(coroutineOverheadBytes); err != nil {
		return Nil(), err
	}
	return state.hold(state.newCoroutine(function)), nil
}

func (state *State) coroutineOf(value Value) (*coroutineObject, error) {
	if err := state.validate(value); err != nil {
		return nil, err
	}
	coroutine := state.coroutine(value)
	if coroutine == nil {
		return nil, ErrCoroutineExpected
	}
	return coroutine, nil
}

// Resume runs a coroutine until it yields, returns or fails. The arguments go to its function
// the first time, and after that are what its yield returns. The results appended to destination
// are what it yielded or returned, and finished says which: a finished coroutine is dead.
//
// A coroutine that fails is dead, and its error is an *Error as from Call. It keeps its stack
// until it is closed or collected, so that a traceback can be taken of it. Resume starts a call
// of its own, with a fresh instruction budget, so it is not for a host function that is itself
// being called: there, call coroutine.resume.
func (state *State) Resume(coroutine Value, arguments, destination []Value) (results []Value, finished bool,
	err error) {
	thread := &state.thread
	if thread.executing {
		return destination, false, ErrReentrantCall
	}
	object, err := state.coroutineOf(coroutine)
	if err != nil {
		return destination, false, err
	}
	if len(arguments) != 0 {
		if err := state.checkArguments(arguments); err != nil {
			return destination, false, err
		}
	}
	top := thread.stackTop
	thread.executing = true
	thread.remaining, thread.suspended, thread.stackExhausted = thread.instructionLimit, 0, false
	thread.interrupted, thread.stopped = nil, nil
	thread.slice = budgetSlice{}
	thread.armSlice()
	defer func() {
		thread.unwind(0, top)
		thread.executing = false
		thread.settle()
		if thread.memoryError() != nil || thread.swollen {
			thread.shedStack()
		}
		state.finishShutdown()
	}()
	thread.resizeStack(top + len(arguments))
	copy(thread.stack[top:], arguments)
	start, count, err := thread.resume(coroutine, top, len(arguments))
	if err != nil {
		if thread.interrupted != nil {
			return destination, true, state.stoppedAt(thread.interrupted)
		}
		if failure, failed := err.(*executionFailure); failed {
			// a coroutine that failed keeps its stack, and it is the host that resumed it.
			if failure.trace == nil && object.thread != nil {
				failure.trace = object.thread.stackTraced()
			}
			return destination, true, thread.exportError(failure)
		}
		// the coroutine could not be resumed at all, and is as it was.
		return destination, object.status == coroutineDead, err
	}
	child := object.thread
	results = append(destination, child.stack[start:start+count]...)
	if object.status == coroutineDead {
		child.retire()
	}
	return results, object.status == coroutineDead, nil
}

// CoroutineStatus is a coroutine's state in Lua's words: "suspended", "running", "normal" or
// "dead". Outside a call, a coroutine a host holds is suspended or dead.
func (state *State) CoroutineStatus(coroutine Value) (string, error) {
	object, err := state.coroutineOf(coroutine)
	if err != nil {
		return "", err
	}
	return state.current.statusOf(object), nil
}

// CloseCoroutine ends a suspended coroutine, or one that failed: the __close handlers of the
// variables it still holds run, and its stack is given back. The error it returns is the one the
// coroutine died of, or one a handler raised, as an *Error.
func (state *State) CloseCoroutine(coroutine Value) error {
	thread := &state.thread
	if thread.executing {
		return ErrReentrantCall
	}
	object, err := state.coroutineOf(coroutine)
	if err != nil {
		return err
	}
	if status := thread.statusOf(object); status != "suspended" && status != "dead" {
		return errors.New("cannot close a " + status + " coroutine")
	}
	thread.executing = true
	thread.remaining, thread.suspended, thread.stackExhausted = thread.instructionLimit, 0, false
	thread.interrupted, thread.stopped = nil, nil
	thread.slice = budgetSlice{}
	thread.armSlice()
	roots := len(thread.hostRoots)
	defer func() {
		thread.dropRoots(roots)
		thread.executing = false
		thread.settle()
		state.finishShutdown()
	}()
	failure, err := thread.closeCoroutine(object, object.stopped())
	if err != nil {
		return err
	}
	if failure != nil {
		return thread.exportError(failure)
	}
	return nil
}

// Yield suspends the coroutine a host function is running in, as coroutine.yield does for a
// script. The values go to whatever resumed the coroutine, a script or State.Resume, and what
// the next resume passes become the results of the function. The function returns what Yield
// returns and does nothing after it:
//
//	func await(call lua.CallContext) (int, error) {
//		return call.Yield(call.Argument(0))
//	}
//
// It fails where coroutine.yield fails: outside a coroutine, and in a function that a host
// function called with CallContext.Call. Yieldable tells beforehand.
func (call CallContext) Yield(values ...Value) (int, error) {
	count, err := call.Return(values...)
	if err != nil {
		return 0, err
	}
	return call.yieldValues(count)
}

// Yieldable reports whether Yield can suspend the function that asks.
func (call CallContext) Yieldable() bool { return call.active() && call.thread.yieldable() }
