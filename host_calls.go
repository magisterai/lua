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
// Results are borrowed; retain objects needed across collection. An error's LuaError root
// must be closed when handled, or transferred by returning the error from the callback.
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
		thread.interrupted = ErrHostCallLimit
		return destination, ErrHostCallLimit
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

// Raise preserves a Lua value; Lua 5.5 replaces nil with "<no error object>". The error is borrowed for
// this callback; its value remains rooted even if the callback collects before returning.
func (call CallContext) Raise(value Value) error {
	if !call.active() {
		return ErrInactiveCallContext
	}
	if err := call.thread.validate(value); err != nil {
		return err
	}
	if value.Kind() == NilKind {
		value = call.thread.intern("<no error object>")
	}
	call.thread.root(value)
	return &raisedError{value: value, cause: errors.New(call.thread.errorMessage(value))}
}

func (thread *executionThread) invokeHost(position int) (int, error) {
	previous, rootBase := thread.activeHost, len(thread.hostRoots)
	thread.nextHost++
	if thread.nextHost == 0 {
		panic("host activation identities exhausted")
	}
	thread.activeHost = thread.nextHost
	// callbacks allocate through the state, which cannot step the collector itself: here the
	// arguments are on the stack, inside the callback its go variables hold values nothing roots.
	thread.pace()
	if len(thread.finalizeQueue) != 0 && !thread.collecting {
		if err := thread.runQueuedFinalizers(); err != nil {
			return 0, err
		}
	}
	frame := &thread.frames[position]
	function := thread.functions.at(frame.function.index()).value.host
	count, err := function(CallContext{thread, frame.base, int(frame.top), thread.activeHost})
	thread.activeHost = previous
	thread.dropRoots(rootBase)
	if err == nil || err == errContinueCall {
		return count, err
	}
	return count, thread.receiveHostError(err)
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
	if count < 0 || count > 256 || frame.base+count > thread.stackTop {
		return false, 0, 0, errors.New("host returned invalid result count")
	}
	done, start, count = thread.finish(frame.base, count, boundary)
	return done, start, count, nil
}

func (thread *executionThread) receiveHostError(err error) error {
	known := err
	switch err.(type) {
	case *LuaError, *raisedError:
	default:
		known = wrappedHostFailure(err)
	}
	// A returned LuaError transfers its root. Preserve the value before releasing it;
	// pendingFailure roots it throughout subsequent unwinding and result delivery.
	switch failure := known.(type) {
	case *LuaError:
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
		thread.pendingFailure = &executionFailure{value: value, cause: err}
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
	var owned *LuaError
	if errors.As(err, &owned) {
		return owned
	}
	var raised *raisedError
	if errors.As(err, &raised) {
		return raised
	}
	return nil
}
