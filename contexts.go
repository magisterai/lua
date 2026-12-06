package lua

import (
	"context"
	"errors"
)

// ErrContextDone matches the error of a call that ended because its context was done. The error
// also matches what the context reports, context.Canceled or context.DeadlineExceeded, and the
// cause the context was cancelled with.
var ErrContextDone = errors.New("context done")

// errWatched matches a contextError for as long as the call it ended is still being left.
var errWatched = errors.New("call in progress")

// contextInterval is how many instructions a call runs between two looks at its context: few
// enough that a context which is done is noticed soon, and many enough that stopping to look is
// a small part of running them.
const contextInterval = 1 << 14

// a contextWatch is the context of one call in progress. a context that can never be done is
// kept too, for the values a host function may read from it.
type contextWatch struct {
	ctx  context.Context
	done <-chan struct{}
	// running says the call has not returned. the error that ended it stops every call inside
	// it and no protected call catches it; once the call has returned, the error is an
	// ordinary one to whoever made the call.
	running bool
	failure *contextError
	// raises says the context does not end the call: it raises an error in the script, once.
	raises, raised bool
}

// a raisingContext is a context marked by Raising.
type raisingContext struct{ context.Context }

// Raising returns ctx marked for CallWithContext, so that the call does not end when ctx is
// done. An error is raised in the script instead, once, before the next instruction of a Lua
// function, and a protected call catches it as it catches any error: a script that is
// interrupted this way can clean up and go on. The message of the error is the cause the
// context was cancelled with, after the position, and the error matches ErrContextDone. A
// host function that works for long is not interrupted, as a C function is not in C Lua.
//
// The mark is for the one call: a context made from ctx is not marked.
func Raising(ctx context.Context) context.Context { return raisingContext{ctx} }

// a contextRaise is the error a context that raises gives the script.
type contextRaise struct{ reason, cause error }

func (failure *contextRaise) Error() string        { return failure.cause.Error() }
func (failure *contextRaise) Unwrap() []error      { return []error{failure.reason, failure.cause} }
func (failure *contextRaise) Is(target error) bool { return target == ErrContextDone }

type contextError struct {
	watch         *contextWatch
	reason, cause error
}

func (failure *contextError) Error() string   { return failure.cause.Error() }
func (failure *contextError) Unwrap() []error { return []error{failure.reason, failure.cause} }

func (failure *contextError) Is(target error) bool {
	return target == ErrContextDone || target == errWatched && failure.watch.running
}

// ended reports the error of a watch whose context is done, or nil. a context that raises
// ends nothing.
func (watch *contextWatch) ended() error {
	if watch.raises {
		return nil
	}
	select {
	case <-watch.done:
		if watch.failure == nil {
			watch.failure = &contextError{watch: watch, reason: watch.ctx.Err(), cause: context.Cause(watch.ctx)}
		}
		return watch.failure
	default:
		return nil
	}
}

// contextDone is the error of the outermost call in progress whose context is done, or nil.
func (state *State) contextDone() error {
	if state.watched == 0 {
		return nil
	}
	for _, watch := range state.watches {
		if err := watch.ended(); err != nil {
			return err
		}
	}
	return nil
}

// contextRaised is the error to raise for a context that raises and is done, the first time it
// is asked after that, or nil.
func (state *State) contextRaised() error {
	if state.watched == 0 {
		return nil
	}
	for _, watch := range state.watches {
		if !watch.raises || watch.raised {
			continue
		}
		select {
		case <-watch.done:
			watch.raised = true
			return &contextRaise{reason: watch.ctx.Err(), cause: context.Cause(watch.ctx)}
		default:
		}
	}
	return nil
}

// watch begins a call under a context, which may be done already.
func (thread *executionThread) watch(ctx context.Context) (*contextWatch, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	state := thread.State
	// a call whose context ended nothing leaves its watch for the next call.
	watch := state.spareWatch
	if watch == nil {
		watch = new(contextWatch)
	}
	state.spareWatch = nil
	_, raises := ctx.(raisingContext)
	*watch = contextWatch{ctx: ctx, done: ctx.Done(), running: true, raises: raises}
	if err := watch.ended(); err != nil {
		watch.running = false
		return nil, err
	}
	// a thread that is running is sliced anew, for a slice it holds may be a long one.
	thread.disarmSlice()
	state.watches = append(state.watches, watch)
	if watch.done != nil {
		state.watched++
	}
	if thread.executing || thread.resumer != nil {
		thread.armSlice()
	}
	return watch, nil
}

