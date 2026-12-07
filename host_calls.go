package lua

import "errors"

var (
	ErrInactiveCallContext = errors.New("call context is not the active host callback")
	ErrHostCallLimit       = errors.New("nested host callback limit exceeded")
	errContinueCall        = errors.New("internal call continuation")
)

// Native Go callbacks consume Go stack on reentry, unlike ordinary or protected Lua calls.
const maximumHostCalls = 128

func (call CallContext) active() bool {
	// The invocation boundary clears or restores activeHost on every exit, including panic.
	return call.thread != nil && call.activation != 0 &&
		call.thread.activeHost == call.activation
}

// Call executes Lua synchronously within this callback, sharing the outer limits.
// Results are borrowed; retain objects needed across collection. An Error it returns must be
// closed when handled, or handed on by returning it from the callback.
func (call CallContext) Call(function Value, arguments, destination []Value) ([]Value, error) {
	if !call.active() {
		return destination, ErrInactiveCallContext
	}
	thread := call.thread
	if thread.interrupted != nil {
		return destination, thread.interrupted
	}
	slot := resolveSlot(thread.State, &thread.functions, function, FunctionKind)
	if slot == nil {
		return destination, thread.objectError(function, ErrFunctionExpected)
	}
	if len(arguments) != 0 {
		if err := thread.checkArguments(arguments); err != nil {
			return destination, err
		}
	}
	if thread.hostDepth >= maximumHostCalls {
		return destination, errCStackOverflow
	}
	thread.hostDepth++
	thread.activeHost = 0
	defer func() { thread.activeHost = call.activation; thread.hostDepth-- }()
	results, err := thread.invoke(function, &slot.value, arguments, destination)
	if err == nil {
		// the callback holds these results in go variables until it returns.
		thread.root(results[len(destination):]...)
		if thread.memoryError() != nil && !(thread.reclaim() && thread.memoryError() == nil) {
			return results[:len(destination)], ErrMemoryLimit
		}
	}
	return results, err
}

// Raise preserves a Lua value. Lua 5.5 replaces nil with "<no error object>", once a message
// handler the error was raised under has been given the nil. The error is borrowed for this
// callback; its value remains rooted even if the callback collects before returning.
func (call CallContext) Raise(value Value) error {
	if !call.active() {
		return ErrInactiveCallContext
	}
	if err := call.thread.validate(value); err != nil {
		return err
	}
	call.thread.root(value)
	return &raisedError{value: value, state: call.thread.State}
}

// CloseState closes the state from inside a call, as a C function that calls lua_close does,
// and is how os.exit closes a state before the process ends. The function returns the error
// CloseState returns and does nothing after it. The script stops there and no protected call
// catches that. The variables the main thread holds to be closed are closed, with no error.
// When the call the host made is over, every finalizer runs, the state is closed and finished
// is called. If finished returns, the host's call returns an error that matches ErrClosedState.
//
// From a finalizer that runs because the host is closing the state, the finalizers that are
// left run and finished is called when Close is done. When more than one function asks, the
// finished of the last one is called.
func (call CallContext) CloseState(finished func()) error {
	if !call.active() {
		return ErrInactiveCallContext
	}
	if finished == nil {
		finished = func() {}
	}
	// a function that asks while the state is being closed for another is the one obeyed.
	call.thread.State.shutdown = finished
	return ErrClosedState
}

func (thread *executionThread) invokeHost(position int) (int, error) {
	previous, rootBase := thread.activeHost, len(thread.hostRoots)
	thread.nextHost++
	if thread.nextHost == 0 {
		panic("host activation identities exhausted")
	}
	thread.activeHost = thread.nextHost
	extent := thread.hostExtent
	thread.hostExtent = thread.frames[position].base + int(thread.frames[position].top)
	// callbacks allocate through the state, which cannot step the collector itself: here the
	// arguments are on the stack, inside the callback its go variables hold values nothing roots.
	thread.pace()
	if thread.finalizersDue() {
		if err := thread.runQueuedFinalizers(); err != nil {
			thread.hostExtent = extent
			return 0, err
		}
	}
	frame := &thread.frames[position]
	function := thread.functions.at(frame.function.index()).value.host
	count, err := function(CallContext{thread, frame.base, int(frame.top), thread.activeHost})
	thread.hostExtent = extent
	thread.activeHost = previous
	thread.dropRoots(rootBase)
	if err == nil || err == errContinueCall || err == errYield || err == errCloseSelf {
		return count, err
	}
	return count, thread.receiveHostError(err)
}

