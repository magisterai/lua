package lua

import "errors"

// a coroutine is a thread of its own: a stack and call frames that the interpreter loop runs
// when the coroutine is resumed and leaves in place when it yields. resuming nests one go call,
// as it does in the reference implementation, and nothing else: no goroutine is involved, so a
// suspended coroutine is plain data that the collector traces and frees like a table.
type coroutineStatus uint8

const (
	coroutineSuspended coroutineStatus = iota
	coroutineRunning
	// a coroutine that has resumed another is normal: active, and not the one running.
	coroutineNormal
	coroutineDead
)

type coroutineObject struct {
	thread *executionThread
	status coroutineStatus
	// function is what the coroutine will call when first resumed, and nil after that.
	function Value
	// closing is set while the coroutine's __close handlers run, which may try to close it again.
	closing bool
}

const (
	coroutineOverheadBytes = 256
	// maximumResumeDepth bounds how deeply resumes nest, each of which nests a go call.
	maximumResumeDepth = 190
)

// errYield unwinds the interpreter loop to the resume that started it, leaving every frame of
// the coroutine as it stands.
var (
	errYield           = errors.New("coroutine yield")
	errYieldOutside    = &runtimeError{message: "attempt to yield from outside a coroutine"}
	errYieldAcrossHost = &runtimeError{message: "attempt to yield across a C-call boundary"}
	// errCloseSelf unwinds a coroutine that closed itself, past every protected call in it.
	errCloseSelf = errors.New("coroutine closed itself")
)

func (state *State) coroutine(value Value) *coroutineObject {
	if value.Kind() != ThreadKind || value.owner() != state.owner {
		return nil
	}
	if slot := state.coroutines.find(value); slot != nil {
		return &slot.value
	}
	return nil
}

func (state *State) newCoroutine(function Value) Value {
	thread := state.spare.takeThread()
	if thread == nil {
		thread = new(executionThread)
	}
	thread.State, thread.frameLimit, thread.marking = state, state.thread.configuredFrameLimit(), state.thread.marking
	// a coroutine starts with the events and count of the thread that made it, as in the
	// reference, and with no function to give them to until it is given a hook of its own.
	if creator := state.current; creator != nil && creator.hook.mask != 0 {
		thread.hook = hookState{mask: creator.hook.mask, count: creator.hook.count, countdown: creator.hook.count}
	}
	state.charge(coroutineOverheadBytes)
	value := state.coroutines.allocate(coroutineObject{thread: thread, function: function}, ThreadKind, state.owner)
	thread.self = value
	state.born(value)
	return value
}

// mainCoroutine is the value coroutine.running returns outside any coroutine.
func (state *State) mainCoroutine() Value {
	if state.thread.self.Kind() == NilKind {
		state.charge(coroutineOverheadBytes)
		state.thread.self = state.coroutines.allocate(
			coroutineObject{thread: &state.thread, status: coroutineRunning}, ThreadKind, state.owner)
		state.born(state.thread.self)
	}
	return state.thread.self
}

// setMarking mirrors the collector's marking phase into every thread.
func (state *State) setMarking(marking bool) {
	state.thread.marking = marking
	for _, coroutine := range state.coroutines.held {
		coroutine.thread.marking = marking
	}
}

// retire ends a coroutine: its frames are discarded, its captured variables closed, and the
// memory of its stack given back at once rather than when the collector finds it.
func (thread *executionThread) retire() {
	thread.unwind(0, 0)
	thread.pendingFailure = nil
	thread.dropRoots(0)
	thread.shedStack()
	if coroutine := thread.coroutine(thread.self); coroutine != nil {
		coroutine.status, coroutine.function = coroutineDead, Nil()
	}
}