// unwatch ends the call a watch was begun for. if it was this context that stopped the call,
// the thread is no longer interrupted: the caller has the error, and goes on.
func (thread *executionThread) unwatch(watch *contextWatch) {
	state := thread.State
	if state.closed {
		// the call closed the state, and its watches went with it.
		return
	}
	last := len(state.watches) - 1
	state.watches[last] = nil
	state.watches = state.watches[:last]
	if watch.done != nil {
		state.watched--
	}
	watch.running = false
	if watch.failure == nil {
		// no error refers to the watch, so it can serve again. it lets go of its context.
		*watch = contextWatch{}
		state.spareWatch = watch
		return
	}
	if thread.interrupted != nil && errors.Is(thread.interrupted, watch.failure) {
		thread.interrupted, state.stopped = nil, nil
		thread.settle()
	}
}

// CallWithContext is Call for a call that ends when ctx is done: when it is cancelled, from any
// goroutine, or its deadline passes. The error then matches ErrContextDone and ctx.Err(), no
// protected call in the script catches it, and no __close handler runs for it, as when the
// instruction limit ends a call. The state is as usable afterwards as after any error.
//
// The context is looked at every few thousand instructions and whenever a host function charges
// for its work, so a script cannot outrun it. A host function that waits for something else,
// such as a file or a network, is not interrupted: it reads the context with CallContext.Context
// and gives it to what it waits for.
func (state *State) CallWithContext(ctx context.Context, function Value,
	arguments, destination []Value) ([]Value, error) {
	thread := &state.thread
	if thread.executing {
		return destination, ErrReentrantCall
	}
	watch, err := thread.watch(ctx)
	if err != nil {
		return destination, err
	}
	defer thread.unwatch(watch)
	return state.Call(function, arguments, destination)
}

// ResumeWithContext is Resume for a resume that ends when ctx is done, as CallWithContext is
// Call. A coroutine it stops is dead.
func (state *State) ResumeWithContext(ctx context.Context, coroutine Value,
	arguments, destination []Value) (results []Value, finished bool, err error) {
	thread := &state.thread
	if thread.executing {
		return destination, false, ErrReentrantCall
	}
	watch, err := thread.watch(ctx)
	if err != nil {
		return destination, false, err
	}
	defer thread.unwatch(watch)
	return state.Resume(coroutine, arguments, destination)
}

// CallHandled is CallWithContext for a call whose errors are given to a message handler first,
// as xpcall gives them. The handler is called with the error value where the error was raised,
// while the stack is still there for it to read, and what it returns is the value of the Error
// that CallHandled returns. An error that a protected call of the script catches does not reach
// the handler, and neither does a limit or a context that ends the call.
func (call CallContext) CallHandled(ctx context.Context, handler, function Value,
	arguments, destination []Value) ([]Value, error) {
	if !call.active() {
		return destination, ErrInactiveCallContext
	}
	thread := call.thread
	if resolveSlot(thread.State, &thread.functions, handler, FunctionKind) == nil {
		return destination, thread.objectError(handler, ErrFunctionExpected)
	}
	thread.root(handler)
	state := thread.State
	previous, holder, depth := state.hostHandler, state.handlerThread, state.handlerDepth
	state.hostHandler, state.handlerThread, state.handlerDepth = handler, thread, len(thread.frames)
	defer func() { state.hostHandler, state.handlerThread, state.handlerDepth = previous, holder, depth }()
	return call.CallWithContext(ctx, function, arguments, destination)
}

// Context is the context of the call in progress: the one given to the innermost
// CallWithContext, or the background context when no call was given one. A host function hands
// it to whatever it waits for.
func (call CallContext) Context() context.Context {
	if !call.active() {
		return context.Background()
	}
	return call.thread.State.Context()
}

// Context is CallContext.Context for code that has the state and not the call: what a host
// function calls, or a value the host gave a library. Outside a call it is the background
// context.
func (state *State) Context() context.Context {
	if watches := state.watches; len(watches) != 0 {
		return watches[len(watches)-1].ctx
	}
	return context.Background()
}

// CallWithContext is Call for a call that also ends when ctx is done, which lets a host function
// give part of a script less time than the rest. When ctx ends the call, the error is returned
// to the function and the script goes on if the function lets it: the error matches
// ErrContextDone, and returned from the function it is an ordinary error of the script's. When
// the context of a call further out is done, everything up to that call ends.
func (call CallContext) CallWithContext(ctx context.Context, function Value,
	arguments, destination []Value) ([]Value, error) {
	if !call.active() {
		return destination, ErrInactiveCallContext
	}
	thread := call.thread
	if thread.interrupted != nil {
		return destination, thread.interrupted
	}
	watch, err := thread.watch(ctx)
	if err != nil {
		return destination, err
	}
	defer thread.unwatch(watch)
	return call.Call(function, arguments, destination)
}