// callHost runs a host function called with a fixed argument count to completion, without a
// second pass through the interpreter loop. the function works in place: its frame begins at the
// arguments, in the caller's own registers, and nothing is copied. this is sound because the
// compiler places a call's operands at the top of the registers in use, so everything from the
// arguments up is free: for results, and for the frames of whatever the function calls. pcall
// and xpcall leave their frame waiting for a callee, which is entered above the caller's
// registers as any call is, and whose results come back to the waiting frame's own slots.
// a call that cannot proceed takes the general path, which reports the reason where the
// interpreter can resume.
func (thread *executionThread) callHost(function Value, object *functionObject, arguments, count, returnBase,
	expected int) error {
	position := len(thread.frames)
	if thread.remaining == 0 || position >= thread.frameLimit || thread.frames[position-1].routine == nil {
		return thread.enter(function, object, arguments, count, returnBase, expected, false)
	}
	thread.remaining--
	if position == cap(thread.frames) {
		thread.growFrames()
	}
	// written where it stands, as enterFixed writes a lua frame.
	thread.frames = thread.frames[:position+1]
	frame := &thread.frames[position]
	frame.function, frame.routine, frame.base, frame.instruction = function, nil, arguments, 0
	frame.returnBase, frame.variableCount, frame.top, frame.expectedResults = returnBase, 0, int32(count), int32(expected)
	frame.continuation, frame.tail, frame.extraArguments, frame.marks = continuationNone, false, 0, 0
	// what follows is invokeHost, with the function already in hand.
	previous, rootBase, extent := thread.activeHost, len(thread.hostRoots), thread.hostExtent
	thread.nextHost++
	if thread.nextHost == 0 {
		panic("host activation identities exhausted")
	}
	thread.activeHost, thread.hostExtent = thread.nextHost, arguments+count
	thread.pace()
	if thread.finalizersDue() {
		if err := thread.runQueuedFinalizers(); err != nil {
			thread.hostExtent = extent
			return err
		}
	}
	produced, err := object.host(CallContext{thread, arguments, count, thread.activeHost})
	thread.hostExtent, thread.activeHost = extent, previous
	thread.dropRoots(rootBase)
	if thread.interrupted != nil {
		return thread.interrupted
	}
	if err != nil {
		if err == errContinueCall {
			return nil
		}
		if err == errYield || err == errCloseSelf {
			return err
		}
		return thread.receiveHostError(err)
	}
	if produced < 0 || produced > MaximumCallValues || arguments+produced > thread.stackTop {
		return errors.New("host returned invalid result count")
	}
	caller := &thread.frames[position-1]
	end := returnBase + expected
	// a call with a fixed argument count always wants a fixed number of results.
	switch {
	case expected == 1 && produced != 0:
		thread.stack[returnBase] = thread.stack[arguments]
	default:
		available := min(produced, expected)
		copy(thread.stack[returnBase:], thread.stack[arguments:arguments+available])
		clear(thread.stack[returnBase+available : end])
	}
	thread.resizeStack(max(caller.base+caller.routine.registers, end))
	// a host frame holds no pointer, so the slot it leaves needs no clearing.
	thread.frames = thread.frames[:position]
	return nil
}

// advanceHost performs the next step of the innermost frame when it belongs to a host function:
// delivering a completed protected call, or invoking the callback and delivering its results.
// Like one instruction, each step consumes one unit of the instruction budget.
func (thread *executionThread) advanceHost(boundary int) (done bool, start, count int, err error) {
	if thread.remaining == 0 {
		return false, 0, 0, thread.exhaustion()
	}
	thread.remaining--
	position := len(thread.frames) - 1
	frame := &thread.frames[position]
	if frame.continuation == continuationProtectedReady {
		if frame.marks&frameUnwinder != 0 {
			return false, 0, 0, thread.closed()
		}
		done, start, count = thread.finish(frame.base, int(frame.top), boundary)
		return done, start, count, nil
	}
	count, err = thread.invokeHost(position)
	if thread.interrupted != nil {
		return false, 0, 0, thread.interrupted
	}
	if err == errContinueCall {
		return false, 0, 0, nil
	}
	if err != nil {
		return false, 0, 0, err
	}
	// Reentry can move the frame backing array. Never retain a frame pointer over a callback.
	frame = &thread.frames[position]
	if count < 0 || count > MaximumCallValues || frame.base+count > thread.stackTop {
		return false, 0, 0, errors.New("host returned invalid result count")
	}
	if thread.hook.mask != 0 {
		frame.top = int32(count)
		if err := thread.hostReturned(count); err != nil {
			return false, 0, 0, err
		}
		frame = &thread.frames[position]
	}
	done, start, count = thread.finish(frame.base, count, boundary)
	return done, start, count, nil
}

func (thread *executionThread) receiveHostError(err error) error {
	known := err
	switch err.(type) {
	case *Error, *raisedError:
	default:
		known = wrappedHostFailure(err)
	}
	// A returned Error transfers its root. Preserve the value before releasing it;
	// pendingFailure roots it throughout subsequent unwinding and result delivery.
	switch failure := known.(type) {
	case *Error:
		if failure == nil {
			return ErrInvalidValue
		}
		value, invalid := failure.Value()
		if invalid != nil {
			return invalid
		}
		if invalid := thread.validate(value); invalid != nil {
			return invalid
		}
		thread.pendingFailure = &executionFailure{
			value: value, cause: err, handled: failure.handled, trace: failure.trace,
		}
		failure.Close()
		return thread.pendingFailure
	case *raisedError:
		if failure == nil {
			return ErrInvalidValue
		}
		if invalid := thread.validate(failure.value); invalid != nil {
			return invalid
		}
	}
	return err
}

func wrappedHostFailure(err error) error {
	var owned *Error
	if errors.As(err, &owned) {
		return owned
	}
	var raised *raisedError
	if errors.As(err, &raised) {
		return raised
	}
	return nil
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

// hold keeps a value the host just created alive until the running callback or call returns.
// outside execution nothing collects, so nothing is held.
func (state *State) hold(value Value) Value {
	if state.thread.executing {
		state.current.root(value)
	}
	return value
}

// root and dropRoots charge each callback root, so a callback cannot hold memory the limit
// does not see. scalars need no root.
func (thread *executionThread) root(values ...Value) {
	for _, value := range values {
		if value.isObject() {
			thread.hostRoots = append(thread.hostRoots, value)
			thread.charge(valueBytes)
		}
	}
}

func (thread *executionThread) dropRoots(count int) {
	if len(thread.hostRoots) != count {
		thread.release((len(thread.hostRoots) - count) * valueBytes)
		thread.hostRoots = thread.hostRoots[:count]
	}
}