// resume runs a coroutine until it yields, returns, or fails, and reports the values it passed
// out as a range of its own stack. arguments are a range of the resuming thread's stack. an
// error that is a plain message means the coroutine could not be resumed at all.
func (thread *executionThread) resume(target Value, arguments, count int) (start, produced int, err error) {
	coroutine := thread.coroutine(target)
	child := coroutine.thread
	switch {
	case coroutine.status == coroutineDead:
		return 0, 0, errors.New("cannot resume dead coroutine")
	case coroutine.status != coroutineSuspended:
		return 0, 0, errors.New("cannot resume non-suspended coroutine")
	case thread.resumeDepth >= maximumResumeDepth:
		return 0, 0, errors.New("C stack overflow")
	}
	if function := coroutine.function; function.Kind() != NilKind {
		coroutine.function = Nil()
		child.resizeStack(count)
		copy(child.stack[:count], thread.stack[arguments:arguments+count])
		thread.lendBudget(child)
		if err := child.enter(function, nil, 0, count, 0, -1, true); err != nil {
			thread.takeBudget(child)
			return 0, 0, thread.finishResume(coroutine, child, err)
		}
	} else {
		// the coroutine is waiting inside yield, whose frame receives these as its results.
		frame := &child.frames[len(child.frames)-1]
		child.resizeStack(max(child.stackTop, frame.base+count))
		copy(child.stack[frame.base:frame.base+count], thread.stack[arguments:arguments+count])
		frame.top, frame.continuation = int32(count), continuationProtectedReady
		thread.lendBudget(child)
	}
	previous := thread.State.current
	if own := thread.coroutine(thread.self); own != nil {
		own.status = coroutineNormal
	}
	coroutine.status = coroutineRunning
	child.interrupted, child.suspended, child.resumeDepth = nil, 0, thread.resumeDepth+1
	child.stackExhausted = false
	child.resumer, thread.State.current = thread, child
	start, produced, err = child.run(0)
	child.resumer, thread.State.current = nil, previous
	if own := thread.coroutine(thread.self); own != nil {
		own.status = coroutineRunning
	}
	thread.takeBudget(child)
	if err == errYield {
		coroutine.status = coroutineSuspended
		return child.transferBase, child.transferCount, nil
	}
	if err == errCloseSelf {
		coroutine.status, child.interrupted = coroutineDead, nil
		failure, err := thread.closeCoroutine(coroutine, nil)
		if err == nil && failure != nil {
			err = failure
		}
		return 0, 0, err
	}
	if err != nil {
		return 0, 0, thread.finishResume(coroutine, child, err)
	}
	coroutine.status = coroutineDead
	return start, produced, nil
}

// finishResume handles a coroutine that failed. an interruption stops the resuming thread too;
// anything else is the coroutine's error value, which the caller reads from the failure.
func (thread *executionThread) finishResume(coroutine *coroutineObject, child *executionThread, err error) error {
	coroutine.status = coroutineDead
	if child.interrupted != nil || executionInterrupted(err) {
		thread.interrupted = err
		child.retire()
		return err
	}
	if _, failed := err.(*executionFailure); !failed {
		failure := child.describeFailure(err)
		child.pendingFailure = failure
		return failure
	}
	return err
}

// yield suspends the running coroutine from inside the host function at the top of its stack.
// the values in that function's frame go to the resume, and what the next resume passes comes
// back as the function's results.
func (call CallContext) yield() (int, error) { return call.yieldValues(call.argumentCount) }

// yieldValues yields the first so many values of the function's frame.
func (call CallContext) yieldValues(count int) (int, error) {
	thread := call.thread
	switch {
	case thread.self.Kind() == NilKind || thread == &thread.State.thread:
		return 0, errYieldOutside
	case !thread.yieldable():
		return 0, errYieldAcrossHost
	}
	thread.transferBase, thread.transferCount = call.base, count
	return 0, errYield
}

// yieldable says a thread can yield where it stands: it is a coroutine, and every function it
// has running is a frame of its outermost run of the loop, with no go call between them.
func (thread *executionThread) yieldable() bool {
	return thread != &thread.State.thread && thread.boundary == 0 && thread.hostDepth == 0
}

// stopped is the error a coroutine died of, or nil. a coroutine that is suspended did not fail,
// even one that yielded from a __close handler while an error of its own was unwinding.
func (coroutine *coroutineObject) stopped() *executionFailure {
	if coroutine.status != coroutineDead {
		return nil
	}
	return coroutine.thread.pendingFailure
}

// closeCoroutine runs the __close handlers of the variables a coroutine still holds, innermost
// first, and ends it. failure is the error that stopped the coroutine, if one did; each handler
// receives the error in force, and one that raises replaces it. the error left at the end is
// returned, rooted in the calling thread, or nil.
func (thread *executionThread) closeCoroutine(coroutine *coroutineObject,
	failure *executionFailure) (*executionFailure, error) {
	child := coroutine.thread
	none := &executionFailure{absent: true}
	if failure == nil {
		failure = none
	}
	if coroutine.closing {
		return nil, nil
	}
	coroutine.status = coroutineDead
	if len(child.closing) != 0 {
		coroutine.closing = true
		defer func() { coroutine.closing = false }()
		previous := thread.State.current
		thread.lendBudget(child)
		child.interrupted, child.boundary, child.abandoned = nil, len(child.frames), len(child.frames)
		child.resumeDepth = thread.resumeDepth + 1
		child.resumer, thread.State.current = thread, child
		closed, err := child.closeOnError(0, failure)
		child.resumer, thread.State.current, child.boundary, child.abandoned = nil, previous, 0, 0
		thread.takeBudget(child)
		if err != nil {
			thread.interrupted = err
			child.retire()
			return nil, err
		}
		failure = closed
	}
	if failure == none {
		child.retire()
		return nil, nil
	}
	// the value outlives the coroutine's stack, which is given back here.
	thread.root(failure.value)
	child.retire()
	return failure, nil
}
